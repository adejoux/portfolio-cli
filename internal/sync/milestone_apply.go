package sync

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func applyMilestones(ctx context.Context, client *gitlabremote.Client, itemRepo *markdown.Repository, items []*domain.WorkItem, repo *markdown.MilestoneRepository, store *Store, remoteName, groupPath string, snapshot *Snapshot, opts ApplyOptions) (ApplyResult, map[string]*domain.Milestone, error) {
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
	changes := PlanMilestones(remoteName, milestones, *snapshot)
	needsRemoteList := false
	for _, change := range changes {
		m := byRef[change.ID]
		if !milestoneSelected(opts, m, items) {
			continue
		}
		if ref, linked := m.Remotes[remoteName]; linked && ref.ID != "" {
			needsRemoteList = true
			break
		}
	}
	remoteByID := map[string]gitlabremote.Milestone{}
	if needsRemoteList {
		remoteMilestones, err := client.ListGroupMilestones(ctx, groupPath)
		if err != nil {
			return ApplyResult{}, nil, fmt.Errorf("list group milestones: %w", err)
		}
		for _, milestone := range remoteMilestones {
			remoteByID[strconv.Itoa(milestone.ID)] = milestone
		}
	}
	result := ApplyResult{}
	tracker := &failureTracker{}
	// fail records a GitLab failure on one milestone and carries on; items
	// that reference a milestone left without a GitLab link are then blocked
	// by the work item preflight. It returns a non-nil error only when the
	// whole run must stop.
	fail := func(m *domain.Milestone, action Action, err error) error {
		record, fatal := tracker.classify(ctx, err)
		if record {
			result.addFailure(newFailedItem(m.ID, domain.KindMilestone, m.Title, action, err))
		}
		return fatal
	}
	block := func(m *domain.Milestone, reason, hint string) {
		result.Blocked++
		result.BlockedItems = append(result.BlockedItems, BlockedItem{ID: m.ID, Kind: domain.KindMilestone, Title: m.Title, Reason: reason, Hint: hint})
	}
	conflictHint := "Choose which side wins for this milestone: GitLab (TUI: r, CLI: --conflict=remote) or local (TUI: l, CLI: --conflict=local)."
	for _, change := range changes {
		if !milestoneSelected(opts, byRef[change.ID], items) {
			continue
		}
		m := byRef[change.ID]
		var remoteMilestone gitlabremote.Milestone
		ref, linked := m.Remotes[remoteName]
		if (!linked || ref.ID == "") && opts.sourceFor(m.ID) == SourceGitLab {
			result.Blocked++
			result.BlockedItems = append(result.BlockedItems, BlockedItem{
				ID: m.ID, Kind: domain.KindMilestone, Title: m.Title,
				Reason: "cannot force GitLab as source because this local milestone has no GitLab mapping",
				Hint:   "Import or link the GitLab milestone first, or choose local as the source to create it in GitLab.",
			})
			continue
		}
		if linked && ref.ID != "" {
			prev, known := snapshot.Items[m.ID]
			localChanged := !known || prev.Checksum != ChecksumMilestone(m)
			var exists bool
			remoteMilestone, exists = remoteByID[ref.ID]
			if !exists {
				if opts.sourceFor(m.ID) == SourceGitLab || (known && !localChanged) {
					if err := acceptRemoteMilestoneDeletion(itemRepo, items, repo, store, snapshot, m, byRef); err != nil {
						return result, byRef, err
					}
					result.Pulled++
					continue
				}
				policy := opts.conflictPolicyFor(m.ID)
				if opts.sourceFor(m.ID) == SourceLocal {
					policy = ConflictLocal
				}
				switch policy {
				case ConflictLocal:
					delete(m.Remotes, remoteName)
					delete(snapshot.Items, m.ID)
					change.Action = ActionCreate
				case ConflictRemote:
					if err := acceptRemoteMilestoneDeletion(itemRepo, items, repo, store, snapshot, m, byRef); err != nil {
						return result, byRef, err
					}
					result.Pulled++
					continue
				default:
					removeMilestoneFromIndex(byRef, m)
					block(m, "GitLab milestone was deleted while the local milestone changed",
						"Recreate it in GitLab (CLI: --conflict=local) or accept the deletion (CLI: --conflict=remote).")
					continue
				}
			} else {
				switch opts.sourceFor(m.ID) {
				case SourceGitLab:
					if err := pullMilestone(repo, store, remoteName, snapshot, m, remoteMilestone); err != nil {
						return result, byRef, err
					}
					result.Pulled++
					continue
				case SourceLocal:
					if strings.EqualFold(m.State, "closed") {
						change.Action = ActionClose
					} else {
						change.Action = ActionUpdate
					}
				}
				if opts.sourceFor(m.ID) == SourceLocal {
					// The explicit source choice bypasses timestamp and baseline
					// arbitration; continue to the update below.
				} else if !known {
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
						block(m, "conflict: the milestone is linked to GitLab but has no sync baseline", conflictHint)
						continue
					}
				} else {
					localChanged = prev.Checksum != ChecksumMilestone(m)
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
							block(m, "conflict: local and GitLab both changed since the last sync", conflictHint)
							continue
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
				if fatal := fail(m, ActionCreate, fmt.Errorf("create milestone %s: %w", m.ID, err)); fatal != nil {
					return result, byRef, fatal
				}
				continue
			}
			if m.Remotes == nil {
				m.Remotes = map[string]domain.RemoteRef{}
			}
			m.Remotes[remoteName] = domain.RemoteRef{ID: strconv.Itoa(rm.ID), IID: strconv.Itoa(rm.IID), Reference: "%" + strconv.Itoa(rm.IID), URL: rm.WebURL}
			// Save the link before anything else can fail, otherwise a retry
			// would create the milestone a second time.
			if err := repo.Save(m); err != nil {
				return result, byRef, localWrite(fmt.Errorf("created milestone %s in GitLab as %%%d but could not save the reference locally; link it manually before syncing again: %w", m.ID, rm.IID, err))
			}
			result.Created++
			if m.State == "closed" {
				closed, err := client.UpdateGroupMilestone(ctx, groupPath, strconv.Itoa(rm.ID), gitlabremote.MilestoneInput{Title: m.Title, Description: m.Description, StartDate: m.StartDate, DueDate: m.DueDate, StateEvent: "close"})
				if err != nil {
					// Record GitLab's open state as the baseline so the next run
					// pushes the close as a plain local change.
					asCreated := *m
					asCreated.State = strings.ToLower(rm.State)
					if saveErr := saveMilestoneProgress(store, remoteName, snapshot, &asCreated, rm); saveErr != nil {
						return result, byRef, localWrite(saveErr)
					}
					if fatal := fail(m, ActionCreate, &itemError{
						action:    ActionCreate,
						err:       fmt.Errorf("created milestone %s in GitLab but closing it failed: %w", m.ID, err),
						hint:      "The milestone exists in GitLab; the next sync closes it again.",
						retryable: true,
					}); fatal != nil {
						return result, byRef, fatal
					}
					continue
				}
				rm = closed
			}
			if err := saveMilestoneProgress(store, remoteName, snapshot, m, rm); err != nil {
				return result, byRef, localWrite(err)
			}
			tracker.success()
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
				if fatal := fail(m, change.Action, fmt.Errorf("update milestone %s: %w", m.ID, err)); fatal != nil {
					return result, byRef, fatal
				}
				continue
			}
			tracker.success()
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

func milestoneSelected(opts ApplyOptions, milestone *domain.Milestone, items []*domain.WorkItem) bool {
	if milestone == nil {
		return false
	}
	if opts.selected(milestone.ID) {
		return true
	}
	if len(opts.ItemIDs) == 0 {
		return false
	}
	for _, item := range items {
		if opts.selected(item.ID) && localReferencesMilestone(item, milestone) {
			return true
		}
	}
	return false
}

func removeMilestoneFromIndex(byRef map[string]*domain.Milestone, milestone *domain.Milestone) {
	for ref, candidate := range byRef {
		if candidate == milestone {
			delete(byRef, ref)
		}
	}
}

func acceptRemoteMilestoneDeletion(itemRepo *markdown.Repository, items []*domain.WorkItem, repo *markdown.MilestoneRepository, store *Store, snapshot *Snapshot, milestone *domain.Milestone, byRef map[string]*domain.Milestone) error {
	for _, item := range items {
		if !localReferencesMilestone(item, milestone) {
			continue
		}
		item.Milestone = ""
		item.UpdatedAt = time.Now().UTC()
		if err := itemRepo.Save(item); err != nil {
			return fmt.Errorf("clear deleted milestone from %s %s: %w", item.Kind, item.ID, err)
		}
		if previous, ok := snapshot.Items[item.ID]; ok {
			previous.Checksum = Checksum(item)
			snapshot.Items[item.ID] = previous
		}
	}
	if _, err := repo.Delete(milestone.ID); err != nil {
		return fmt.Errorf("delete local milestone %s: %w", milestone.ID, err)
	}
	delete(snapshot.Items, milestone.ID)
	removeMilestoneFromIndex(byRef, milestone)
	if err := store.Save(*snapshot); err != nil {
		return fmt.Errorf("save accepted milestone deletion %s: %w", milestone.ID, err)
	}
	return nil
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
