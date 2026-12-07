package sync

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type CollectionKind string

const (
	CollectionProject   CollectionKind = "project"
	CollectionMilestone CollectionKind = "milestone"
	CollectionEpic      CollectionKind = "epic"
)

type CollectionMember struct {
	Kind        domain.Kind `json:"kind"`
	RemoteID    string      `json:"remoteId"`
	IID         string      `json:"iid,omitempty"`
	ProjectPath string      `json:"projectPath,omitempty"`
	ParentID    string      `json:"parentRemoteId,omitempty"`
	LocalID     string      `json:"localId,omitempty"`
	Title       string      `json:"title,omitempty"`
	State       string      `json:"state,omitempty"`
}

type CollectionSnapshot struct {
	Key           string             `json:"key"`
	Kind          CollectionKind     `json:"kind"`
	LocalID       string             `json:"localId"`
	Title         string             `json:"title,omitempty"`
	RemoteID      string             `json:"remoteId,omitempty"`
	RemotePath    string             `json:"remotePath,omitempty"`
	IncludeClosed bool               `json:"includeClosed,omitempty"`
	Members       []CollectionMember `json:"members"`
	RefreshedAt   time.Time          `json:"refreshedAt,omitempty"`
}

type CollectionAction string

const (
	CollectionImport        CollectionAction = "import"
	CollectionMissingRemote CollectionAction = "missing_remote"
	CollectionRemoteChange  CollectionAction = "remote_membership"
	CollectionBlocked       CollectionAction = "blocked"
)

type CollectionChange struct {
	ID              string           `json:"id"`
	Action          CollectionAction `json:"action"`
	CollectionKind  CollectionKind   `json:"collectionKind"`
	CollectionID    string           `json:"collectionId"`
	CollectionTitle string           `json:"collectionTitle"`
	Member          CollectionMember `json:"member"`
	Reason          string           `json:"reason,omitempty"`
	BlockedHint     string           `json:"blockedHint,omitempty"`
}

type CollectionPlan struct {
	Changes []CollectionChange
	Current map[string]CollectionSnapshot
	Removed []string
}

func CollectionKey(kind CollectionKind, localID string) string {
	return string(kind) + ":" + strings.TrimSpace(localID)
}

func CollectionMemberKey(member CollectionMember) string {
	// REST issue IDs and GraphQL WorkItem IDs are different GitLab identifiers.
	// projectPath + IID is the stable bridge used by the existing issue importer
	// and works for both APIs.
	if strings.TrimSpace(member.ProjectPath) != "" && strings.TrimSpace(member.IID) != "" {
		return strings.ToLower(strings.Trim(strings.TrimSpace(member.ProjectPath), "/")) + "#" + strings.TrimSpace(member.IID)
	}
	if strings.TrimSpace(member.RemoteID) != "" {
		return "id:" + strings.TrimSpace(member.RemoteID)
	}
	return strings.TrimSpace(member.IID)
}

func (s *Store) RecordCollectionBaseline(remoteName string, collection CollectionSnapshot) error {
	if s == nil {
		return nil
	}
	remoteName = strings.TrimSpace(remoteName)
	if remoteName == "" {
		return fmt.Errorf("sync baseline remote name is required")
	}
	if strings.TrimSpace(collection.Key) == "" {
		collection.Key = CollectionKey(collection.Kind, collection.LocalID)
	}
	if collection.Kind != CollectionProject && collection.Kind != CollectionMilestone && collection.Kind != CollectionEpic {
		return fmt.Errorf("unsupported collection kind %q", collection.Kind)
	}
	if strings.TrimSpace(collection.LocalID) == "" {
		return fmt.Errorf("collection local id is required")
	}

	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	if snapshot.Collections == nil {
		snapshot.Collections = map[string]CollectionSnapshot{}
	}
	collection.RefreshedAt = time.Now().UTC()
	collection.Members = sortedCollectionMembers(collection.Members)
	snapshot.Remote = remoteName
	snapshot.RefreshedAt = collection.RefreshedAt
	snapshot.Collections[collection.Key] = collection
	return s.Save(snapshot)
}

