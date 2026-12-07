package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	gosync "sync"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type ConflictPolicy string

// SyncSource forces the direction of reconciliation independently from the
// timestamps stored in the last synchronization baseline.
type SyncSource string

const (
	SourceAuto   SyncSource = "auto"
	SourceLocal  SyncSource = "local"
	SourceGitLab SyncSource = "gitlab"
)

type DependencyAction string

const (
	DependencyBlock   DependencyAction = "block"
	DependencyDetach  DependencyAction = "detach"
	DependencyReplace DependencyAction = "replace"
)

type DependencyChoice struct {
	Action      DependencyAction `json:"action"`
	Replacement string           `json:"replacement,omitempty"`
}

type DependencyResolution struct {
	Parent    *DependencyChoice `json:"parent,omitempty"`
	Milestone *DependencyChoice `json:"milestone,omitempty"`
}

const (
	ConflictFail   ConflictPolicy = "fail"
	ConflictLocal  ConflictPolicy = "local"
	ConflictRemote ConflictPolicy = "remote"
)

type ApplyOptions struct {
	Force                 bool // Deprecated compatibility alias for ConflictLocal.
	ConflictPolicy        ConflictPolicy
	ConflictOverrides     map[string]ConflictPolicy
	Source                SyncSource
	SourceOverrides       map[string]SyncSource
	DependencyResolutions map[string]DependencyResolution
	ItemIDs               []string
	DebugGraphQL          bool
	DebugOut              io.Writer
	Progress              ProgressFunc
}

func (o ApplyOptions) source() SyncSource {
	if o.Force {
		return SourceLocal
	}
	if o.Source == "" {
		return SourceAuto
	}
	return o.Source
}

func (o ApplyOptions) sourceFor(id string) SyncSource {
	if source, ok := o.SourceOverrides[id]; ok {
		switch source {
		case SourceAuto, SourceLocal, SourceGitLab:
			return source
		}
	}
	return o.source()
}

func (o ApplyOptions) conflictPolicy() ConflictPolicy {
	if o.Force {
		return ConflictLocal
	}
	if o.ConflictPolicy == "" {
		return ConflictFail
	}
	return o.ConflictPolicy
}

func (o ApplyOptions) selected(id string) bool {
	if len(o.ItemIDs) == 0 {
		return true
	}
	for _, candidate := range o.ItemIDs {
		if candidate == id {
			return true
		}
	}
	return false
}

func (o ApplyOptions) conflictPolicyFor(id string) ConflictPolicy {
	if policy, ok := o.ConflictOverrides[id]; ok {
		switch policy {
		case ConflictLocal, ConflictRemote, ConflictFail:
			return policy
		}
	}
	return o.conflictPolicy()
}

type ApplyResult struct {
	Created              int           `json:"created"`
	Updated              int           `json:"updated"`
	Pulled               int           `json:"pulled"`
	Closed               int           `json:"closed"`
	Skipped              int           `json:"skipped"`
	Blocked              int           `json:"blocked"`
	Failed               int           `json:"failed"`
	ImportedMembers      int           `json:"importedMembers,omitempty"`
	MissingRemoteMembers int           `json:"missingRemoteMembers,omitempty"`
	BlockedItems         []BlockedItem `json:"blockedItems,omitempty"`
	FailedItems          []FailedItem  `json:"failedItems,omitempty"`
	// SyncedIDs lists the work items reconciled in this run, including those
	// already up to date. When a run stops early, items in neither SyncedIDs,
	// BlockedItems nor FailedItems were not reached.
	SyncedIDs []string `json:"syncedIds,omitempty"`
}

func (r *ApplyResult) addFailure(failed FailedItem) {
	r.Failed++
	r.FailedItems = append(r.FailedItems, failed)
}

type BlockedItem struct {
	ID     string      `json:"id"`
	Kind   domain.Kind `json:"kind"`
	Title  string      `json:"title"`
	Reason string      `json:"reason"`
	Hint   string      `json:"hint,omitempty"`
}

type Applier struct {
	cfg        config.Config
	repo       *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
	store      *Store
}

func NewApplier(cfg config.Config, repo *markdown.Repository, projects *markdown.ProjectRepository, store *Store) *Applier {
	return &Applier{cfg: cfg, repo: repo, projects: projects, milestones: markdown.NewMilestoneRepository(cfg), store: store}
}

