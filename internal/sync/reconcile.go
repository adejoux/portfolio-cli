package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func RemoteWorkItemChecksum(item gitlabremote.WorkItem) string {
	labels := append([]string(nil), item.Labels...)
	assignees := append([]string(nil), item.Assignees...)
	sort.Strings(labels)
	sort.Strings(assignees)
	managed := struct {
		Title       string
		Description string
		State       string
		ParentID    string
		MilestoneID string
		Labels      []string
		Assignees   []string
	}{
		Title:       item.Title,
		Description: item.Description,
		State:       strings.ToLower(item.State),
		ParentID:    item.ParentID,
		MilestoneID: item.MilestoneID,
		Labels:      labels,
		Assignees:   assignees,
	}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func RemoteMilestoneChecksum(item gitlabremote.Milestone) string {
	managed := struct {
		Title, Description, State, StartDate, DueDate string
	}{item.Title, item.Description, strings.ToLower(item.State), item.StartDate, item.DueDate}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func remoteChanged(prev SnapshotItem, currentChecksum string, currentUpdatedAt time.Time) bool {
	if prev.RemoteChecksum != "" {
		return prev.RemoteChecksum != currentChecksum
	}
	if !prev.RemoteUpdatedAt.IsZero() && !currentUpdatedAt.IsZero() {
		return currentUpdatedAt.After(prev.RemoteUpdatedAt.Add(time.Second))
	}
	return false
}

func reconcileAction(item *domain.WorkItem, prev SnapshotItem, known bool, remote gitlabremote.WorkItem) Action {
	if !known {
		return ActionConflict
	}
	localChanged := prev.Checksum != Checksum(item)
	remoteHasChanged := remoteChanged(prev, RemoteWorkItemChecksum(remote), remote.UpdatedAt)
	switch {
	case localChanged && remoteHasChanged:
		return ActionConflict
	case remoteHasChanged:
		return ActionPull
	case localChanged:
		if item.State == "closed" && prev.State != "closed" {
			return ActionClose
		}
		return ActionUpdate
	default:
		return ActionNoop
	}
}

// RemotePlan compares the last synchronization baseline with both the local
// Markdown state and the current GitLab state.
func RemotePlan(ctx context.Context, cfg config.Config, remoteName string, items []*domain.WorkItem, store *Store, debug bool, debugOut io.Writer) (Plan, error) {
	localPlan, err := NewPlanner(store).Plan(remoteName, items)
	if err != nil {
		return Plan{}, err
	}
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return Plan{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return Plan{}, err
	}
	client.SetGraphQLDebug(debug, debugOut)
	snapshot, err := store.Load(remoteName)
	if err != nil {
		return Plan{}, err
	}
	for i := range localPlan.Changes {
		c := &localPlan.Changes[i]
		var item *domain.WorkItem
		for _, candidate := range items {
			if candidate.ID == c.ID {
				item = candidate
				break
			}
		}
		if item == nil {
			continue
		}
		ref, linked := item.Remotes[remoteName]
		if !linked || ref.ID == "" {
			continue
		}
		remoteItem, err := client.Get(ctx, ref.ID)
		if err != nil {
			return Plan{}, fmt.Errorf("plan remote %s %s: %w", item.Kind, item.ID, err)
		}
		prev, known := snapshot.Items[item.ID]
		c.Action = reconcileAction(item, prev, known, remoteItem)
		switch c.Action {
		case ActionPull:
			c.Fields = []string{"GitLab -> local"}
		case ActionConflict:
			c.Fields = []string{"local and GitLab changed"}
		case ActionUpdate, ActionClose:
			c.Fields = changedFields(prev, item)
		case ActionNoop:
			c.Fields = nil
		}
	}
	localPlan.Offline = false
	return localPlan, nil
}

func RemoteMilestonePlan(ctx context.Context, cfg config.Config, remoteName string, milestones []*domain.Milestone, store *Store, debug bool, debugOut io.Writer) ([]Change, error) {
	snapshot, err := store.Load(remoteName)
	if err != nil {
		return nil, err
	}
	changes := PlanMilestones(remoteName, milestones, snapshot)
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return nil, fmt.Errorf("remote %q is not configured", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return nil, err
	}
	client.SetGraphQLDebug(debug, debugOut)
	for i := range changes {
		c := &changes[i]
		var m *domain.Milestone
		for _, candidate := range milestones {
			if candidate.ID == c.ID {
				m = candidate
				break
			}
		}
		if m == nil {
			continue
		}
		ref, linked := m.Remotes[remoteName]
		if !linked || ref.ID == "" {
			continue
		}
		rm, err := client.GetGroupMilestone(ctx, remoteCfg.GroupPath, ref.ID)
		if err != nil {
			return nil, fmt.Errorf("plan remote milestone %s: %w", m.ID, err)
		}
		prev, known := snapshot.Items[m.ID]
		if !known {
			c.Action = ActionConflict
			c.Fields = []string{"GitLab link exists but no sync baseline"}
			continue
		}
		localChanged := prev.Checksum != ChecksumMilestone(m)
		updatedAt, _ := time.Parse(time.RFC3339, rm.UpdatedAt)
		remoteHasChanged := remoteChanged(prev, RemoteMilestoneChecksum(rm), updatedAt)
		switch {
		case localChanged && remoteHasChanged:
			c.Action = ActionConflict
			c.Fields = []string{"local and GitLab changed"}
		case remoteHasChanged:
			c.Action = ActionPull
			c.Fields = []string{"GitLab -> local"}
		case localChanged:
			if m.State == "closed" && prev.State != "closed" {
				c.Action = ActionClose
			} else {
				c.Action = ActionUpdate
			}
		default:
			c.Action = ActionNoop
			c.Fields = nil
		}
	}
	return changes, nil
}