func (s *Store) RecordCollectionBaselines(remoteName string, collections map[string]CollectionSnapshot) error {
	return s.RecordCollectionPlan(remoteName, CollectionPlan{Current: collections})
}

// RecordCollectionPlan advances collection baselines after a successful sync.
// Removed contains collections whose local owner no longer exists, for example
// after accepting the deletion of a milestone on GitLab.
func (s *Store) RecordCollectionPlan(remoteName string, plan CollectionPlan) error {
	if s == nil || (len(plan.Current) == 0 && len(plan.Removed) == 0) {
		return nil
	}
	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	if snapshot.Collections == nil {
		snapshot.Collections = map[string]CollectionSnapshot{}
	}
	now := time.Now().UTC()
	for key, collection := range plan.Current {
		if strings.TrimSpace(collection.Key) == "" {
			collection.Key = key
		}
		collection.RefreshedAt = now
		collection.Members = sortedCollectionMembers(collection.Members)
		snapshot.Collections[collection.Key] = collection
	}
	for _, key := range plan.Removed {
		delete(snapshot.Collections, strings.TrimSpace(key))
	}
	snapshot.Remote = remoteName
	snapshot.RefreshedAt = now
	return s.Save(snapshot)
}

func sortedCollectionMembers(in []CollectionMember) []CollectionMember {
	out := append([]CollectionMember(nil), in...)
	sort.Slice(out, func(i, j int) bool {
		ki, kj := CollectionMemberKey(out[i]), CollectionMemberKey(out[j])
		if ki == kj {
			return out[i].Title < out[j].Title
		}
		return ki < kj
	})
	return out
}

func MembersFromIssueSummaries(summaries []gitlabremote.RecentIssueSummary) []CollectionMember {
	members := make([]CollectionMember, 0, len(summaries))
	for _, issue := range summaries {
		members = append(members, CollectionMember{
			Kind:        domain.KindIssue,
			RemoteID:    strings.TrimSpace(issue.ID),
			IID:         strings.TrimSpace(issue.IID),
			ProjectPath: strings.TrimSpace(issue.ProjectPath),
			Title:       issue.Title,
			State:       strings.ToLower(strings.TrimSpace(issue.State)),
		})
	}
	return sortedCollectionMembers(members)
}

