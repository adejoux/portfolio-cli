package importer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

// GitLabOptions controls a targeted import from a configured GitLab remote.
type GitLabOptions struct {
	RemoteName   string
	GroupPath    string
	ProjectID    string
	ProjectPath  string
	Update       bool
	DryRun       bool
	WithChildren bool
}

// GitLabImporter imports GitLab Work Items into the Markdown source of truth.
// GitLab IDs are stored only as remote mappings; local IDs remain stable.
type GitLabImporter struct {
	client     *gitlabremote.Client
	items      *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
	syncStore  *portfoliosync.Store
	userCache  *usercache.Store
}

func NewGitLab(client *gitlabremote.Client, items *markdown.Repository, projects *markdown.ProjectRepository, milestones *markdown.MilestoneRepository) *GitLabImporter {
	var syncStore *portfoliosync.Store
	var users *usercache.Store
	if items != nil {
		syncStore = portfoliosync.NewStore(items.Root())
		users = usercache.NewStore(items.Root())
	}
	return &GitLabImporter{
		client: client, items: items, projects: projects, milestones: milestones,
		syncStore: syncStore, userCache: users,
	}
}

// ImportEpic imports one group-scoped epic by IID. Missing parent epics and a
// referenced group milestone are imported automatically.
func (i *GitLabImporter) ImportEpic(ctx context.Context, iid string, opts GitLabOptions) ([]Result, error) {
	if strings.TrimSpace(opts.GroupPath) == "" {
		return nil, fmt.Errorf("GitLab remote group_path is required to import an epic")
	}
	remote, err := i.client.GetByIID(ctx, opts.GroupPath, iid)
	if err != nil {
		return nil, err
	}
	if remote.Kind != domain.KindEpic {
		return nil, fmt.Errorf("GitLab work item %s in %q is %s, not an epic", iid, opts.GroupPath, remote.Kind)
	}
	var results []Result
	root, err := i.importWorkItem(ctx, remote, "", opts, &results, map[string]bool{}, nil)
	if err != nil {
		return results, err
	}
	if opts.WithChildren {
		if err := i.importChildren(ctx, remote, root, opts, &results, map[string]bool{}); err != nil {
			return results, err
		}
		if !opts.DryRun && i.syncStore != nil {
			if err := i.recordEpicCollection(opts.RemoteName, root.ID); err != nil {
				return results, fmt.Errorf("record tracked descendants for epic %s: %w", iid, err)
			}
		}
	}
	return results, nil
}

func (i *GitLabImporter) recordEpicCollection(remoteName, localID string) error {
	epics, err := i.items.List(domain.KindEpic)
	if err != nil {
		return err
	}
	issues, err := i.items.List(domain.KindIssue)
	if err != nil {
		return err
	}
	projects, err := i.projects.List()
	if err != nil {
		return err
	}
	milestones, err := i.milestones.List()
	if err != nil {
		return err
	}
	items := append(epics, issues...)
	snapshot, err := portfoliosync.LocalCollectionSnapshot(remoteName, portfoliosync.CollectionEpic, localID, items, projects, milestones, true)
	if err != nil {
		return err
	}
	return i.syncStore.RecordCollectionBaseline(remoteName, snapshot)
}

// ImportIssue imports one project-scoped issue by IID. ProjectID is the local
// project identifier and ProjectPath its GitLab full path.
func (i *GitLabImporter) ImportIssue(ctx context.Context, iid string, opts GitLabOptions) ([]Result, error) {
	if strings.TrimSpace(opts.ProjectID) == "" || strings.TrimSpace(opts.ProjectPath) == "" {
		return nil, fmt.Errorf("a local project with a GitLab path is required to import an issue")
	}
	remote, err := i.client.GetByIID(ctx, opts.ProjectPath, iid)
	if err != nil {
		return nil, err
	}
	if remote.Kind != domain.KindIssue {
		return nil, fmt.Errorf("GitLab work item %s in %q is %s, not an issue", iid, opts.ProjectPath, remote.Kind)
	}
	var results []Result
	root, err := i.importWorkItem(ctx, remote, opts.ProjectID, opts, &results, map[string]bool{}, nil)
	if err != nil {
		return results, err
	}
	if opts.WithChildren {
		if err := i.importChildren(ctx, remote, root, opts, &results, map[string]bool{}); err != nil {
			return results, err
		}
	}
	return results, err
}

