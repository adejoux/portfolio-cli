package tui

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// syncPlanCmd builds the sync plan, reporting each step on progress, which
// it closes when the plan is ready.
func (m Model) syncPlanCmd(generation uint64, full bool, progress chan<- portfoliosync.ProgressEvent) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		defer close(progress)
		report := func(event portfoliosync.ProgressEvent) { progress <- event }
		ctx := context.Background()
		plan, err := portfoliosync.RemotePlanWithOptions(ctx, cfg, remote, items, store, debug, debugOut, portfoliosync.RemotePlanOptions{Full: full, Progress: report})
		if err != nil {
			return syncPlanMsg{generation: generation, err: err}
		}
		report(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressMilestones, Message: "Comparing milestones with GitLab", Indeterminate: true})
		mchanges, err := portfoliosync.RemoteMilestonePlanWithOptions(ctx, cfg, remote, milestones, store, debug, debugOut, plan.FullVerification)
		if err != nil {
			return syncPlanMsg{generation: generation, err: err}
		}
		report(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressMilestones, Current: len(milestones), Total: len(milestones), Message: fmt.Sprintf("%d %s, %d to sync", len(milestones), pluralWord(len(milestones), "milestone"), countNonNoop(mchanges))})
		var collectionPlan portfoliosync.CollectionPlan
		if !plan.FullVerification {
			report(skippedStep(portfoliosync.ProgressCollections, "checked by full plans (S)"))
		} else {
			report(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Message: "Checking tracked collections for new members", Indeterminate: true})
			collectionPlan, err = portfoliosync.RemoteCollectionPlan(ctx, cfg, remote, items, projects, milestones, store)
			if err != nil {
				return syncPlanMsg{generation: generation, err: err}
			}
			report(portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Current: 1, Total: 1, Message: fmt.Sprintf("%d %s", len(collectionPlan.Changes), pluralWord(len(collectionPlan.Changes), "change"))})
			if err := store.MarkRemoteFullScan(remote, plan.ScanStartedAt); err != nil {
				return syncPlanMsg{generation: generation, err: err}
			}
		}
		changes := append(mchanges, plan.Changes...)
		return syncPlanMsg{changes: changes, collections: collectionPlan.Changes, generation: generation, full: plan.FullVerification, candidates: plan.RemoteCandidates, dormant: plan.Dormant}
	}
}

func (m Model) syncApplyBatchCmd(request syncBatchRequest, progress chan<- portfoliosync.ProgressEvent) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	itemsRepo, projectRepo, milestoneRepo := m.itemsRepo, m.projectRepo, m.milestoneRepo
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	overrides := make(map[string]portfoliosync.ConflictPolicy, len(m.resolutions))
	for id, p := range m.resolutions {
		overrides[id] = p
	}
	sourceOverrides := make(map[string]portfoliosync.SyncSource, len(m.sourceOverrides))
	for id, source := range m.sourceOverrides {
		sourceOverrides[id] = source
	}
	dependencyResolutions := make(map[string]portfoliosync.DependencyResolution, len(m.dependencyResolutions))
	for id, resolution := range m.dependencyResolutions {
		dependencyResolutions[id] = resolution
	}
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		defer close(progress)
		ctx := context.Background()
		result := portfoliosync.ApplyResult{}
		itemIDs := append([]string{}, request.ItemIDs...)
		var collectionPlan portfoliosync.CollectionPlan
		var collectionResult portfolioimport.CollectionApplyResult
		if request.IncludeCollections {
			var err error
			progress <- portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Message: "Discovering tracked collections", Indeterminate: true}
			collectionPlan, err = portfoliosync.RemoteCollectionPlan(ctx, cfg, remote, items, projects, milestones, store)
			if err != nil {
				return syncApplyMsg{request: request, err: fmt.Errorf("collection plan: %w", err)}
			}
			collectionResult, err = portfolioimport.ApplyCollectionImports(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, collectionPlan, nil)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			imported := collectionResult.ImportedMembers
			progress <- portfoliosync.ProgressEvent{Phase: portfoliosync.ProgressCollections, Current: imported, Total: imported, Message: fmt.Sprintf("%d imported", imported)}
			epics, err := itemsRepo.List(domain.KindEpic)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			issues, err := itemsRepo.List(domain.KindIssue)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			items = append(epics, issues...)
			seen := make(map[string]bool, len(itemIDs)+len(collectionResult.LocalIDs))
			uniqueIDs := make([]string, 0, len(itemIDs)+len(collectionResult.LocalIDs))
			for _, id := range append(itemIDs, collectionResult.LocalIDs...) {
				appendUnique(&uniqueIDs, seen, id)
			}
			itemIDs = uniqueIDs
		}
		forceGitLabIDs := []string{}
		for _, id := range itemIDs {
			if sourceOverrides[id] == portfoliosync.SourceGitLab {
				forceGitLabIDs = append(forceGitLabIDs, id)
			}
		}
		if len(forceGitLabIDs) > 0 {
			if _, err := portfolioimport.RefreshMappedWorkItems(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, forceGitLabIDs); err != nil {
				return syncApplyMsg{request: request, err: fmt.Errorf("prepare forced GitLab source: %w", err)}
			}
			epics, err := itemsRepo.List(domain.KindEpic)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			issues, err := itemsRepo.List(domain.KindIssue)
			if err != nil {
				return syncApplyMsg{request: request, err: err}
			}
			items = append(epics, issues...)
		}
		if len(itemIDs) > 0 {
			var err error
			result, err = portfoliosync.NewApplier(cfg, itemsRepo, projectRepo, store).Apply(ctx, remote, items, portfoliosync.ApplyOptions{
				ConflictPolicy:        portfoliosync.ConflictFail,
				ConflictOverrides:     overrides,
				SourceOverrides:       sourceOverrides,
				DependencyResolutions: dependencyResolutions,
				ItemIDs:               itemIDs,
				DebugGraphQL:          debug,
				DebugOut:              debugOut,
				Progress: func(event portfoliosync.ProgressEvent) {
					progress <- event
				},
			})
			if err != nil {
				return syncApplyMsg{result: result, request: request, err: err}
			}
		}
		if request.IncludeCollections {
			result.ImportedMembers = collectionResult.ImportedMembers
			result.MissingRemoteMembers = collectionResult.MissingRemoteMembers
			if err := store.RecordCollectionPlan(remote, collectionPlan); err != nil {
				return syncApplyMsg{result: result, request: request, err: fmt.Errorf("record collection baselines: %w", err)}
			}
		}
		return syncApplyMsg{result: result, request: request}
	}
}