// LocalCollectionSnapshot builds an initial tracked collection baseline from
// the issues that are already linked locally. It deliberately does not contact
// GitLab, which lets a targeted refresh discover remote-only members without
// mutating the sync store first.
func LocalCollectionSnapshot(
	remoteName string,
	kind CollectionKind,
	localID string,
	items []*domain.WorkItem,
	projects []*domain.Project,
	milestones []*domain.Milestone,
	includeClosed bool,
) (CollectionSnapshot, error) {
	projectByID := make(map[string]*domain.Project, len(projects))
	for _, project := range projects {
		if project != nil {
			projectByID[project.ID] = project
		}
	}
	milestoneByID := make(map[string]*domain.Milestone, len(milestones))
	for _, milestone := range milestones {
		if milestone != nil {
			milestoneByID[milestone.ID] = milestone
		}
	}
	itemByID := make(map[string]*domain.WorkItem, len(items))
	for _, item := range items {
		if item != nil {
			itemByID[item.ID] = item
		}
	}

	tracked := CollectionSnapshot{Key: CollectionKey(kind, localID), Kind: kind, LocalID: strings.TrimSpace(localID), IncludeClosed: includeClosed}
	switch kind {
	case CollectionProject:
		project := projectByID[localID]
		if project == nil {
			return CollectionSnapshot{}, fmt.Errorf("project %q not found", localID)
		}
		if strings.TrimSpace(project.GitLab.Path) == "" {
			return CollectionSnapshot{}, fmt.Errorf("project %q has no GitLab path", localID)
		}
		if project.GitLab.Remote != "" && project.GitLab.Remote != remoteName {
			return CollectionSnapshot{}, fmt.Errorf("project %q uses remote %q, not %q", localID, project.GitLab.Remote, remoteName)
		}
		tracked.Title = project.Name
		tracked.RemotePath = project.GitLab.Path
	case CollectionMilestone:
		milestone := milestoneByID[localID]
		if milestone == nil {
			return CollectionSnapshot{}, fmt.Errorf("milestone %q not found", localID)
		}
		ref, linked := milestone.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			return CollectionSnapshot{}, fmt.Errorf("milestone %q is not linked to remote %q", localID, remoteName)
		}
		tracked.Title = milestone.Title
		tracked.RemoteID = ref.ID
	case CollectionEpic:
		epic := itemByID[localID]
		if epic == nil || epic.Kind != domain.KindEpic {
			return CollectionSnapshot{}, fmt.Errorf("epic %q not found", localID)
		}
		ref, linked := epic.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.ID) == "" {
			return CollectionSnapshot{}, fmt.Errorf("epic %q is not linked to remote %q", localID, remoteName)
		}
		tracked.Title = epic.Title
		tracked.RemoteID = ref.ID
		tracked.IncludeClosed = true
	default:
		return CollectionSnapshot{}, fmt.Errorf("unsupported collection kind %q", kind)
	}

	for _, item := range items {
		if item == nil || (item.Kind != domain.KindIssue && item.Kind != domain.KindEpic) {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || (item.Kind == domain.KindEpic && strings.TrimSpace(ref.ID) == "") {
			continue
		}
		var projectPath string
		if item.Kind == domain.KindIssue {
			project := projectByID[item.Project]
			if project == nil || strings.TrimSpace(project.GitLab.Path) == "" || strings.TrimSpace(ref.IID) == "" {
				continue
			}
			projectPath = project.GitLab.Path
		}
		belongs := false
		switch kind {
		case CollectionProject:
			belongs = item.Project == localID
		case CollectionMilestone:
			belongs = item.Kind == domain.KindIssue && localReferencesMilestone(item, milestoneByID[localID])
		case CollectionEpic:
			belongs = localDescendsFrom(item, localID, itemByID)
		}
		if !belongs {
			continue
		}
		parentRemoteID := ""
		if parent := itemByID[item.Parent]; parent != nil {
			parentRemoteID = strings.TrimSpace(parent.Remotes[remoteName].ID)
		}
		tracked.Members = append(tracked.Members, CollectionMember{Kind: item.Kind, RemoteID: strings.TrimSpace(ref.ID), IID: strings.TrimSpace(ref.IID), ProjectPath: strings.TrimSpace(projectPath), ParentID: parentRemoteID, LocalID: item.ID, Title: item.Title, State: strings.ToLower(strings.TrimSpace(item.State))})
	}
	tracked.Members = sortedCollectionMembers(tracked.Members)
	return tracked, nil
}

func localDescendsFrom(item *domain.WorkItem, rootID string, items map[string]*domain.WorkItem) bool {
	seen := map[string]bool{}
	parentID := strings.TrimSpace(item.Parent)
	for parentID != "" && !seen[parentID] {
		if parentID == rootID {
			return true
		}
		seen[parentID] = true
		parent := items[parentID]
		if parent == nil || parent.Kind != domain.KindEpic {
			return false
		}
		parentID = strings.TrimSpace(parent.Parent)
	}
	return false
}

func RemoteCollectionPlan(
	ctx context.Context,
	cfg config.Config,
	remoteName string,
	items []*domain.WorkItem,
	projects []*domain.Project,
	milestones []*domain.Milestone,
	store *Store,
) (CollectionPlan, error) {
	snapshot, err := store.Load(remoteName)
	if err != nil {
		return CollectionPlan{}, err
	}
	dormancy, err := NewDormancy(cfg, time.Now().UTC())
	if err != nil {
		return CollectionPlan{}, fmt.Errorf("sync.dormant_after: %w", err)
	}
	return RemoteCollectionPlanWithCollections(ctx, cfg, remoteName, items, projects, milestones, activeCollections(dormancy, remoteName, snapshot, items, milestones))
}