// ImportRemoteID refreshes one mapped GitLab work item and recursively imports
// any parent or milestone that is missing locally. It is used by forced
// GitLab-to-local synchronization to repair stale local relationships before
// the regular reconciliation pass records its baseline.
func (i *GitLabImporter) ImportRemoteID(ctx context.Context, remoteID string, opts GitLabOptions) ([]Result, error) {
	remote, err := i.client.Get(ctx, strings.TrimSpace(remoteID))
	if err != nil {
		return nil, err
	}
	projectID := ""
	if remote.Kind == domain.KindIssue {
		project, err := i.findProjectByGitLabPath(remote.NamespacePath, opts.RemoteName)
		if err != nil {
			return nil, fmt.Errorf("refresh issue %q: %w", remote.Title, err)
		}
		projectID = project.ID
	}
	opts.Update = true
	var results []Result
	_, err = i.importWorkItem(ctx, remote, projectID, opts, &results, map[string]bool{}, nil)
	return results, err
}

// RefreshMappedWorkItems refreshes the selected linked items from GitLab. An
// empty itemIDs slice selects every linked item, matching sync apply semantics.
func RefreshMappedWorkItems(
	ctx context.Context,
	cfg config.Config,
	remoteName string,
	items *markdown.Repository,
	projects *markdown.ProjectRepository,
	milestones *markdown.MilestoneRepository,
	itemIDs []string,
) ([]Result, error) {
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return nil, fmt.Errorf("remote %q is not configured", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	for _, id := range itemIDs {
		selected[id] = true
	}
	all := []*domain.WorkItem{}
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		listed, err := items.List(kind)
		if err != nil {
			return nil, err
		}
		all = append(all, listed...)
	}
	importer := NewGitLab(client, items, projects, milestones)
	opts := GitLabOptions{RemoteName: remoteName, GroupPath: remoteCfg.GroupPath, Update: true}
	seenRemote := map[string]bool{}
	var results []Result
	for _, item := range all {
		if len(selected) > 0 && !selected[item.ID] {
			continue
		}
		ref := item.Remotes[remoteName]
		remoteID := strings.TrimSpace(ref.ID)
		if remoteID == "" || seenRemote[remoteID] {
			continue
		}
		seenRemote[remoteID] = true
		imported, err := importer.ImportRemoteID(ctx, remoteID, opts)
		if err != nil {
			return results, fmt.Errorf("refresh %s %s from GitLab: %w", item.Kind, item.ID, err)
		}
		results = append(results, imported...)
	}
	return results, nil
}

func (i *GitLabImporter) cacheAssignees(remoteName string, remote gitlabremote.WorkItem) error {
	if i.userCache == nil || len(remote.AssigneeDetails) == 0 {
		return nil
	}
	users := make([]usercache.User, 0, len(remote.AssigneeDetails))
	for _, assignee := range remote.AssigneeDetails {
		users = append(users, usercache.User{Username: assignee.Username, Name: assignee.Name})
	}
	return i.userCache.Upsert(remoteName, users)
}