func (a *Applier) Apply(ctx context.Context, remoteName string, items []*domain.WorkItem, opts ApplyOptions) (ApplyResult, error) {
	if err := a.applyDependencyResolutions(items, opts); err != nil {
		return ApplyResult{}, err
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressPrepare, PhaseIndex: 1, Current: 0, Total: 1, Message: "Preparing synchronization"})
	remoteCfg, ok := a.cfg.Remotes[remoteName]
	if !ok {
		return ApplyResult{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	if remoteCfg.Type != "gitlab" {
		return ApplyResult{}, fmt.Errorf("sync apply only supports gitlab remotes, got %q", remoteCfg.Type)
	}
	fullVerificationInterval, err := remoteCfg.FullVerificationEvery()
	if err != nil {
		return ApplyResult{}, fmt.Errorf("remote %q: %w", remoteName, err)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return ApplyResult{}, err
	}
	// Preserve the GitLab package-level debug configuration inherited by the
	// client unless this Apply call explicitly provides debug settings.
	if opts.DebugGraphQL || opts.DebugOut != nil {
		client.SetGraphQLDebug(opts.DebugGraphQL, opts.DebugOut)
	}
	resolvers := newResolverCache(client)

	snapshot, err := a.store.Load(remoteName)
	if err != nil {
		return ApplyResult{}, err
	}
	if strings.TrimSpace(remoteCfg.GroupPath) == "" {
		return ApplyResult{}, fmt.Errorf("remote %q requires group_path for global epics and milestones", remoteName)
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressPrepare, PhaseIndex: 1, Current: 1, Total: 1, Message: "Synchronization prepared"})
	opts.reportProgress(ProgressEvent{Phase: ProgressMilestones, PhaseIndex: 2, Current: 0, Total: 1, Message: "Reconciling milestones", Indeterminate: true})
	milestoneResult, milestoneByRef, err := applyMilestones(ctx, client, a.repo, items, a.milestones, a.store, remoteName, remoteCfg.GroupPath, &snapshot, opts)
	if err != nil {
		return milestoneResult, err
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressMilestones, PhaseIndex: 2, Current: 1, Total: 1, Message: "Milestones reconciled"})
	planner := NewPlanner(a.store)
	plan, err := planner.Plan(remoteName, items)
	if err != nil {
		return ApplyResult{}, err
	}

	projects, err := a.projects.List()
	if err != nil {
		return ApplyResult{}, err
	}
	index := NewPortfolioIndex(items, nil, projects, remoteName)

	changes := map[string]Change{}
	for _, c := range plan.Changes {
		changes[c.ID] = c
	}

	dormancy, err := NewDormancy(a.cfg, time.Now().UTC())
	if err != nil {
		return ApplyResult{}, fmt.Errorf("sync.dormant_after: %w", err)
	}
	dormant := dormancy.WorkItems(items, remoteName, snapshot)
	selectedRemoteIDs := make([]string, 0, len(items))
	var dormantRemoteIDs []string
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		if ref, ok := item.Remotes[remoteName]; ok && strings.TrimSpace(ref.ID) != "" {
			// An item chosen explicitly (forced source) is always verified.
			if dormant[item.ID] && opts.sourceFor(item.ID) == SourceAuto {
				dormantRemoteIDs = append(dormantRemoteIDs, ref.ID)
				continue
			}
			delete(dormant, item.ID)
			selectedRemoteIDs = append(selectedRemoteIDs, ref.ID)
		}
	}

	// Phase 1: find which linked items may have changed in GitLab. Small
	// selections read a summary of each item. Large ones read the group's
	// feed of items updated since the last scan, as the plan does, unless a
	// full verification is due; items changed locally get details either way.
	opts.reportProgress(ProgressEvent{Phase: ProgressSummaries, PhaseIndex: 3, Current: 0, Total: len(selectedRemoteIDs), Message: "Reading GitLab summaries", Indeterminate: len(selectedRemoteIDs) == 0})
	fullScan := len(selectedRemoteIDs) <= incrementalScanMinItems ||
		remoteFullVerificationDue(snapshot, time.Now().UTC(), false, fullVerificationInterval)
	scan, err := scanRemoteChanges(opts.batchProgressContext(ctx, ProgressSummaries, 3, "Reading GitLab summaries"), client, remoteCfg.GroupPath, selectedRemoteIDs, dormantRemoteIDs, snapshot, fullScan)
	if err != nil {
		return milestoneResult, err
	}
	summaries := scan.summaries
	opts.reportProgress(ProgressEvent{Phase: ProgressSummaries, PhaseIndex: 3, Current: len(selectedRemoteIDs), Total: len(selectedRemoteIDs), Message: "GitLab summaries loaded"})

	needsDetails := make(map[string]bool)
	missingRemote := make(map[string]bool)
	detailIDs := make([]string, 0)
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			if opts.sourceFor(item.ID) == SourceGitLab {
				c := changes[item.ID]
				c.Action = ActionBlocked
				c.Fields = []string{"remote mapping"}
				c.BlockedReason = "cannot force GitLab as source because this local item has no GitLab mapping"
				c.BlockedHint = "Import or link the GitLab work item first, or choose local as the source to create it in GitLab."
				changes[item.ID] = c
			}
			continue
		}
		summary, seen := summaries[ref.ID]
		if !seen && scan.full && !dormant[item.ID] {
			missingRemote[item.ID] = true
			continue
		}
		prev, known := snapshot.Items[item.ID]
		localChanged := !known || prev.Checksum != Checksum(item)
		_, pendingRemote := snapshot.PendingRemoteChanges[ref.ID]
		remoteMayHaveChanged := !known || pendingRemote || (seen && remoteSummaryMayHaveChanged(prev, summary))
		if localChanged || remoteMayHaveChanged || opts.sourceFor(item.ID) != SourceAuto {
			needsDetails[item.ID] = true
			detailIDs = append(detailIDs, ref.ID)
		}
	}

	// Phase 2: full widgets only for actual candidates.
	opts.reportProgress(ProgressEvent{Phase: ProgressDetails, PhaseIndex: 4, Current: 0, Total: len(detailIDs), Message: "Loading changed item details", Indeterminate: len(detailIDs) == 0})
	detailedRemote, err := client.GetManyDetails(opts.batchProgressContext(ctx, ProgressDetails, 4, "Loading changed item details"), detailIDs)
	if err != nil {
		return milestoneResult, fmt.Errorf("detail batch: %w", err)
	}
	if err := cacheRemoteUsers(a.store.root, remoteName, detailedRemote); err != nil {
		return milestoneResult, fmt.Errorf("cache GitLab assignees: %w", err)
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressDetails, PhaseIndex: 4, Current: len(detailIDs), Total: len(detailIDs), Message: "Changed item details loaded"})

	remoteItems := map[string]gitlabremote.WorkItem{}
	adoptBaseline := map[string]gitlabremote.WorkItem{}
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			continue
		}
		if missingRemote[item.ID] {
			c := changes[item.ID]
			c.Action = ActionBlocked
			c.Fields = []string{FieldRemoteMissing}
			c.BlockedReason = "GitLab work item is no longer returned; it may have been deleted, moved, or become inaccessible"
			c.BlockedHint = "Check access to the item and its GitLab ID. If it was deleted, remove the stale remote mapping; if it moved, re-import it from the new project."
			changes[item.ID] = c
			continue
		}

		if !needsDetails[item.ID] {
			c := changes[item.ID]
			c.Action = ActionNoop
			c.Fields = nil
			changes[item.ID] = c
			continue
		}

		remoteItem, ok := detailedRemote[ref.ID]
		if !ok {
			// Returned by the summary read but gone by the detail read: it was
			// deleted or moved in between. Treat it like any missing item.
			missingRemote[item.ID] = true
			c := changes[item.ID]
			c.Action = ActionBlocked
			c.Fields = []string{FieldRemoteMissing}
			changes[item.ID] = c
			continue
		}
		remoteItems[item.ID] = remoteItem

		prev, known := snapshot.Items[item.ID]
		if inSync(item, remoteItem, index, remoteName) {
			// Local and GitLab already match: there is nothing to send or pull,
			// whatever the baseline says. Record the current state as the
			// baseline. This covers linked items without a baseline (after a
			// recursive import) and a baseline lost before it was saved.
			adoptBaseline[item.ID] = remoteItem
			c := changes[item.ID]
			c.Action = ActionNoop
			c.Fields = nil
			changes[item.ID] = c
			continue
		}
		action := reconcileAction(item, prev, known, remoteItem)
		switch opts.sourceFor(item.ID) {
		case SourceGitLab:
			action = ActionPull
		case SourceLocal:
			if item.State == "closed" && known && prev.State != "closed" {
				action = ActionClose
			} else {
				action = ActionUpdate
			}
		}
		if action == ActionConflict {
			switch opts.conflictPolicyFor(item.ID) {
			case ConflictRemote:
				action = ActionPull
			case ConflictLocal:
				if item.State == "closed" && known && prev.State != "closed" {
					action = ActionClose
				} else {
					action = ActionUpdate
				}
			default:
				c := changes[item.ID]
				c.Action = ActionBlocked
				c.Fields = []string{"conflict"}
				c.BlockedReason = "conflict: local and GitLab both changed since the last sync"
				c.BlockedHint = "Choose which side wins for this item: GitLab (TUI: r, CLI: --conflict=remote) or local (TUI: l, CLI: --conflict=local)."
				changes[item.ID] = c
				continue
			}
		}
		c := changes[item.ID]
		c.Action = action
		if action == ActionPull {
			c.Fields = []string{"GitLab -> local"}
		}
		changes[item.ID] = c
	}

	// Preflight dependency validation. Invalid dependency references block only
	// the affected work item; independent items continue to synchronize.
	blocked := map[string]BlockedItem{}
	for id, change := range changes {
		if change.Action == ActionBlocked && opts.selected(id) {
			blocked[id] = BlockedItem{Reason: change.BlockedReason, Hint: change.BlockedHint}
		}
	}
	for id := range missingRemote {
		blocked[id] = BlockedItem{Reason: "GitLab work item is no longer returned; it may have been deleted, moved, or become inaccessible", Hint: "Check access to the item and its GitLab ID. If it was deleted, remove the stale remote mapping; if it moved, re-import it from the new project."}
	}
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		action := changes[item.ID].Action
		if action == ActionPull || action == ActionNoop || action == ActionBlocked {
			continue
		}
		if strings.TrimSpace(item.Parent) != "" {
			parent := index.Item(item.Parent)
			if parent == nil {
				blocked[item.ID] = BlockedItem{Reason: fmt.Sprintf("references unknown local parent %q", item.Parent), Hint: "Take GitLab to import the remote parent, choose an existing local parent, or detach the stale parent reference."}
				continue
			}
			ref := parent.Remotes[remoteName]
			if strings.TrimSpace(ref.ID) == "" {
				if !opts.selected(parent.ID) {
					blocked[item.ID] = BlockedItem{Reason: fmt.Sprintf("parent %s is not synchronized to %s", parent.ID, remoteName), Hint: "Include or synchronize the parent first, choose another parent, or detach the parent reference."}
					continue
				}
			}
		}
		if strings.TrimSpace(item.Milestone) == "" {
			continue
		}
		m := resolveMilestoneRef(milestoneByRef, item.Milestone)
		if m == nil {
			blocked[item.ID] = BlockedItem{Reason: fmt.Sprintf("references unknown local milestone %q", item.Milestone), Hint: fmt.Sprintf("Choose an existing milestone, import or create %q locally, or remove the milestone reference from the item.", item.Milestone)}
			continue
		}
		ref := m.Remotes[remoteName]
		if strings.TrimSpace(ref.ID) == "" {
			blocked[item.ID] = BlockedItem{Reason: fmt.Sprintf("milestone %s is not synchronized to %s", m.ID, remoteName), Hint: "Run a global synchronization so the milestone is created first, or remove the milestone reference from this item."}
			continue
		}
	}

	// Resolve labels, assignees and statuses before writing anything, so an
	// item that refers to GitLab metadata that does not exist is reported as
	// blocked up front instead of failing halfway through the run. The
	// lookups are prefetched concurrently first; the loop then reads the cache.
	a.prefetchItemMetadata(ctx, resolvers, index, remoteName, items, opts, changes, blocked)
	resolved := map[string]resolvedItem{}
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		if _, isBlocked := blocked[item.ID]; isBlocked {
			continue
		}
		switch changes[item.ID].Action {
		case ActionCreate, ActionUpdate, ActionClose:
		default:
			continue
		}
		refs, err := a.resolveItem(ctx, resolvers, index, remoteName, item, changes[item.ID].Action)
		if err != nil {
			var notFound *gitlabremote.NotFoundError
			var target *targetError
			switch {
			case errors.As(err, &notFound):
				blocked[item.ID] = BlockedItem{Reason: err.Error(), Hint: hintFor(err)}
			case errors.As(err, &target):
				blocked[item.ID] = BlockedItem{Reason: err.Error(), Hint: "Check the project's gitlab mapping (remote and path) or the remote's group_path."}
			case ctx.Err() != nil:
				return milestoneResult, ctx.Err()
			case gitlabremote.IsUnauthorized(err):
				return milestoneResult, fmt.Errorf("GitLab rejected the access token; check the remote's token_env: %w", err)
			}
			// Other errors (e.g. a transient GitLab failure) are retried when
			// the item is applied, where they are recorded against it.
			continue
		}
		resolved[item.ID] = refs
	}

	order, err := topologicalApplyOrder(items, opts)
	if err != nil {
		return milestoneResult, err
	}

	result := milestoneResult
	selectedCount := 0
	for _, item := range order {
		if opts.selected(item.ID) {
			selectedCount++
		}
	}

	// State shared by concurrent writes: counters, the sync snapshot and the
	// progress callback.
	var stateMu gosync.Mutex
	count := func(update func(*ApplyResult)) {
		stateMu.Lock()
		defer stateMu.Unlock()
		update(&result)
	}
	// Baselines are recorded in memory and written to disk in batches: the
	// state file holds every item, so rewriting it after each one made large
	// syncs write megabytes. A baseline lost in a crash is harmless: local
	// files are saved at once, and an item whose sides match is adopted as
	// synchronized on the next run (see inSync).
	pendingState := 0
	lastStateFlush := time.Now()
	flushState := func() error { // callers hold stateMu
		if pendingState == 0 {
			return nil
		}
		pendingState = 0
		lastStateFlush = time.Now()
		return a.store.Save(snapshot)
	}
	saveState := func(item *domain.WorkItem, remoteItem gitlabremote.WorkItem) error {
		stateMu.Lock()
		defer stateMu.Unlock()
		recordProgress(remoteName, &snapshot, item, remoteItem)
		pendingState++
		if pendingState >= stateFlushItems || time.Since(lastStateFlush) >= stateFlushInterval {
			return flushState()
		}
		return nil
	}
	// saveStateNow records a baseline that must survive a crash: one that
	// differs from the local item, which inSync cannot recover.
	saveStateNow := func(item *domain.WorkItem, remoteItem gitlabremote.WorkItem) error {
		stateMu.Lock()
		defer stateMu.Unlock()
		recordProgress(remoteName, &snapshot, item, remoteItem)
		pendingState++
		return flushState()
	}
	defer func() {
		// Best effort on early returns; the normal path flushes explicitly
		// and reports a failure.
		stateMu.Lock()
		defer stateMu.Unlock()
		_ = flushState()
	}()

	// applyOne applies a single work item change. Failures are returned to the
	// loop below, which records them against the item and carries on, except
	// for the fatal ones (credentials, local writes, cancellation).
	applyOne := func(ctx context.Context, item *domain.WorkItem, change Change) error {
		if change.Action == ActionNoop {
			if remoteItem, ok := adoptBaseline[item.ID]; ok {
				if err := saveState(item, remoteItem); err != nil {
					return localWrite(fmt.Errorf("adopt baseline for %s %s: %w", item.Kind, item.ID, err))
				}
			} else if remoteItem, ok := remoteItems[item.ID]; ok {
				// The remote updatedAt may have advanced for unmanaged data such as
				// comments. Persist the verified remote half of the baseline and clear
				// any pending incremental candidate.
				if err := saveState(item, remoteItem); err != nil {
					return localWrite(fmt.Errorf("refresh baseline for %s %s: %w", item.Kind, item.ID, err))
				}
			}
			count(func(r *ApplyResult) { r.Skipped++ })
			return nil
		}
		if change.Action == ActionPull {
			remoteItem := remoteItems[item.ID]
			// Pull into a copy so a mapping error leaves the item untouched.
			pulled := cloneWorkItem(item)
			if err := pullWorkItem(pulled, remoteItem, remoteName, index, milestoneByRef); err != nil {
				return &itemError{action: ActionPull, err: err, hint: "Import or map the GitLab parent or milestone locally, then sync again."}
			}
			if err := a.repo.Save(pulled); err != nil {
				return localWrite(err)
			}
			*item = *pulled
			if err := saveState(item, remoteItem); err != nil {
				return localWrite(err)
			}
			count(func(r *ApplyResult) { r.Pulled++ })
			return nil
		}

		parentID := ""
		if item.Parent != "" {
			parent := index.Item(item.Parent)
			if parent == nil {
				return &blockedError{
					reason: fmt.Sprintf("references unknown local parent %q", item.Parent),
					hint:   "Choose an existing local parent or detach the stale parent reference.",
				}
			}
			pref := parent.Remotes[remoteName]
			if strings.TrimSpace(pref.ID) == "" {
				return &blockedError{
					reason: fmt.Sprintf("parent %s could not be synchronized to %s in this run", parent.ID, remoteName),
					hint:   "Fix the parent's problem first; this item follows on the next sync.",
				}
			}
			parentID = pref.ID
		}

		milestoneID, err := resolveMilestone(milestoneByRef, item.Milestone, remoteName)
		if err != nil {
			return &blockedError{reason: err.Error(), hint: "Synchronize the milestone first or remove it from the item."}
		}

		refs, ok := resolved[item.ID]
		if !ok {
			refs, err = a.resolveItem(ctx, resolvers, index, remoteName, item, change.Action)
			if err != nil {
				var notFound *gitlabremote.NotFoundError
				var target *targetError
				if errors.As(err, &notFound) || errors.As(err, &target) {
					return &blockedError{reason: err.Error(), hint: hintFor(err)}
				}
				return err
			}
		}

		switch change.Action {
		case ActionCreate:
			remoteItem, err := client.Create(ctx, gitlabremote.CreateInput{
				NamespacePath: refs.target.Path,
				TypeID:        refs.typeID,
				Item:          item,
				ParentID:      parentID,
				LabelIDs:      refs.labelIDs,
				AssigneeIDs:   refs.assigneeIDs,
				MilestoneID:   milestoneID,
			})
			if err != nil {
				return fmt.Errorf("create %s %s: %w", item.Kind, item.ID, err)
			}
			if item.Remotes == nil {
				item.Remotes = map[string]domain.RemoteRef{}
			}
			item.Remotes[remoteName] = domain.RemoteRef{ID: remoteItem.ID, IID: remoteItem.IID, Reference: remoteReference(item.Kind, remoteItem.IID)}
			if err := a.repo.Save(item); err != nil {
				// The item now exists in GitLab but the local file does not
				// know it; a retry would create a duplicate. Name the remote
				// item so it can be linked by hand.
				return localWrite(fmt.Errorf("created %s %s in GitLab as %s (id %s) but could not save the reference locally; link it manually before syncing again: %w",
					item.Kind, item.ID, remoteReference(item.Kind, remoteItem.IID), remoteItem.ID, err))
			}
			count(func(r *ApplyResult) { r.Created++ })
			// GitLab status creation support differs across WorkItemCreateInput
			// schemas. Let GitLab apply its lifecycle default during create and
			// then patch an explicitly requested issue status with WorkItemUpdate.
			postCreate := gitlabremote.UpdateInput{}
			needsPostCreateUpdate := false
			if item.Kind == domain.KindIssue && strings.TrimSpace(item.Status) != "" && strings.TrimSpace(refs.statusID) != "" {
				status := refs.statusID
				postCreate.StatusID = &status
				needsPostCreateUpdate = true
			}
			if item.State == "closed" {
				postCreate.StateEvent = "CLOSE"
				needsPostCreateUpdate = true
			}
			if needsPostCreateUpdate {
				finalized, err := client.Update(ctx, remoteItem.ID, postCreate)
				if err != nil {
					// Record the baseline as GitLab has it now, so the next run
					// sees a plain local change (state, status) to push rather
					// than a conflict on an item without a baseline.
					asCreated := cloneWorkItem(item)
					asCreated.State = strings.ToLower(remoteItem.State)
					asCreated.Status = remoteItem.Status
					if saveErr := saveStateNow(asCreated, remoteItem); saveErr != nil {
						return localWrite(saveErr)
					}
					return &itemError{
						action:    ActionCreate,
						err:       fmt.Errorf("created %s %s in GitLab as %s, but setting its state or status failed: %w", item.Kind, item.ID, remoteReference(item.Kind, remoteItem.IID), err),
						hint:      "The item exists in GitLab; the next sync applies its state and status again.",
						retryable: true,
					}
				}
				remoteItem = finalized
			}
			if err := saveState(item, remoteItem); err != nil {
				return localWrite(err)
			}

		case ActionUpdate, ActionClose:
			ref := item.Remotes[remoteName]
			current, ok := remoteItems[item.ID]
			if !ok {
				return fmt.Errorf("remote work item %s was not prefetched for %s %s", ref.ID, item.Kind, item.ID)
			}
			add, remove := labelDiff(current.LabelIDs, refs.labelIDs)
			stateEvent := ""
			if item.State == "closed" && !strings.EqualFold(current.State, "closed") {
				stateEvent = "CLOSE"
			}
			if item.State != "closed" && strings.EqualFold(current.State, "closed") {
				stateEvent = "REOPEN"
			}

			update := gitlabremote.UpdateInput{
				AddLabelIDs:    add,
				RemoveLabelIDs: remove,
				StateEvent:     stateEvent,
			}

			if item.Title != current.Title {
				title := item.Title
				update.Title = &title
			}
			if normalizeManagedDescription(item.Description) != normalizeManagedDescription(current.Description) {
				description := item.Description
				update.Description = &description
			}

			currentParent := strings.TrimSpace(current.ParentID)
			if parentID != currentParent {
				parent := parentID
				update.ParentID = &parent
			}

			if !sameStringsFold(item.Assignees, current.Assignees) {
				update.SetAssignees = true
				update.AssigneeIDs = refs.assigneeIDs
			}

			currentMilestone := strings.TrimSpace(current.MilestoneID)
			desiredMilestone := strings.TrimSpace(milestoneID)
			if !sameMilestoneID(currentMilestone, desiredMilestone) {
				milestone := desiredMilestone
				update.MilestoneID = &milestone
			}

			if item.Kind == domain.KindIssue && !strings.EqualFold(strings.TrimSpace(item.Status), strings.TrimSpace(current.Status)) {
				status := refs.statusID
				update.StatusID = &status
			}
			if !sameWeight(item.Weight, current.Weight) {
				update.SetWeight = true
				update.Weight = cloneWeight(item.Weight)
			}

			remoteItem, err := client.Update(ctx, ref.ID, update)
			if err != nil {
				return fmt.Errorf("update %s %s: %w", item.Kind, item.ID, err)
			}
			updatedRef := ref
			if remoteItem.IID != "" {
				updatedRef.IID = remoteItem.IID
				updatedRef.Reference = remoteReference(item.Kind, remoteItem.IID)
			}
			item.Remotes[remoteName] = updatedRef
			if err := a.repo.Save(item); err != nil {
				return localWrite(err)
			}
			if err := saveState(item, remoteItem); err != nil {
				return localWrite(err)
			}
			if change.Action == ActionClose {
				count(func(r *ApplyResult) { r.Closed++ })
			} else {
				count(func(r *ApplyResult) { r.Updated++ })
			}
		}
		return nil
	}

	tracker := &failureTracker{}
	outcomes := make(map[string]itemOutcome, selectedCount)
	processed := 0
	reportDone := func(item *domain.WorkItem, outcome ItemOutcome) {
		processed++
		opts.reportProgress(ProgressEvent{Phase: ProgressItems, PhaseIndex: 5, Current: processed, Total: selectedCount, ItemID: item.ID, ItemTitle: item.Title, Kind: item.Kind, Outcome: outcome, Message: fmt.Sprintf("Synchronized %s %s", item.Kind, item.Title)})
	}
	// record turns the error of one item into its outcome. It returns a
	// non-nil error when the whole run must stop. Callers hold stateMu.
	record := func(ctx context.Context, item *domain.WorkItem, change Change, err error) error {
		if err == nil {
			tracker.success()
			outcomes[item.ID] = itemOutcome{synced: true}
			reportDone(item, outcomeOf(change.Action))
			return nil
		}
		var blockedErr *blockedError
		if errors.As(err, &blockedErr) {
			outcomes[item.ID] = itemOutcome{blocked: &BlockedItem{
				ID: item.ID, Kind: item.Kind, Title: item.Title, Reason: blockedErr.reason, Hint: blockedErr.hint,
			}}
			reportDone(item, OutcomeBlocked)
			return nil
		}
		keep, fatal := tracker.classify(ctx, err)
		if keep {
			failed := newFailedItem(item.ID, item.Kind, item.Title, change.Action, err)
			outcomes[item.ID] = itemOutcome{failed: &failed}
			reportDone(item, OutcomeFailed)
		}
		return fatal
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressItems, PhaseIndex: 5, Current: 0, Total: selectedCount, Message: "Applying work item changes", Indeterminate: selectedCount == 0})

	// Phase A: outcomes that need no GitLab call (blocked, unchanged,
	// pulled), in dependency order. Pulls rewrite local items, so they run
	// before any concurrent write reads them.
	var writes []*domain.WorkItem
	for _, item := range order {
		if !opts.selected(item.ID) {
			continue
		}
		if blockedItem, isBlocked := blocked[item.ID]; isBlocked {
			blockedItem.ID = item.ID
			blockedItem.Kind = item.Kind
			blockedItem.Title = item.Title
			outcomes[item.ID] = itemOutcome{blocked: &blockedItem}
			reportDone(item, OutcomeBlocked)
			continue
		}
		change := changes[item.ID]
		switch change.Action {
		case ActionCreate, ActionUpdate, ActionClose:
			writes = append(writes, item)
			continue
		}
		if fatal := record(ctx, item, change, applyOne(ctx, item, change)); fatal != nil {
			return assembleItemOutcomes(result, order, outcomes), fatal
		}
	}

	// Phase B: GitLab writes, up to writeConcurrency at a time. An item waits
	// for its parent when the parent is written in this run, so the parent's
	// GitLab ID is known before the child refers to it.
	//
	// A fatal error stops new writes from starting (writeCtx) but lets the
	// writes already sent finish with the run's context: cancelling a create
	// GitLab may already have performed would lose its link and duplicate it
	// on the next sync.
	writeCtx, stopWrites := context.WithCancel(ctx)
	defer stopWrites()
	done := make(map[string]chan struct{}, len(writes))
	for _, item := range writes {
		done[item.ID] = make(chan struct{})
	}
	slots := make(chan struct{}, writeConcurrency)
	var fatalErr error
	var wg gosync.WaitGroup
	for _, item := range writes {
		var waitFor chan struct{}
		if parent := index.Item(item.Parent); parent != nil {
			waitFor = done[parent.ID]
		}
		wg.Add(1)
		go func(item *domain.WorkItem, waitFor chan struct{}) {
			defer wg.Done()
			defer close(done[item.ID])
			if waitFor != nil {
				select {
				case <-waitFor:
				case <-writeCtx.Done():
					return
				}
			}
			select {
			case slots <- struct{}{}:
			case <-writeCtx.Done():
				return
			}
			defer func() { <-slots }()
			if writeCtx.Err() != nil {
				return // the run stopped while this item waited: not reached
			}
			change := changes[item.ID]
			err := applyOne(ctx, item, change)
			stateMu.Lock()
			defer stateMu.Unlock()
			if fatal := record(ctx, item, change, err); fatal != nil && fatalErr == nil {
				fatalErr = fatal
				stopWrites()
			}
		}(item, waitFor)
	}
	wg.Wait()
	result = assembleItemOutcomes(result, order, outcomes)
	if fatalErr != nil {
		return result, fatalErr
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressItems, PhaseIndex: 5, Current: selectedCount, Total: selectedCount, Message: "Work items synchronized"})

	opts.reportProgress(ProgressEvent{Phase: ProgressFinalize, PhaseIndex: 6, Current: 0, Total: 1, Message: "Saving synchronization state"})
	stateMu.Lock()
	if plan.HasChanges() {
		snapshot.RefreshedAt = time.Now().UTC()
		pendingState++
	}
	err = flushState()
	stateMu.Unlock()
	if err != nil {
		return result, localWrite(err)
	}
	opts.reportProgress(ProgressEvent{Phase: ProgressFinalize, PhaseIndex: 6, Current: 1, Total: 1, Message: "Synchronization completed"})
	return result, nil
}