// activeCollections leaves out the tracked collections of dormant milestones
// and epics: nobody adds work to them any more, so their members are not
// listed again. Their baselines are kept as they are.
func activeCollections(dormancy Dormancy, remoteName string, snapshot Snapshot, items []*domain.WorkItem, milestones []*domain.Milestone) map[string]CollectionSnapshot {
	if !dormancy.Enabled() {
		return snapshot.Collections
	}
	dormantItems := dormancy.WorkItems(items, remoteName, snapshot)
	milestonesByID := map[string]*domain.Milestone{}
	for _, milestone := range milestones {
		if milestone != nil {
			milestonesByID[milestone.ID] = milestone
		}
	}
	active := make(map[string]CollectionSnapshot, len(snapshot.Collections))
	for key, collection := range snapshot.Collections {
		switch collection.Kind {
		case CollectionMilestone:
			if dormancy.Milestone(milestonesByID[collection.LocalID], items, dormantItems) {
				continue
			}
		case CollectionEpic:
			if dormantItems[collection.LocalID] {
				continue
			}
		}
		active[key] = collection
	}
	return active
}

// RemoteCollectionPlanWithCollections builds the remote collection plan from
// an explicit set of tracked collection snapshots. It is used by targeted
// refresh operations so a project or milestone can be previewed/refreshed even
// before it has been persisted as a tracked collection baseline.
func RemoteCollectionPlanWithCollections(
	ctx context.Context,
	cfg config.Config,
	remoteName string,
	items []*domain.WorkItem,
	projects []*domain.Project,
	milestones []*domain.Milestone,
	collections map[string]CollectionSnapshot,
) (CollectionPlan, error) {
	if len(collections) == 0 {
		return CollectionPlan{Current: map[string]CollectionSnapshot{}}, nil
	}

	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return CollectionPlan{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	if strings.TrimSpace(remoteCfg.GroupPath) == "" {
		return CollectionPlan{}, fmt.Errorf("remote %q requires group_path for tracked collections", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return CollectionPlan{}, err
	}

	projectsByID := map[string]*domain.Project{}
	for _, project := range projects {
		if project != nil {
			projectsByID[project.ID] = project
		}
	}
	milestonesByID := map[string]*domain.Milestone{}
	for _, milestone := range milestones {
		if milestone != nil {
			milestonesByID[milestone.ID] = milestone
		}
	}
	localByMemberKey := map[string]*domain.WorkItem{}
	for _, item := range items {
		if item == nil {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || (item.Kind == domain.KindEpic && strings.TrimSpace(ref.ID) == "") {
			continue
		}
		member := CollectionMember{Kind: item.Kind, RemoteID: ref.ID, IID: ref.IID}
		if item.Kind == domain.KindIssue {
			project := projectsByID[item.Project]
			if project == nil || strings.TrimSpace(project.GitLab.Path) == "" || strings.TrimSpace(ref.IID) == "" {
				continue
			}
			member.ProjectPath = project.GitLab.Path
		}
		localByMemberKey[CollectionMemberKey(member)] = item
	}
	keys := make([]string, 0, len(collections))
	for key := range collections {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	plan := CollectionPlan{Current: map[string]CollectionSnapshot{}}
	var groupMilestonesByID map[string]gitlabremote.Milestone
	var groupMilestonesErr error
	loadGroupMilestones := func() error {
		if groupMilestonesByID != nil || groupMilestonesErr != nil {
			return groupMilestonesErr
		}
		remoteMilestones, listErr := client.ListGroupMilestones(ctx, remoteCfg.GroupPath)
		if listErr != nil {
			groupMilestonesErr = listErr
			return listErr
		}
		groupMilestonesByID = make(map[string]gitlabremote.Milestone, len(remoteMilestones))
		for _, milestone := range remoteMilestones {
			groupMilestonesByID[strconv.Itoa(milestone.ID)] = milestone
		}
		return nil
	}

	// Each collection's members are one independent GitLab read. Start them
	// all now, a few at a time, and let the loop below consume the results in
	// key order, so errors and the plan are the same as with sequential reads.
	fetchCtx, stopFetches := context.WithCancel(ctx)
	fetches := newCollectionFetcher(fetchCtx)
	defer func() {
		stopFetches()
		fetches.wait()
	}()
	listProjectIssues := func(path string) func() (any, error) {
		return func() (any, error) { return client.ListProjectIssues(fetchCtx, path, true) }
	}
	listMilestoneIssues := func(title string) func() (any, error) {
		return func() (any, error) {
			return client.ListGroupMilestoneIssues(fetchCtx, remoteCfg.GroupPath, title, true)
		}
	}
	discoverEpic := func(remoteID string) func() (any, error) {
		return func() (any, error) { return discoverEpicMembers(fetchCtx, client, remoteID) }
	}
	for _, key := range keys {
		tracked := collections[key]
		switch tracked.Kind {
		case CollectionProject:
			path := strings.TrimSpace(tracked.RemotePath)
			if project := projectsByID[tracked.LocalID]; project != nil && strings.TrimSpace(project.GitLab.Path) != "" {
				path = project.GitLab.Path
			}
			if path != "" {
				fetches.start("project\x00"+path, listProjectIssues(path))
			}
		case CollectionMilestone:
			milestone := milestonesByID[tracked.LocalID]
			if milestone == nil {
				continue
			}
			remoteID := strings.TrimSpace(tracked.RemoteID)
			if ref, linked := milestone.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
				remoteID = ref.ID
			}
			if remoteID == "" || loadGroupMilestones() != nil {
				continue
			}
			if remoteMilestone, exists := groupMilestonesByID[remoteID]; exists {
				fetches.start("milestone\x00"+remoteMilestone.Title, listMilestoneIssues(remoteMilestone.Title))
			}
		case CollectionEpic:
			epic := findCollectionEpic(items, tracked.LocalID)
			if epic == nil {
				continue
			}
			remoteID := tracked.RemoteID
			if ref, linked := epic.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
				remoteID = ref.ID
			}
			if strings.TrimSpace(remoteID) != "" {
				fetches.start("epic\x00"+remoteID, discoverEpic(remoteID))
			}
		}
	}
	for _, key := range keys {
		tracked := collections[key]
		baseline := map[string]CollectionMember{}
		for _, member := range tracked.Members {
			baseline[CollectionMemberKey(member)] = member
		}
		var summaries []gitlabremote.RecentIssueSummary

		switch tracked.Kind {
		case CollectionProject:
			path := strings.TrimSpace(tracked.RemotePath)
			if project := projectsByID[tracked.LocalID]; project != nil && strings.TrimSpace(project.GitLab.Path) != "" {
				path = project.GitLab.Path
			}
			if path == "" {
				return CollectionPlan{}, fmt.Errorf("tracked project collection %s has no remote path", key)
			}
			summaries, err = fetchAs[[]gitlabremote.RecentIssueSummary](fetches, "project\x00"+path, listProjectIssues(path))
			if err != nil {
				return CollectionPlan{}, fmt.Errorf("list members of project %s: %w", path, err)
			}
			tracked.RemotePath = path
			if project := projectsByID[tracked.LocalID]; project != nil {
				tracked.Title = project.Name
			}

		case CollectionMilestone:
			remoteID := strings.TrimSpace(tracked.RemoteID)
			milestone := milestonesByID[tracked.LocalID]
			if milestone == nil {
				plan.Removed = append(plan.Removed, key)
				continue
			}
			if ref, linked := milestone.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
				remoteID = ref.ID
			}
			tracked.Title = milestone.Title
			if remoteID == "" {
				return CollectionPlan{}, fmt.Errorf("tracked milestone collection %s has no remote id", key)
			}
			if listErr := loadGroupMilestones(); listErr != nil {
				return CollectionPlan{}, fmt.Errorf("list group milestones: %w", listErr)
			}
			remoteMilestone, exists := groupMilestonesByID[remoteID]
			if !exists {
				// The milestone reconciliation phase decides whether the deletion
				// can be accepted or requires conflict resolution. Keep the last
				// collection baseline until that decision has been applied.
				tracked.RemoteID = remoteID
				tracked.Key = key
				plan.Current[key] = tracked
				continue
			}
			summaries, err = fetchAs[[]gitlabremote.RecentIssueSummary](fetches, "milestone\x00"+remoteMilestone.Title, listMilestoneIssues(remoteMilestone.Title))
			if err != nil {
				return CollectionPlan{}, fmt.Errorf("list members of milestone %s: %w", remoteMilestone.Title, err)
			}
			tracked.RemoteID = strconv.Itoa(remoteMilestone.ID)
			tracked.Title = remoteMilestone.Title

		case CollectionEpic:
			epic := findCollectionEpic(items, tracked.LocalID)
			if epic == nil {
				// A deleted local epic may leave a stale tracked collection in the
				// synchronization snapshot. Prune the orphan without preventing
				// unrelated collections and work items from synchronizing.
				plan.Removed = append(plan.Removed, key)
				continue
			}
			if ref, linked := epic.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
				tracked.RemoteID = ref.ID
			}
			if strings.TrimSpace(tracked.RemoteID) == "" {
				return CollectionPlan{}, fmt.Errorf("tracked epic collection %s has no remote id", key)
			}
			tracked.Title = epic.Title
			currentMembers, discoverErr := fetchAs[[]CollectionMember](fetches, "epic\x00"+tracked.RemoteID, discoverEpic(tracked.RemoteID))
			if discoverErr != nil {
				if gitlabremote.IsMissingWorkItemError(discoverErr) {
					// GitLab can report a deleted or inaccessible root/descendant
					// as a GraphQL error. Preserve the previous collection baseline
					// rather than aborting sync or treating its members as removed.
					// Work-item reconciliation independently reports the missing root.
					plan.Current[key] = tracked
					continue
				}
				return CollectionPlan{}, fmt.Errorf("list descendants of epic %s: %w", tracked.Title, discoverErr)
			}
			summaries = nil
			tracked.IncludeClosed = true
			tracked.Members = currentMembers

		default:
			continue
		}

		var currentMembers []CollectionMember
		if tracked.Kind == CollectionEpic {
			currentMembers = tracked.Members
		} else {
			rawRemoteMembers := MembersFromIssueSummaries(summaries)
			currentMembers = trackedCurrentMembers(rawRemoteMembers, baseline, tracked.IncludeClosed)
		}
		for idx := range currentMembers {
			if local := localByMemberKey[CollectionMemberKey(currentMembers[idx])]; local != nil {
				currentMembers[idx].LocalID = local.ID
			}
		}
		current := tracked
		current.Key = key
		current.Members = sortedCollectionMembers(currentMembers)
		current.RefreshedAt = time.Now().UTC()
		plan.Current[key] = current

		remoteMembers := map[string]CollectionMember{}
		for _, member := range current.Members {
			remoteMembers[CollectionMemberKey(member)] = member
		}

		blockedMemberKeys := map[string]bool{}
		for memberKey, member := range remoteMembers {
			if previous, known := baseline[memberKey]; known {
				if tracked.Kind == CollectionEpic && strings.TrimSpace(previous.ParentID) != strings.TrimSpace(member.ParentID) {
					plan.Changes = append(plan.Changes, CollectionChange{
						ID: key + "::" + memberKey, Action: CollectionRemoteChange,
						CollectionKind: tracked.Kind, CollectionID: tracked.LocalID, CollectionTitle: tracked.Title,
						Member: member, Reason: "remote parent changed inside the tracked epic tree; work-item sync will reconcile the parent",
					})
				}
				continue
			}
			local := localByMemberKey[memberKey]
			if local == nil {
				// Collection imports create a missing local project before importing
				// its issue. Only projects outside the configured group are unsafe.
				if tracked.Kind == CollectionEpic && member.Kind == domain.KindIssue && !projectPathWithinGroup(member.ProjectPath, remoteCfg.GroupPath) {
					blockedMemberKeys[memberKey] = true
					plan.Changes = append(plan.Changes, CollectionChange{
						ID: key + "::" + memberKey, Action: CollectionBlocked,
						CollectionKind: tracked.Kind, CollectionID: tracked.LocalID, CollectionTitle: tracked.Title,
						Member: member, Reason: fmt.Sprintf("GitLab project %q is outside configured group %q", member.ProjectPath, remoteCfg.GroupPath),
						BlockedHint: fmt.Sprintf("Configure a remote whose group_path contains %q, or import and synchronize this issue separately.", member.ProjectPath),
					})
					continue
				}
				plan.Changes = append(plan.Changes, CollectionChange{
					ID:              key + "::" + memberKey,
					Action:          CollectionImport,
					CollectionKind:  tracked.Kind,
					CollectionID:    tracked.LocalID,
					CollectionTitle: tracked.Title,
					Member:          member,
					Reason:          "new remote member is not imported locally",
				})
				continue
			}
			if tracked.Kind == CollectionEpic {
				member.LocalID = local.ID
				plan.Changes = append(plan.Changes, CollectionChange{
					ID: key + "::" + memberKey, Action: CollectionRemoteChange,
					CollectionKind: tracked.Kind, CollectionID: tracked.LocalID, CollectionTitle: tracked.Title,
					Member: member, Reason: "existing local work item moved into the tracked epic tree",
				})
				continue
			}
			if tracked.Kind == CollectionMilestone && !localReferencesMilestone(local, milestonesByID[tracked.LocalID]) {
				member.LocalID = local.ID
				plan.Changes = append(plan.Changes, CollectionChange{
					ID:              key + "::" + memberKey,
					Action:          CollectionRemoteChange,
					CollectionKind:  tracked.Kind,
					CollectionID:    tracked.LocalID,
					CollectionTitle: tracked.Title,
					Member:          member,
					Reason:          "existing local issue changed milestone remotely; work-item sync will reconcile the field",
				})
			}
		}

		for memberKey, member := range baseline {
			if _, stillRemote := remoteMembers[memberKey]; stillRemote {
				continue
			}
			if local := localByMemberKey[memberKey]; local != nil {
				member.LocalID = local.ID
				plan.Changes = append(plan.Changes, CollectionChange{
					ID:              key + "::" + memberKey,
					Action:          CollectionMissingRemote,
					CollectionKind:  tracked.Kind,
					CollectionID:    tracked.LocalID,
					CollectionTitle: tracked.Title,
					Member:          member,
					Reason:          collectionMissingReason(tracked.Kind),
				})
			}
		}
		if len(blockedMemberKeys) > 0 {
			accepted := current.Members[:0]
			for _, member := range current.Members {
				if !blockedMemberKeys[CollectionMemberKey(member)] {
					accepted = append(accepted, member)
				}
			}
			current.Members = accepted
			plan.Current[key] = current
		}
	}

	sort.Slice(plan.Changes, func(i, j int) bool {
		a, b := plan.Changes[i], plan.Changes[j]
		if a.CollectionTitle == b.CollectionTitle {
			if a.Action == b.Action {
				return a.Member.Title < b.Member.Title
			}
			return a.Action < b.Action
		}
		return a.CollectionTitle < b.CollectionTitle
	})
	return plan, nil
}

