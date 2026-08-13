package sync

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func applyMilestones(ctx context.Context, client *gitlabremote.Client, repo *markdown.MilestoneRepository, store *Store, remoteName, groupPath string, snapshot *Snapshot, opts ApplyOptions) (ApplyResult, map[string]*domain.Milestone, error) {
	milestones, err := repo.List()
	if err != nil {
		return ApplyResult{}, nil, err
	}
	byRef := map[string]*domain.Milestone{}
	for _, m := range milestones {
		byRef[m.ID] = m
		byRef[m.Slug] = m
		byRef[strings.ToLower(m.Title)] = m
	}
	result := ApplyResult{}
	for _, change := range PlanMilestones(remoteName, milestones, *snapshot) {
		if !opts.selected(change.ID) {
			continue
		}
		m := byRef[change.ID]
		var remoteMilestone gitlabremote.Milestone
		if ref, linked := m.Remotes[remoteName]; linked && ref.ID != "" {
			remoteMilestone, err = client.GetGroupMilestone(ctx, groupPath, ref.ID)
			if err != nil {
				if isGitLabNotFound(err) {
					// The local milestone still exists but its GitLab counterpart was
					// deleted. Recreate it during a normal/global apply instead of
					// failing every dependent work item.
					delete(m.Remotes, remoteName)
					delete(snapshot.Items, m.ID)
					change.Action = ActionCreate
				} else {
					return result, byRef, fmt.Errorf("read milestone %s from GitLab: %w", m.ID, err)
				}
			} else {
				prev, known := snapshot.Items[m.ID]
				if !known {
					switch opts.conflictPolicyFor(m.ID) {
					case ConflictRemote:
						if err := pullMilestone(repo, store, remoteName, snapshot, m, remoteMilestone); err != nil {
							return result, byRef, err
						}
						result.Pulled++
						continue
					case ConflictLocal:
						// Continue below and overwrite GitLab from the local milestone.
					default:
						return result, byRef, fmt.Errorf("conflict on milestone %s: GitLab link exists but no sync baseline (use --conflict=remote to pull GitLab or --conflict=local to overwrite GitLab)", m.ID)
					}
				} else {
					localChanged := prev.Checksum != ChecksumMilestone(m)
					updatedAt, _ := time.Parse(time.RFC3339, remoteMilestone.UpdatedAt)
					remoteHasChanged := remoteChanged(prev, RemoteMilestoneChecksum(remoteMilestone), updatedAt)
					switch {
					case localChanged && remoteHasChanged:
						switch opts.conflictPolicyFor(m.ID) {
						case ConflictRemote:
							if err := pullMilestone(repo, store, remoteName, snapshot, m, remoteMilestone); err != nil {
								return result, byRef, err
							}
							result.Pulled++
							continue
						case ConflictLocal:
							// Continue below and overwrite GitLab from the local milestone.
						default:
							return result, byRef, fmt.Errorf("conflict on milestone %s: local and GitLab changed since the last sync baseline (use --conflict=remote to pull GitLab or --conflict=local to overwrite GitLab)", m.ID)
						}
					case remoteHasChanged && !localChanged:
						if err := pullMilestone(repo, store, remoteName, snapshot, m, remoteMilestone); err != nil {
							return result, byRef, err
						}
						result.Pulled++
						continue
					case !remoteHasChanged && !localChanged:
						result.Skipped++
						continue
					}
				}
			}
		}

		switch change.Action {
		case ActionNoop:
			result.Skipped++
			continue
		case ActionCreate:
			rm, err := client.CreateGroupMilestone(ctx, groupPath, gitlabremote.MilestoneInput{Title: m.Title, Description: m.Description, StartDate: m.StartDate, DueDate: m.DueDate})
			if err != nil {
				return result, byRef, fmt.Errorf("create milestone %s: %w", m.ID, err)
			}
			if m.Remotes == nil {
				m.Remotes = map[string]domain.RemoteRef{}
			}
			m.Remotes[remoteName] = domain.RemoteRef{ID: strconv.Itoa(rm.ID), IID: strconv.Itoa(rm.IID), Reference: "%" + strconv.Itoa(rm.IID), URL: rm.WebURL}
			if m.State == "closed" {
				rm, err = client.UpdateGroupMilestone(ctx, groupPath, strconv.Itoa(rm.ID), gitlabremote.MilestoneInput{Title: m.Title, Description: m.Description, StartDate: m.StartDate, DueDate: m.DueDate, StateEvent: "close"})
				if err != nil {
					return result, byRef, err
				}
			}
			if err := repo.Save(m); err != nil {
				return result, byRef, err
			}
			if err := saveMilestoneProgress(store, remoteName, snapshot, m, rm); err != nil {
				return result, byRef, err
			}
			result.Created++
		case ActionUpdate, ActionClose:
			ref := m.Remotes[remoteName]
			stateEvent := ""
			if m.State == "closed" {
				stateEvent = "close"
			} else {
				stateEvent = "activate"
			}
			rm, err := client.UpdateGroupMilestone(ctx, groupPath, ref.ID, gitlabremote.MilestoneInput{Title: m.Title, Description: m.Description, StartDate: m.StartDate, DueDate: m.DueDate, StateEvent: stateEvent})
			if err != nil {
				return result, byRef, fmt.Errorf("update milestone %s: %w", m.ID, err)
			}
			ref.IID = strconv.Itoa(rm.IID)
			ref.Reference = "%" + ref.IID
			if rm.WebURL != "" {
				ref.URL = rm.WebURL
			}
			m.Remotes[remoteName] = ref
			if err := repo.Save(m); err != nil {
				return result, byRef, err
			}
			if err := saveMilestoneProgress(store, remoteName, snapshot, m, rm); err != nil {
				return result, byRef, err
			}
			if change.Action == ActionClose {
				result.Closed++
			} else {
				result.Updated++
			}
		}
	}
	return result, byRef, nil
}