func (a *Applier) applyDependencyResolutions(items []*domain.WorkItem, opts ApplyOptions) error {
	if len(opts.DependencyResolutions) == 0 {
		return nil
	}
	index := NewPortfolioIndex(items, nil, nil, "")
	milestones, err := a.milestones.List()
	if err != nil {
		return err
	}
	milestoneByRef := map[string]*domain.Milestone{}
	for _, milestone := range milestones {
		milestoneByRef[milestone.ID] = milestone
		milestoneByRef[milestone.Slug] = milestone
		milestoneByRef[strings.ToLower(milestone.Title)] = milestone
	}
	for _, item := range items {
		resolution, ok := opts.DependencyResolutions[item.ID]
		if !ok || !opts.selected(item.ID) {
			continue
		}
		changed := false
		if choice := resolution.Parent; choice != nil {
			switch choice.Action {
			case DependencyDetach:
				item.Parent = ""
				changed = true
			case DependencyReplace:
				replacement := strings.TrimSpace(choice.Replacement)
				if replacement == "" || index.Item(replacement) == nil {
					return fmt.Errorf("cannot replace parent of %s: unknown local work item %q", item.ID, replacement)
				}
				if replacement == item.ID {
					return fmt.Errorf("cannot replace parent of %s with itself", item.ID)
				}
				item.Parent = replacement
				changed = true
			case "", DependencyBlock:
			default:
				return fmt.Errorf("invalid parent dependency action %q for %s", choice.Action, item.ID)
			}
		}
		if choice := resolution.Milestone; choice != nil {
			switch choice.Action {
			case DependencyDetach:
				item.Milestone = ""
				changed = true
			case DependencyReplace:
				replacement := strings.TrimSpace(choice.Replacement)
				milestone := resolveMilestoneRef(milestoneByRef, replacement)
				if milestone == nil {
					return fmt.Errorf("cannot replace milestone of %s: unknown local milestone %q", item.ID, replacement)
				}
				item.Milestone = milestone.ID
				changed = true
			case "", DependencyBlock:
			default:
				return fmt.Errorf("invalid milestone dependency action %q for %s", choice.Action, item.ID)
			}
		}
		if changed {
			item.UpdatedAt = time.Now().UTC()
			if err := a.repo.Save(item); err != nil {
				return fmt.Errorf("save dependency resolution for %s %s: %w", item.Kind, item.ID, err)
			}
		}
	}
	return nil
}

