package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

func (s *Server) requestedRemote(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested != "" {
		if _, ok := s.cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if strings.TrimSpace(s.opts.Remote) != "" {
		return s.opts.Remote, nil
	}
	if len(s.cfg.Remotes) == 1 {
		for name := range s.cfg.Remotes {
			return name, nil
		}
	}
	if len(s.cfg.Remotes) == 0 {
		return "", fmt.Errorf("no remote is configured")
	}
	return "", fmt.Errorf("multiple remotes are configured; specify remote explicitly")
}

func snapshotItems(snapshotRevision uint64, epics, issues []*domain.WorkItem) []*domain.WorkItem {
	items := make([]*domain.WorkItem, 0, len(epics)+len(issues))
	items = append(items, epics...)
	items = append(items, issues...)
	_ = snapshotRevision
	return items
}

func (s *Server) handleSyncPlan(w http.ResponseWriter, r *http.Request) {
	if s.watcher != nil {
		if changed, err := s.watcher.changed(); err == nil && changed {
			if _, err := s.readModel.Load(r.Context()); err != nil {
				writeProblem(w, http.StatusInternalServerError, fmt.Sprintf("reload before sync plan: %v", err))
				return
			}
		}
	}
	var input SyncPlanRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	snapshot := s.readModel.Snapshot()
	items := snapshotItems(snapshot.Revision, snapshot.Epics, snapshot.Issues)

	var plan portfoliosync.Plan
	if input.Offline {
		plan, err = portfoliosync.NewPlanner(s.syncStore).Plan(remoteName, items)
	} else {
		plan, err = portfoliosync.RemotePlan(
			r.Context(), s.cfg, remoteName, items, s.syncStore, false, io.Discard,
		)
	}
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	var milestoneChanges []portfoliosync.Change
	if input.Offline {
		base, loadErr := s.syncStore.Load(remoteName)
		if loadErr != nil {
			writeProblem(w, http.StatusInternalServerError, loadErr.Error())
			return
		}
		milestoneChanges = portfoliosync.PlanMilestones(remoteName, snapshot.Milestones, base)
	} else {
		milestoneChanges, err = portfoliosync.RemoteMilestonePlan(
			r.Context(), s.cfg, remoteName, snapshot.Milestones, s.syncStore, false, io.Discard,
		)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, err.Error())
			return
		}
	}

	var collectionChanges []portfoliosync.CollectionChange
	if !input.Offline {
		collectionPlan, collectionErr := portfoliosync.RemoteCollectionPlan(
			r.Context(), s.cfg, remoteName, items,
			snapshot.Projects, snapshot.Milestones, s.syncStore,
		)
		if collectionErr != nil {
			writeProblem(w, http.StatusBadGateway, collectionErr.Error())
			return
		}
		collectionChanges = collectionPlan.Changes
	}

	writeJSONRevision(w, http.StatusOK, snapshot.Revision, SyncPlanResponse{
		Revision: snapshot.Revision, Remote: remoteName,
		Plan: plan, Milestones: milestoneChanges, Collections: collectionChanges,
	})
}

func (s *Server) handleSyncApply(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input SyncApplyRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	policy := input.ConflictPolicy
	if policy == "" {
		policy = portfoliosync.ConflictFail
	}
	switch policy {
	case portfoliosync.ConflictFail, portfoliosync.ConflictLocal, portfoliosync.ConflictRemote:
	default:
		writeProblem(w, http.StatusBadRequest, fmt.Sprintf("invalid conflictPolicy %q", policy))
		return
	}
	input.ConflictPolicy = policy

	for id, override := range input.ConflictOverrides {
		switch override {
		case portfoliosync.ConflictFail, portfoliosync.ConflictLocal, portfoliosync.ConflictRemote:
		default:
			writeProblem(w, http.StatusBadRequest, fmt.Sprintf("invalid conflict override %q for %s", override, id))
			return
		}
	}

	snapshot := s.readModel.Snapshot()
	total := len(input.ItemIDs)
	if total == 0 {
		total = len(snapshot.Epics) + len(snapshot.Issues)
	}
	op := s.operations.create("sync.apply", total, map[string]any{
		"remote": remoteName, "revision": snapshot.Revision,
	})
	w.Header().Set("Location", "/api/v1/operations/"+op.ID)
	writeJSONRevision(w, http.StatusAccepted, snapshot.Revision, op)

	go s.runSyncApply(op.ID, snapshot.Revision, remoteName, input)
}

func (s *Server) currentWorkItems() ([]*domain.WorkItem, error) {
	epics, err := s.items.List(domain.KindEpic)
	if err != nil {
		return nil, err
	}
	issues, err := s.items.List(domain.KindIssue)
	if err != nil {
		return nil, err
	}
	items := make([]*domain.WorkItem, 0, len(epics)+len(issues))
	items = append(items, epics...)
	items = append(items, issues...)
	return items, nil
}