func pullMilestone(repo *markdown.MilestoneRepository, store *Store, remoteName string, snapshot *Snapshot, m *domain.Milestone, remoteMilestone gitlabremote.Milestone) error {
	m.Title = remoteMilestone.Title
	m.Description = remoteMilestone.Description
	m.State = strings.ToLower(remoteMilestone.State)
	m.StartDate = remoteMilestone.StartDate
	m.DueDate = remoteMilestone.DueDate
	m.UpdatedAt = time.Now().UTC()
	ref := m.Remotes[remoteName]
	ref.IID = strconv.Itoa(remoteMilestone.IID)
	ref.Reference = "%" + ref.IID
	if remoteMilestone.WebURL != "" {
		ref.URL = remoteMilestone.WebURL
	}
	m.Remotes[remoteName] = ref
	if err := repo.Save(m); err != nil {
		return err
	}
	return saveMilestoneProgress(store, remoteName, snapshot, m, remoteMilestone)
}

func saveMilestoneProgress(store *Store, remote string, snapshot *Snapshot, m *domain.Milestone, remoteMilestone gitlabremote.Milestone) error {
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	var t time.Time
	if remoteMilestone.UpdatedAt != "" {
		t, _ = time.Parse(time.RFC3339, remoteMilestone.UpdatedAt)
	}
	ref := m.Remotes[remote]
	snapshot.Remote = remote
	snapshot.RefreshedAt = time.Now().UTC()
	snapshot.Items[m.ID] = SnapshotItem{ID: m.ID, Kind: domain.KindMilestone, Title: m.Title, State: m.State, Checksum: ChecksumMilestone(m), RemoteID: ref.ID, Reference: ref.Reference, RemoteUpdatedAt: t, RemoteChecksum: RemoteMilestoneChecksum(remoteMilestone)}
	return store.Save(*snapshot)
}

func isGitLabNotFound(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "http 404") || strings.Contains(msg, "404 not found")
}

func resolveMilestoneRef(byRef map[string]*domain.Milestone, ref string) *domain.Milestone {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if milestone, ok := byRef[ref]; ok {
		return milestone
	}
	for _, milestone := range byRef {
		if milestone == nil {
			continue
		}
		if milestone.ID == ref || milestone.Slug == ref || strings.EqualFold(milestone.Title, ref) {
			return milestone
		}
	}
	return nil
}

func resolveMilestone(byRef map[string]*domain.Milestone, ref, remote string) (string, error) {
	if strings.TrimSpace(ref) == "" {
		return "", nil
	}
	m := byRef[ref]
	if m == nil {
		m = byRef[strings.ToLower(ref)]
	}
	if m == nil {
		return "", fmt.Errorf("unknown milestone %q", ref)
	}
	r, ok := m.Remotes[remote]
	if !ok || r.ID == "" {
		return "", fmt.Errorf("milestone %s has not been synchronized to %s", m.ID, remote)
	}
	return "gid://gitlab/Milestone/" + r.ID, nil
}