// recordProgress records item and remoteItem as synchronized in snapshot,
// in memory.
func recordProgress(remote string, snapshot *Snapshot, item *domain.WorkItem, remoteItem gitlabremote.WorkItem) {
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	ref := item.Remotes[remote]
	snapshot.Remote = remote
	snapshot.RefreshedAt = time.Now().UTC()
	snapshot.Items[item.ID] = adoptedBaseline(remote, item, remoteItem)
	delete(snapshot.PendingRemoteChanges, ref.ID)
}

func pullWorkItem(item *domain.WorkItem, remoteItem gitlabremote.WorkItem, remoteName string, index *PortfolioIndex, milestoneByRef map[string]*domain.Milestone) error {
	item.Title = remoteItem.Title
	item.Description = remoteItem.Description
	item.State = strings.ToLower(remoteItem.State)
	item.Status = remoteItem.Status
	item.Weight = cloneWeight(remoteItem.Weight)
	item.Labels = append([]string(nil), remoteItem.Labels...)
	item.Assignees = append([]string(nil), remoteItem.Assignees...)
	item.UpdatedAt = time.Now().UTC()

	if remoteItem.ParentID == "" {
		item.Parent = ""
	} else if parent := index.ItemByRemoteID(remoteItem.ParentID); parent != nil {
		item.Parent = parent.ID
	} else {
		return fmt.Errorf("GitLab parent %s is not mapped locally", remoteItem.ParentID)
	}

	item.Milestone = ""
	if remoteItem.MilestoneID != "" {
		for _, m := range milestoneByRef {
			ref, ok := m.Remotes[remoteName]
			if !ok || ref.ID == "" {
				continue
			}
			gid := "gid://gitlab/Milestone/" + ref.ID
			if remoteItem.MilestoneID == gid || remoteItem.MilestoneID == ref.ID {
				item.Milestone = m.ID
				break
			}
		}
		if item.Milestone == "" {
			return fmt.Errorf("GitLab milestone %s is not mapped locally", remoteItem.MilestoneID)
		}
	}

	ref := item.Remotes[remoteName]
	if remoteItem.IID != "" {
		ref.IID = remoteItem.IID
		ref.Reference = remoteReference(item.Kind, remoteItem.IID)
	}
	if remoteItem.WebURL != "" {
		ref.URL = remoteItem.WebURL
	}
	item.Remotes[remoteName] = ref
	return nil
}

