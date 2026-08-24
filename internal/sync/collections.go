package sync

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

type CollectionKind string

const (
	CollectionProject   CollectionKind = "project"
	CollectionMilestone CollectionKind = "milestone"
)

type CollectionMember struct {
	Kind        domain.Kind `json:"kind"`
	RemoteID    string      `json:"remoteId"`
	IID         string      `json:"iid,omitempty"`
	ProjectPath string      `json:"projectPath,omitempty"`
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
)

type CollectionChange struct {
	ID              string           `json:"id"`
	Action          CollectionAction `json:"action"`
	CollectionKind  CollectionKind   `json:"collectionKind"`
	CollectionID    string           `json:"collectionId"`
	CollectionTitle string           `json:"collectionTitle"`
	Member          CollectionMember `json:"member"`
	Reason          string           `json:"reason,omitempty"`
}

type CollectionPlan struct {
	Changes []CollectionChange
	Current map[string]CollectionSnapshot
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
	if collection.Kind != CollectionProject && collection.Kind != CollectionMilestone {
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
	if s == nil || len(collections) == 0 {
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
	for key, collection := range collections {
		if strings.TrimSpace(collection.Key) == "" {
			collection.Key = key
		}
		collection.RefreshedAt = now
		collection.Members = sortedCollectionMembers(collection.Members)
		snapshot.Collections[collection.Key] = collection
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
	if len(snapshot.Collections) == 0 {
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
		if item == nil || item.Kind != domain.KindIssue {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.IID) == "" {
			continue
		}
		project := projectsByID[item.Project]
		if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
			continue
		}
		key := CollectionMemberKey(CollectionMember{
			Kind: domain.KindIssue, IID: ref.IID, ProjectPath: project.GitLab.Path,
		})
		localByMemberKey[key] = item
	}

	keys := make([]string, 0, len(snapshot.Collections))
	for key := range snapshot.Collections {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	plan := CollectionPlan{Current: map[string]CollectionSnapshot{}}
	for _, key := range keys {
		tracked := snapshot.Collections[key]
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
			summaries, err = client.ListProjectIssues(ctx, path, true)
			if err != nil {
				return CollectionPlan{}, fmt.Errorf("list members of project %s: %w", path, err)
			}
			tracked.RemotePath = path
			if project := projectsByID[tracked.LocalID]; project != nil {
				tracked.Title = project.Name
			}

		case CollectionMilestone:
			remoteID := strings.TrimSpace(tracked.RemoteID)
			if milestone := milestonesByID[tracked.LocalID]; milestone != nil {
				if ref, linked := milestone.Remotes[remoteName]; linked && strings.TrimSpace(ref.ID) != "" {
					remoteID = ref.ID
				}
				tracked.Title = milestone.Title
			}
			if remoteID == "" {
				return CollectionPlan{}, fmt.Errorf("tracked milestone collection %s has no remote id", key)
			}
			remoteMilestone, getErr := client.GetGroupMilestone(ctx, remoteCfg.GroupPath, remoteID)
			if getErr != nil {
				return CollectionPlan{}, fmt.Errorf("read tracked milestone %s: %w", remoteID, getErr)
			}
			summaries, err = client.ListGroupMilestoneIssues(ctx, remoteCfg.GroupPath, remoteMilestone.Title, true)
			if err != nil {
				return CollectionPlan{}, fmt.Errorf("list members of milestone %s: %w", remoteMilestone.Title, err)
			}
			tracked.RemoteID = strconv.Itoa(remoteMilestone.ID)
			tracked.Title = remoteMilestone.Title

		default:
			continue
		}

		baseline := map[string]CollectionMember{}
		for _, member := range tracked.Members {
			baseline[CollectionMemberKey(member)] = member
		}

		rawRemoteMembers := MembersFromIssueSummaries(summaries)
		currentMembers := trackedCurrentMembers(rawRemoteMembers, baseline, tracked.IncludeClosed)
		current := tracked
		current.Key = key
		current.Members = sortedCollectionMembers(currentMembers)
		current.RefreshedAt = time.Now().UTC()
		plan.Current[key] = current

		remoteMembers := map[string]CollectionMember{}
		for _, member := range current.Members {
			remoteMembers[CollectionMemberKey(member)] = member
		}

		for memberKey, member := range remoteMembers {
			if _, known := baseline[memberKey]; known {
				continue
			}
			local := localByMemberKey[memberKey]
			if local == nil {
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
	return "issue is no longer a member of this GitLab milestone; work-item sync will reconcile the milestone field when the issue still exists"
}