func projectPathWithinGroup(projectPath, groupPath string) bool {
	projectPath = strings.ToLower(strings.Trim(strings.TrimSpace(projectPath), "/"))
	groupPath = strings.ToLower(strings.Trim(strings.TrimSpace(groupPath), "/"))
	return projectPath != "" && groupPath != "" && strings.HasPrefix(projectPath, groupPath+"/")
}

func findCollectionEpic(items []*domain.WorkItem, id string) *domain.WorkItem {
	for _, item := range items {
		if item != nil && item.Kind == domain.KindEpic && item.ID == id {
			return item
		}
	}
	return nil
}

// collectionReader is the part of the GitLab client used by collection
// discovery.
type collectionReader interface {
	Children(ctx context.Context, id string) ([]string, error)
	GetManyMembers(ctx context.Context, ids []string) (map[string]gitlabremote.WorkItem, error)
}

// discoverEpicMembers walks the work item tree below an epic one level at a
// time: each level is read with batched member queries, which also return
// the next level's children, so the walk costs a few requests per level
// instead of one request per work item. Children is called only for the root
// and for the rare work item with more than one page of children.
func discoverEpicMembers(ctx context.Context, client collectionReader, rootRemoteID string) ([]CollectionMember, error) {
	root := strings.TrimSpace(rootRemoteID)
	members := []CollectionMember{}
	if root == "" {
		return members, nil
	}
	rootChildren, err := client.Children(ctx, root)
	if err != nil {
		return nil, err
	}
	visited := map[string]bool{root: true}
	parentOf := map[string]string{}
	var level []string
	enqueue := func(parentID string, childIDs []string) {
		for _, id := range childIDs {
			if id == "" || visited[id] {
				continue
			}
			visited[id] = true
			parentOf[id] = parentID
			level = append(level, id)
		}
	}
	enqueue(root, rootChildren)

	for len(level) > 0 {
		current := level
		level = nil
		details, err := client.GetManyMembers(ctx, current)
		if err != nil {
			return nil, err
		}
		for _, childID := range current {
			child, ok := details[childID]
			if !ok {
				return nil, fmt.Errorf("GitLab child work item %s was not returned", childID)
			}
			member := CollectionMember{
				Kind: child.Kind, RemoteID: child.ID, IID: child.IID,
				ProjectPath: child.NamespacePath, ParentID: parentOf[childID],
				Title: child.Title, State: strings.ToLower(strings.TrimSpace(child.State)),
			}
			if child.Kind == domain.KindEpic {
				member.ProjectPath = ""
			}
			members = append(members, member)

			// GitLab work-item hierarchy can contain issue -> issue relations.
			// Traverse every supported child kind so descendants below an issue
			// remain part of a tracked epic collection.
			grandChildren := child.ChildrenIDs
			if child.ChildrenHasMore {
				if grandChildren, err = client.Children(ctx, child.ID); err != nil {
					return nil, err
				}
			}
			enqueue(child.ID, grandChildren)
		}
	}
	return sortedCollectionMembers(members), nil
}