func sameWeight(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func cloneWeight(weight *int) *int {
	if weight == nil {
		return nil
	}
	value := *weight
	return &value
}

func sameStringsFold(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	aa := make([]string, len(a))
	bb := make([]string, len(b))
	for i, v := range a {
		aa[i] = strings.ToLower(strings.TrimSpace(v))
	}
	for i, v := range b {
		bb[i] = strings.ToLower(strings.TrimSpace(v))
	}
	sort.Strings(aa)
	sort.Strings(bb)
	for i := range aa {
		if aa[i] != bb[i] {
			return false
		}
	}
	return true
}

func remoteReference(kind domain.Kind, iid string) string {
	if iid == "" {
		return ""
	}
	if kind == domain.KindEpic {
		return "&" + iid
	}
	return "#" + iid
}

func sameMilestoneID(current, desired string) bool {
	current = strings.TrimSpace(current)
	desired = strings.TrimSpace(desired)
	if current == desired {
		return true
	}
	// GraphQL commonly returns a Milestone global ID while local mapping stores
	// the REST numeric ID. Treat both representations as the same milestone.
	if desired != "" && current == "gid://gitlab/Milestone/"+desired {
		return true
	}
	if current != "" && desired == "gid://gitlab/Milestone/"+current {
		return true
	}
	return false
}

func labelDiff(current, desired []string) (add, remove []string) {
	c := map[string]bool{}
	d := map[string]bool{}
	for _, x := range current {
		c[x] = true
	}
	for _, x := range desired {
		d[x] = true
	}
	for x := range d {
		if !c[x] {
			add = append(add, x)
		}
	}
	for x := range c {
		if !d[x] {
			remove = append(remove, x)
		}
	}
	sort.Strings(add)
	sort.Strings(remove)
	return
}

func topologicalApplyOrder(items []*domain.WorkItem, opts ApplyOptions) ([]*domain.WorkItem, error) {
	if len(opts.ItemIDs) == 0 {
		return topologicalOrder(items)
	}
	index := NewPortfolioIndex(items, nil, nil, "")
	selected := map[string]bool{}
	for _, id := range opts.ItemIDs {
		selected[id] = true
	}
	state := map[string]int{}
	var out []*domain.WorkItem
	var visit func(*domain.WorkItem) error
	visit = func(item *domain.WorkItem) error {
		if state[item.ID] == 2 {
			return nil
		}
		if state[item.ID] == 1 {
			return fmt.Errorf("cycle detected in selected parent hierarchy at %s", item.ID)
		}
		state[item.ID] = 1
		if item.Parent != "" {
			parent := index.Item(item.Parent)
			if parent != nil && selected[parent.ID] {
				if err := visit(parent); err != nil {
					return err
				}
			}
		}
		state[item.ID] = 2
		out = append(out, item)
		return nil
	}
	for _, item := range items {
		if selected[item.ID] {
			if err := visit(item); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func topologicalOrder(items []*domain.WorkItem) ([]*domain.WorkItem, error) {
	index := NewPortfolioIndex(items, nil, nil, "")
	state := map[string]int{}
	out := make([]*domain.WorkItem, 0, len(items))
	var visit func(*domain.WorkItem) error
	visit = func(item *domain.WorkItem) error {
		if state[item.ID] == 2 {
			return nil
		}
		if state[item.ID] == 1 {
			return fmt.Errorf("cycle detected in parent hierarchy at %s", item.ID)
		}
		state[item.ID] = 1
		if item.Parent != "" {
			parent := index.Item(item.Parent)
			if parent != nil {
				if err := visit(parent); err != nil {
					return err
				}
			}
		}
		state[item.ID] = 2
		out = append(out, item)
		return nil
	}

	// Epics first when no explicit relation, then issues, for deterministic creation.
	sorted := append([]*domain.WorkItem(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Kind != sorted[j].Kind {
			return sorted[i].Kind == domain.KindEpic
		}
		return sorted[i].Title < sorted[j].Title
	})
	for _, item := range sorted {
		if err := visit(item); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// RemoteSnapshot builds a synchronization baseline from the current local items
// and the actual GitLab updatedAt timestamps of linked work items.
func RemoteSnapshot(ctx context.Context, cfg config.Config, remoteName string, items []*domain.WorkItem) (Snapshot, error) {
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return Snapshot{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	if remoteCfg.Type != "gitlab" {
		return Snapshot{}, fmt.Errorf("remote snapshot only supports gitlab remotes, got %q", remoteCfg.Type)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return Snapshot{}, err
	}

	snapshot := SnapshotFromItems(remoteName, items)
	remoteIDs := make([]string, 0, len(items))
	for _, item := range items {
		if ref, ok := item.Remotes[remoteName]; ok && strings.TrimSpace(ref.ID) != "" {
			remoteIDs = append(remoteIDs, ref.ID)
		}
	}

	remoteByID, err := client.GetManyDetails(ctx, remoteIDs)
	if err != nil {
		return Snapshot{}, fmt.Errorf("snapshot batch: %w", err)
	}
	if err := cacheRemoteUsers(cfg.Storage.Root, remoteName, remoteByID); err != nil {
		return Snapshot{}, fmt.Errorf("cache GitLab assignees: %w", err)
	}

	for _, item := range items {
		ref, ok := item.Remotes[remoteName]
		if !ok || strings.TrimSpace(ref.ID) == "" {
			continue
		}
		remoteItem, ok := remoteByID[ref.ID]
		if !ok {
			return Snapshot{}, fmt.Errorf("snapshot %s %s: GitLab work item %s was not returned", item.Kind, item.ID, ref.ID)
		}
		entry := snapshot.Items[item.ID]
		entry.RemoteUpdatedAt = remoteItem.UpdatedAt
		entry.RemoteChecksum = RemoteWorkItemChecksum(remoteItem)
		snapshot.Items[item.ID] = entry
	}
	return snapshot, nil
}

// RemoteSnapshotWithMilestones builds a baseline for work items and global group milestones.
func RemoteSnapshotWithMilestones(ctx context.Context, cfg config.Config, remoteName string, items []*domain.WorkItem, milestones []*domain.Milestone) (Snapshot, error) {
	snapshot, err := RemoteSnapshot(ctx, cfg, remoteName, items)
	if err != nil {
		return Snapshot{}, err
	}
	remoteCfg := cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return Snapshot{}, err
	}
	needsRemoteList := false
	for _, milestone := range milestones {
		if ref, linked := milestone.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
			needsRemoteList = true
			break
		}
	}
	remoteByID := map[string]gitlabremote.Milestone{}
	if needsRemoteList {
		remoteMilestones, listErr := client.ListGroupMilestones(ctx, remoteCfg.GroupPath)
		if listErr != nil {
			return Snapshot{}, fmt.Errorf("snapshot milestones: %w", listErr)
		}
		for _, remoteMilestone := range remoteMilestones {
			remoteByID[strconv.Itoa(remoteMilestone.ID)] = remoteMilestone
		}
	}
	for _, m := range milestones {
		ref, ok := m.Remotes[remoteName]
		if !ok || ref.ID == "" {
			continue
		}
		rm, exists := remoteByID[ref.ID]
		if !exists {
			// A stale local link to a deleted milestone must not prevent a
			// baseline from being created for the remaining portfolio.
			continue
		}
		var t time.Time
		if rm.UpdatedAt != "" {
			t, _ = time.Parse(time.RFC3339, rm.UpdatedAt)
		}
		snapshot.Items[m.ID] = SnapshotItem{ID: m.ID, Kind: domain.KindMilestone, Title: m.Title, State: m.State, Checksum: ChecksumMilestone(m), RemoteID: ref.ID, Reference: ref.Reference, RemoteUpdatedAt: t, RemoteChecksum: RemoteMilestoneChecksum(rm)}
	}
	return snapshot, nil
}