func (i *GitLabImporter) importWorkItem(ctx context.Context, remote gitlabremote.WorkItem, projectID string, opts GitLabOptions, results *[]Result, visiting map[string]bool, parentOverride *string) (*domain.WorkItem, error) {
	if visiting[remote.ID] {
		return nil, fmt.Errorf("cycle detected while importing GitLab work item %s", remote.ID)
	}
	visiting[remote.ID] = true
	defer delete(visiting, remote.ID)

	if !opts.DryRun {
		if err := i.cacheAssignees(opts.RemoteName, remote); err != nil {
			return nil, fmt.Errorf("cache GitLab assignees for %s %s: %w", remote.Kind, remote.IID, err)
		}
	}

	var parentID string
	if parentOverride != nil {
		parentID = *parentOverride
	} else if remote.ParentID != "" {
		if local, err := i.findByRemoteIDAny(opts.RemoteName, remote.ParentID); err != nil {
			return nil, err
		} else if local != nil {
			parentID = local.ID
		} else {
			parentRemote, err := i.client.Get(ctx, remote.ParentID)
			if err != nil {
				return nil, fmt.Errorf("read parent of %q: %w", remote.Title, err)
			}
			if parentRemote.Kind != domain.KindEpic && parentRemote.Kind != domain.KindIssue {
				return nil, fmt.Errorf("parent %s of %q has unsupported kind %s", remote.ParentID, remote.Title, parentRemote.Kind)
			}
			parentProjectID := ""
			if parentRemote.Kind == domain.KindIssue {
				project, err := i.findProjectByGitLabPath(parentRemote.NamespacePath, opts.RemoteName)
				if err != nil {
					return nil, fmt.Errorf("import parent issue %q: %w", parentRemote.Title, err)
				}
				parentProjectID = project.ID
			}
			parent, err := i.importWorkItem(ctx, parentRemote, parentProjectID, opts, results, visiting, nil)
			if err != nil {
				return nil, err
			}
			parentID = parent.ID
		}
	}

	milestoneID, err := i.importMilestone(ctx, remote, opts)
	if err != nil {
		return nil, err
	}

	existing, err := i.findByRemoteID(remote.Kind, opts.RemoteName, remote.ID)
	if err != nil {
		return nil, err
	}
	if existing != nil && !opts.Update {
		*results = append(*results, Result{Kind: remote.Kind, Action: ActionSkip, RemoteID: remote.ID, LocalID: existing.ID, Title: existing.Title, Path: existing.Path})
		return existing, nil
	}

	now := time.Now().UTC()
	action := ActionCreate
	item := existing
	oldPath := ""
	if item == nil {
		item = &domain.WorkItem{ID: newLocalID(remote.Kind), Kind: remote.Kind, CreatedAt: now}
	} else {
		action = ActionUpdate
		oldPath = item.Path
	}

	if !remote.CreatedAt.IsZero() && item.CreatedAt.IsZero() {
		item.CreatedAt = remote.CreatedAt.UTC()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	item.Title = remote.Title
	item.Slug = uniqueSlug(service.Slug(remote.Title), remote.Kind, item.ID)
	item.Project = ""
	if remote.Kind == domain.KindIssue {
		item.Project = projectID
	}
	item.Parent = parentID
	item.Milestone = milestoneID
	item.Description = remote.Description
	item.State = normalizeState(remote.State)
	item.Status = remote.Status
	item.Weight = cloneWeight(remote.Weight)
	item.Labels = append([]string(nil), remote.Labels...)
	item.Assignees = append([]string(nil), remote.Assignees...)
	item.UpdatedAt = remote.UpdatedAt.UTC()
	if item.UpdatedAt.IsZero() {
		item.UpdatedAt = now
	}
	if item.Remotes == nil {
		item.Remotes = map[string]domain.RemoteRef{}
	}
	prefix := "#"
	if remote.Kind == domain.KindEpic {
		prefix = "&"
	}
	item.Remotes[opts.RemoteName] = domain.RemoteRef{
		ID: remote.ID, IID: remote.IID, Reference: prefix + remote.IID, URL: remote.WebURL,
	}

	if !opts.DryRun {
		if existing != nil && oldPath != "" {
			if err := i.items.Rename(item, oldPath); err != nil {
				return nil, err
			}
		} else if err := i.items.Save(item); err != nil {
			return nil, err
		}
		if i.syncStore != nil {
			if err := i.syncStore.RecordImportedWorkItem(opts.RemoteName, item, remote); err != nil {
				return nil, fmt.Errorf("record sync baseline for %s %s: %w", remote.Kind, remote.IID, err)
			}
		}
	}
	*results = append(*results, Result{Kind: remote.Kind, Action: action, RemoteID: remote.ID, LocalID: item.ID, Title: item.Title, Path: item.Path})
	return item, nil
}

func cloneWeight(weight *int) *int {
	if weight == nil {
		return nil
	}
	value := *weight
	return &value
}

func (i *GitLabImporter) importChildren(ctx context.Context, remote gitlabremote.WorkItem, local *domain.WorkItem, opts GitLabOptions, results *[]Result, visiting map[string]bool) error {
	if visiting[remote.ID] {
		return fmt.Errorf("cycle detected while importing descendants of %s", remote.ID)
	}
	visiting[remote.ID] = true
	defer delete(visiting, remote.ID)

	childIDs, err := i.client.Children(ctx, remote.ID)
	if err != nil {
		return fmt.Errorf("read children of %q: %w", remote.Title, err)
	}
	for _, childID := range childIDs {
		childRemote, err := i.client.Get(ctx, childID)
		if err != nil {
			return fmt.Errorf("read child %s of %q: %w", childID, remote.Title, err)
		}
		projectID := ""
		if childRemote.Kind == domain.KindIssue {
			project, err := i.findProjectByGitLabPath(childRemote.NamespacePath, opts.RemoteName)
			if err != nil {
				return fmt.Errorf("import child issue %q: %w", childRemote.Title, err)
			}
			projectID = project.ID
		}
		childLocal, err := i.importWorkItem(ctx, childRemote, projectID, opts, results, visiting, &local.ID)
		if err != nil {
			return err
		}
		if err := i.importChildren(ctx, childRemote, childLocal, opts, results, visiting); err != nil {
			return err
		}
	}
	return nil
}

func (i *GitLabImporter) findProjectByGitLabPath(path, remoteName string) (*domain.Project, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("GitLab work item does not expose its namespace path")
	}
	projects, err := i.projects.List()
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		if p.GitLab.Path == path && (p.GitLab.Remote == "" || p.GitLab.Remote == remoteName) {
			return p, nil
		}
	}
	return nil, fmt.Errorf("no local project maps GitLab path %q on remote %q", path, remoteName)
}

