package sync

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

type ApplyOptions struct {
	Force bool
}

type ApplyResult struct {
	Created int
	Updated int
	Closed  int
	Skipped int
}

type Applier struct {
	cfg      config.Config
	repo     *markdown.Repository
	projects *markdown.ProjectRepository
	store    *Store
}

func NewApplier(cfg config.Config, repo *markdown.Repository, projects *markdown.ProjectRepository, store *Store) *Applier {
	return &Applier{cfg: cfg, repo: repo, projects: projects, store: store}
}

func (a *Applier) Apply(ctx context.Context, remoteName string, items []*domain.WorkItem, opts ApplyOptions) (ApplyResult, error) {
	remoteCfg, ok := a.cfg.Remotes[remoteName]
	if !ok {
		return ApplyResult{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	if remoteCfg.Type != "gitlab" {
		return ApplyResult{}, fmt.Errorf("sync apply only supports gitlab remotes, got %q", remoteCfg.Type)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return ApplyResult{}, err
	}

	snapshot, err := a.store.Load(remoteName)
	if err != nil {
		return ApplyResult{}, err
	}
	planner := NewPlanner(a.store)
	plan, err := planner.Plan(remoteName, items)
	if err != nil {
		return ApplyResult{}, err
	}

	byID := map[string]*domain.WorkItem{}
	for _, item := range items {
		byID[item.ID] = item
	}

	projectByID := map[string]*domain.Project{}
	projects, err := a.projects.List()
	if err != nil {
		return ApplyResult{}, err
	}
	for _, p := range projects {
		projectByID[p.ID] = p
	}

	changes := map[string]Change{}
	for _, c := range plan.Changes {
		changes[c.ID] = c
	}

	// Remote preflight: only items that will be mutated need an optimistic-lock check.
	remoteTimes := map[string]time.Time{}
	for _, item := range items {
		if changes[item.ID].Action == ActionNoop {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || ref.ID == "" {
			continue
		}
		remoteItem, err := client.Get(ctx, ref.ID)
		if err != nil {
			return ApplyResult{}, fmt.Errorf("preflight %s %s: %w", item.Kind, item.ID, err)
		}
		remoteTimes[item.ID] = remoteItem.UpdatedAt
		prev, known := snapshot.Items[item.ID]
		if !known {
			if !opts.Force {
				return ApplyResult{}, fmt.Errorf("%s %s has a GitLab link but no sync baseline; run sync snapshot or use --force", item.Kind, item.ID)
			}
			continue
		}
		if prev.RemoteUpdatedAt.IsZero() && !opts.Force {
			return ApplyResult{}, fmt.Errorf("%s %s has no remote timestamp in the sync baseline; use --force once to establish a GitLab baseline", item.Kind, item.ID)
		}
		if remoteItem.UpdatedAt.After(prev.RemoteUpdatedAt.Add(time.Second)) && !opts.Force {
			return ApplyResult{}, fmt.Errorf("remote %s %s changed in GitLab at %s after baseline %s; refusing to overwrite (use --force to override)", item.Kind, item.ID, remoteItem.UpdatedAt.Format(time.RFC3339), prev.RemoteUpdatedAt.Format(time.RFC3339))
		}
	}

	order, err := topologicalOrder(items)
	if err != nil {
		return ApplyResult{}, err
	}

	result := ApplyResult{}
	for _, item := range order {
		change := changes[item.ID]
		if change.Action == ActionNoop {
			result.Skipped++
			continue
		}

		var project *domain.Project
		if item.Kind == domain.KindIssue {
			project = projectByID[item.Project]
		}
		target, err := ResolveTarget(a.cfg, remoteName, item, project)
		if err != nil {
			return result, err
		}

		parentID := ""
		if item.Parent != "" {
			parent := resolveItemRef(byID, items, item.Parent)
			if parent == nil {
				return result, fmt.Errorf("%s %s references unknown parent %q", item.Kind, item.ID, item.Parent)
			}
			pref, ok := parent.Remotes[remoteName]
			if !ok || pref.ID == "" {
				return result, fmt.Errorf("parent %s has not been synchronized to %s", parent.ID, remoteName)
			}
			parentID = pref.ID
		}

		labelIDs, err := client.ResolveLabels(ctx, string(target.Scope), target.Path, item.Labels)
		if err != nil {
			return result, fmt.Errorf("resolve labels for %s %s: %w", item.Kind, item.ID, err)
		}
		assigneeIDs, err := client.ResolveUsers(ctx, item.Assignees)
		if err != nil {
			return result, fmt.Errorf("resolve assignees for %s %s: %w", item.Kind, item.ID, err)
		}

		switch change.Action {
		case ActionCreate:
			typeID, err := client.WorkItemTypeID(ctx, target.Path, item.Kind)
			if err != nil {
				return result, fmt.Errorf("resolve work item type for %s %s: %w", item.Kind, item.ID, err)
			}
			remoteItem, err := client.Create(ctx, gitlabremote.CreateInput{NamespacePath: target.Path, TypeID: typeID, Item: item, ParentID: parentID, LabelIDs: labelIDs, AssigneeIDs: assigneeIDs})
			if err != nil {
				return result, fmt.Errorf("create %s %s: %w", item.Kind, item.ID, err)
			}
			if item.Remotes == nil {
				item.Remotes = map[string]domain.RemoteRef{}
			}
			item.Remotes[remoteName] = domain.RemoteRef{ID: remoteItem.ID, IID: remoteItem.IID, Reference: remoteReference(item.Kind, remoteItem.IID)}
			if err := a.repo.Save(item); err != nil {
				return result, fmt.Errorf("save remote reference for %s %s: %w", item.Kind, item.ID, err)
			}
			if item.State == "closed" {
				parent := parentID
				remoteItem, err = client.Update(ctx, remoteItem.ID, gitlabremote.UpdateInput{Item: item, ParentID: &parent, AssigneeIDs: assigneeIDs, SetAssignees: true, StateEvent: "CLOSE"})
				if err != nil {
					return result, fmt.Errorf("close newly created %s %s: %w", item.Kind, item.ID, err)
				}
			}
			remoteTimes[item.ID] = remoteItem.UpdatedAt
			if err := saveProgress(a.store, remoteName, &snapshot, item, remoteTimes[item.ID]); err != nil {
				return result, err
			}
			result.Created++

		case ActionUpdate, ActionClose:
			ref := item.Remotes[remoteName]
			current, err := client.Get(ctx, ref.ID)
			if err != nil {
				return result, err
			}
			add, remove := labelDiff(current.LabelIDs, labelIDs)
			parent := parentID
			stateEvent := ""
			if item.State == "closed" && !strings.EqualFold(current.State, "closed") {
				stateEvent = "CLOSE"
			}
			if item.State != "closed" && strings.EqualFold(current.State, "closed") {
				stateEvent = "REOPEN"
			}
			remoteItem, err := client.Update(ctx, ref.ID, gitlabremote.UpdateInput{Item: item, ParentID: &parent, AddLabelIDs: add, RemoveLabelIDs: remove, AssigneeIDs: assigneeIDs, SetAssignees: true, StateEvent: stateEvent})
			if err != nil {
				return result, fmt.Errorf("update %s %s: %w", item.Kind, item.ID, err)
			}
			updatedRef := ref
			if remoteItem.IID != "" {
				updatedRef.IID = remoteItem.IID
				updatedRef.Reference = remoteReference(item.Kind, remoteItem.IID)
			}
			item.Remotes[remoteName] = updatedRef
			if err := a.repo.Save(item); err != nil {
				return result, err
			}
			remoteTimes[item.ID] = remoteItem.UpdatedAt
			if err := saveProgress(a.store, remoteName, &snapshot, item, remoteTimes[item.ID]); err != nil {
				return result, err
			}
			if change.Action == ActionClose {
				result.Closed++
			} else {
				result.Updated++
			}
		}
	}

	if plan.HasChanges() {
		snapshot.RefreshedAt = time.Now().UTC()
		if err := a.store.Save(snapshot); err != nil {
			return result, err
		}
	}
	return result, nil
}

func saveProgress(store *Store, remote string, snapshot *Snapshot, item *domain.WorkItem, remoteUpdatedAt time.Time) error {
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	ref := item.Remotes[remote]
	snapshot.Remote = remote
	snapshot.RefreshedAt = time.Now().UTC()
	snapshot.Items[item.ID] = SnapshotItem{ID: item.ID, Kind: item.Kind, Title: item.Title, State: item.State, Checksum: Checksum(item), RemoteID: ref.ID, Reference: ref.Reference, RemoteUpdatedAt: remoteUpdatedAt}
	return store.Save(*snapshot)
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

func resolveItemRef(byID map[string]*domain.WorkItem, all []*domain.WorkItem, ref string) *domain.WorkItem {
	if v := byID[ref]; v != nil {
		return v
	}
	for _, i := range all {
		if i.Slug == ref || strings.EqualFold(i.Title, ref) {
			return i
		}
	}
	return nil
}

func topologicalOrder(items []*domain.WorkItem) ([]*domain.WorkItem, error) {
	byID := map[string]*domain.WorkItem{}
	for _, i := range items {
		byID[i.ID] = i
	}
	state := map[string]int{}
	out := make([]*domain.WorkItem, 0, len(items))
	var visit func(*domain.WorkItem) error
	visit = func(i *domain.WorkItem) error {
		if state[i.ID] == 2 {
			return nil
		}
		if state[i.ID] == 1 {
			return fmt.Errorf("cycle detected in parent hierarchy at %s", i.ID)
		}
		state[i.ID] = 1
		if i.Parent != "" {
			p := resolveItemRef(byID, items, i.Parent)
			if p == nil {
				return fmt.Errorf("%s %s references unknown parent %q", i.Kind, i.ID, i.Parent)
			}
			if err := visit(p); err != nil {
				return err
			}
		}
		state[i.ID] = 2
		out = append(out, i)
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
	for _, i := range sorted {
		if err := visit(i); err != nil {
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
	for _, item := range items {
		ref, ok := item.Remotes[remoteName]
		if !ok || ref.ID == "" {
			continue
		}
		remoteItem, err := client.Get(ctx, ref.ID)
		if err != nil {
			return Snapshot{}, fmt.Errorf("snapshot %s %s: %w", item.Kind, item.ID, err)
		}
		entry := snapshot.Items[item.ID]
		entry.RemoteUpdatedAt = remoteItem.UpdatedAt
		snapshot.Items[item.ID] = entry
	}
	return snapshot, nil
}