func trackedCurrentMembers(
	remote []CollectionMember,
	baseline map[string]CollectionMember,
	includeClosed bool,
) []CollectionMember {
	current := make([]CollectionMember, 0, len(remote))
	for _, member := range remote {
		memberKey := CollectionMemberKey(member)
		_, wasTracked := baseline[memberKey]
		isClosed := strings.EqualFold(strings.TrimSpace(member.State), "closed")
		// Existing tracked members remain in the collection even after they
		// close. New closed members are ignored unless explicitly requested.
		if includeClosed || !isClosed || wasTracked {
			current = append(current, member)
		}
	}
	return sortedCollectionMembers(current)
}

func localReferencesMilestone(item *domain.WorkItem, milestone *domain.Milestone) bool {
	if item == nil || milestone == nil {
		return false
	}
	ref := strings.TrimSpace(item.Milestone)
	return ref == milestone.ID || ref == milestone.Slug || strings.EqualFold(ref, milestone.Title)
}

func collectionMissingReason(kind CollectionKind) string {
	if kind == CollectionProject {
		return "issue was present in the project baseline but is no longer returned by GitLab; it may have been moved, deleted, or become inaccessible"
	}
	if kind == CollectionEpic {
		return "work item was present in the epic tree baseline but is no longer a descendant on GitLab; the local item is kept"
	}
	return "issue is no longer a member of this GitLab milestone; work-item sync will reconcile the milestone field when the issue still exists"
}