func (m Model) collectionRefreshCmd(kind portfoliosync.CollectionKind, localID string) tea.Cmd {
	cfg, remote, store := m.cfg, m.remote, m.store
	itemsRepo, projectRepo, milestoneRepo := m.itemsRepo, m.projectRepo, m.milestoneRepo
	items := append(append([]*domain.WorkItem{}, m.epics...), m.issues...)
	projects := append([]*domain.Project{}, m.projects...)
	milestones := append([]*domain.Milestone{}, m.milestones...)
	debug := m.debug
	debugOut := io.Discard
	if m.logger != nil {
		debugOut = m.logger.Writer()
	}
	return func() tea.Msg {
		ctx := context.Background()
		plan, err := portfoliosync.RemoteCollectionPlanFor(ctx, cfg, remote, kind, localID, items, projects, milestones, store, nil)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		collectionResult, err := portfolioimport.ApplyCollectionImports(ctx, cfg, remote, itemsRepo, projectRepo, milestoneRepo, plan, nil)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		epics, err := itemsRepo.List(domain.KindEpic)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		issues, err := itemsRepo.List(domain.KindIssue)
		if err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, err: err}
		}
		items = append(epics, issues...)
		selected := map[string]bool{}
		for _, id := range collectionResult.LocalIDs {
			if strings.TrimSpace(id) != "" {
				selected[id] = true
			}
		}
		if current, ok := plan.Current[portfoliosync.CollectionKey(kind, localID)]; ok {
			for _, member := range current.Members {
				if strings.TrimSpace(member.LocalID) != "" {
					selected[member.LocalID] = true
				}
			}
		}
		ids := make([]string, 0, len(selected))
		for id := range selected {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		result := portfoliosync.ApplyResult{}
		if len(ids) > 0 {
			result, err = portfoliosync.NewApplier(cfg, itemsRepo, projectRepo, store).Apply(ctx, remote, items, portfoliosync.ApplyOptions{ConflictPolicy: portfoliosync.ConflictFail, ItemIDs: ids, DebugGraphQL: debug, DebugOut: debugOut})
			if err != nil {
				return collectionRefreshedMsg{kind: kind, id: localID, result: result, err: err}
			}
		}
		result.ImportedMembers, result.MissingRemoteMembers = collectionResult.ImportedMembers, collectionResult.MissingRemoteMembers
		if err := store.RecordCollectionPlan(remote, plan); err != nil {
			return collectionRefreshedMsg{kind: kind, id: localID, result: result, err: err}
		}
		return collectionRefreshedMsg{kind: kind, id: localID, result: result}
	}
}