func (i *GitLabImporter) findByRemoteID(kind domain.Kind, remoteName, remoteID string) (*domain.WorkItem, error) {
	items, err := i.items.List(kind)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if ref, ok := item.Remotes[remoteName]; ok && ref.ID == remoteID {
			return item, nil
		}
	}
	return nil, nil
}

func (i *GitLabImporter) findByRemoteIDAny(remoteName, remoteID string) (*domain.WorkItem, error) {
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		item, err := i.findByRemoteID(kind, remoteName, remoteID)
		if err != nil {
			return nil, err
		}
		if item != nil {
			return item, nil
		}
	}
	return nil, nil
}

func (i *GitLabImporter) importMilestone(ctx context.Context, remote gitlabremote.WorkItem, opts GitLabOptions) (string, error) {
	if remote.MilestoneID == "" {
		return "", nil
	}
	remoteID, err := numericGlobalID(remote.MilestoneID)
	if err != nil {
		return "", fmt.Errorf("milestone on %q: %w", remote.Title, err)
	}
	all, err := i.milestones.List()
	if err != nil {
		return "", err
	}
	for _, m := range all {
		if ref, ok := m.Remotes[opts.RemoteName]; ok && ref.ID == remoteID {
			return m.ID, nil
		}
	}

	rm, err := i.client.GetGroupMilestone(ctx, opts.GroupPath, remoteID)
	if err != nil {
		return "", fmt.Errorf("read GitLab milestone %q: %w", remote.MilestoneTitle, err)
	}
	// Reuse a same-title local milestone that has not been linked yet.
	var m *domain.Milestone
	for _, candidate := range all {
		if strings.EqualFold(candidate.Title, rm.Title) {
			m = candidate
			break
		}
	}
	now := time.Now().UTC()
	oldPath := ""
	if m == nil {
		m = &domain.Milestone{ID: newMilestoneLocalID(), CreatedAt: now}
	} else {
		oldPath = m.Path
	}
	m.Title = rm.Title
	m.Slug = uniqueMilestoneSlug(service.Slug(rm.Title), m.ID)
	m.Description = rm.Description
	m.State = normalizeState(rm.State)
	m.StartDate = rm.StartDate
	m.DueDate = rm.DueDate
	m.UpdatedAt = now
	if m.Remotes == nil {
		m.Remotes = map[string]domain.RemoteRef{}
	}
	m.Remotes[opts.RemoteName] = domain.RemoteRef{
		ID: remoteID, IID: strconv.Itoa(rm.IID), Reference: "%" + strconv.Itoa(rm.IID), URL: rm.WebURL,
	}
	if !opts.DryRun {
		if oldPath != "" {
			if err := i.milestones.Rename(m, oldPath); err != nil {
				return "", err
			}
		} else if err := i.milestones.Save(m); err != nil {
			return "", err
		}
		if i.syncStore != nil {
			if err := i.syncStore.RecordImportedMilestone(opts.RemoteName, m, rm); err != nil {
				return "", fmt.Errorf("record sync baseline for milestone %s: %w", rm.Title, err)
			}
		}
	}
	return m.ID, nil
}

func numericGlobalID(gid string) (string, error) {
	gid = strings.TrimSpace(gid)
	pos := strings.LastIndex(gid, "/")
	if pos < 0 || pos == len(gid)-1 {
		return "", fmt.Errorf("invalid GitLab global ID %q", gid)
	}
	id := gid[pos+1:]
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return "", fmt.Errorf("invalid GitLab global ID %q", gid)
	}
	return id, nil
}

func newMilestoneLocalID() string {
	id := newLocalID(domain.KindIssue)
	return "mil_" + strings.TrimPrefix(id, "iss_")
}

func uniqueMilestoneSlug(base, id string) string {
	if base == "" {
		base = "milestone"
	}
	suffix := id
	if pos := strings.LastIndex(id, "_"); pos >= 0 {
		suffix = id[pos+1:]
	}
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return base + "-" + suffix
}