// RemoteCollectionPlanFor builds a plan for one project or milestone. If the
// collection has not been tracked before, the initial baseline is derived from
// the issues already linked locally so remote-only members are still detected.
func RemoteCollectionPlanFor(
	ctx context.Context,
	cfg config.Config,
	remoteName string,
	kind CollectionKind,
	localID string,
	items []*domain.WorkItem,
	projects []*domain.Project,
	milestones []*domain.Milestone,
	store *Store,
	includeClosed *bool,
) (CollectionPlan, error) {
	key := CollectionKey(kind, localID)
	snapshot, err := store.Load(remoteName)
	if err != nil {
		return CollectionPlan{}, err
	}
	tracked, ok := snapshot.Collections[key]
	if !ok {
		value := kind == CollectionMilestone
		if includeClosed != nil {
			value = *includeClosed
		}
		tracked, err = LocalCollectionSnapshot(remoteName, kind, localID, items, projects, milestones, value)
		if err != nil {
			return CollectionPlan{}, err
		}
	} else if includeClosed != nil {
		tracked.IncludeClosed = *includeClosed
	} else if kind == CollectionMilestone {
		// Upgrade older tracked milestones whose default excluded closed items.
		tracked.IncludeClosed = true
	}
	return RemoteCollectionPlanWithCollections(ctx, cfg, remoteName, items, projects, milestones, map[string]CollectionSnapshot{key: tracked})
}