func (s *Server) applyCollectionImports(
	ctx context.Context,
	remoteName string,
	plan portfoliosync.CollectionPlan,
) (imported int, missing int, err error) {
	remoteCfg := s.cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return 0, 0, err
	}

	for _, change := range plan.Changes {
		switch change.Action {
		case portfoliosync.CollectionImport:
			summary := gitlabremote.RecentIssueSummary{
				ID:          change.Member.RemoteID,
				IID:         change.Member.IID,
				Title:       change.Member.Title,
				State:       change.Member.State,
				ProjectPath: change.Member.ProjectPath,
			}
			batch := ImportBatchResult{}
			s.importIssueSummaries(
				ctx, client, remoteName, remoteCfg.GroupPath,
				[]gitlabremote.RecentIssueSummary{summary}, true, &batch,
			)
			if batch.Failed > 0 {
				message := fmt.Sprintf("import collection member %s#%s failed", summary.ProjectPath, summary.IID)
				if len(batch.Errors) > 0 {
					message += ": " + batch.Errors[0].Error
				}
				return imported, missing, fmt.Errorf("%s", message)
			}
			imported++
		case portfoliosync.CollectionMissingRemote:
			missing++
		}
	}
	return imported, missing, nil
}

func (s *Server) runSyncApply(operationID string, acceptedRevision uint64, remoteName string, input SyncApplyRequest) {
	s.operations.start(operationID, "Preparing synchronization")

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	// Detect an external editor write that may have occurred between accepting
	// the operation and acquiring the mutation lock.
	if s.watcher != nil {
		if changed, err := s.watcher.changed(); err == nil && changed {
			if _, err := s.readModel.Load(context.Background()); err != nil {
				s.operations.fail(operationID, fmt.Errorf("reload before sync apply: %w", err))
				return
			}
		}
	}

	snapshot := s.readModel.Snapshot()
	if snapshot.Revision != acceptedRevision {
		s.operations.fail(operationID, fmt.Errorf(
			"portfolio revision changed from %d to %d before sync apply",
			acceptedRevision, snapshot.Revision,
		))
		return
	}

	ctx := context.Background()
	s.operations.progress(operationID, 0, "Discovering tracked collection changes")
	initialItems := snapshotItems(snapshot.Revision, snapshot.Epics, snapshot.Issues)
	collectionPlan, err := portfoliosync.RemoteCollectionPlan(
		ctx, s.cfg, remoteName, initialItems,
		snapshot.Projects, snapshot.Milestones, s.syncStore,
	)
	if err != nil {
		s.operations.fail(operationID, fmt.Errorf("collection plan: %w", err))
		return
	}

	importedMembers, missingMembers, err := s.applyCollectionImports(ctx, remoteName, collectionPlan)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}

	// Collection imports can add issues, parent epics, projects and milestones.
	// Re-read Markdown directly before running the existing work-item applier so
	// the same synchronization operation sees the newly discovered members.
	items, err := s.currentWorkItems()
	if err != nil {
		s.operations.fail(operationID, fmt.Errorf("reload work items after collection import: %w", err))
		return
	}

	s.operations.progress(operationID, importedMembers, "Applying synchronization to GitLab")
	applier := portfoliosync.NewApplier(s.cfg, s.items, s.projects, s.syncStore)
	result, err := applier.Apply(ctx, remoteName, items, portfoliosync.ApplyOptions{
		ConflictPolicy:    input.ConflictPolicy,
		ConflictOverrides: input.ConflictOverrides,
		ItemIDs:           input.ItemIDs,
	})
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	result.ImportedMembers = importedMembers
	result.MissingRemoteMembers = missingMembers

	// Only advance collection baselines once work-item/milestone reconciliation
	// has completed successfully. A partial/failed sync therefore retries the
	// same collection discovery next time instead of silently accepting it.
	if err := s.syncStore.RecordCollectionBaselines(remoteName, collectionPlan.Current); err != nil {
		s.operations.fail(operationID, fmt.Errorf("record collection baselines: %w", err))
		return
	}

	reloaded, err := s.readModel.Load(ctx)
	if err != nil {
		s.operations.fail(operationID, fmt.Errorf("sync succeeded but portfolio reload failed: %w", err))
		return
	}
	if s.watcher != nil {
		_ = s.watcher.markCurrent()
	}
	s.events.publish(Event{
		Type: "sync.completed", Revision: reloaded.Revision,
		Data: map[string]any{"remote": remoteName, "result": result, "operationId": operationID},
	})
	s.events.publish(Event{
		Type: "portfolio.changed", Revision: reloaded.Revision,
		Data: map[string]any{"source": "sync", "event": "sync.completed"},
	})
	s.operations.complete(operationID, result, "Synchronization completed")
}

func (s *Server) handleOperations(w http.ResponseWriter, _ *http.Request) {
	snapshot := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, s.operations.list())
}

func (s *Server) handleOperation(w http.ResponseWriter, r *http.Request) {
	op, ok := s.operations.get(strings.TrimSpace(r.PathValue("id")))
	if !ok {
		writeProblem(w, http.StatusNotFound, "operation not found")
		return
	}
	writeJSONRevision(w, http.StatusOK, s.readModel.Snapshot().Revision, op)
}
