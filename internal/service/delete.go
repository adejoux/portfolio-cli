package service

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

// TrashDir holds deleted work item and milestone files, one folder per deletion, below
// the storage root. Restoring an item means moving its file back.
const TrashDir = ".portfolio/trash"

// DeletionImpact is what deleting a work item changes in other items.
type DeletionImpact struct {
	Item *domain.WorkItem
	// Children lose their parent: GitLab drops the link on the next sync
	// for children that are linked.
	Children []*domain.WorkItem
	// Dependents lose the deleted item from depends_on.
	Dependents []*domain.WorkItem
}

// DeleteResult describes a completed deletion.
type DeleteResult struct {
	DeletionImpact
	TrashPath string
}

// WorkItemDeletionImpact previews DeleteWorkItem without changing anything.
func (s *Service) WorkItemDeletionImpact(kind domain.Kind, ref string) (DeletionImpact, error) {
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return DeletionImpact{}, err
	}
	impact := DeletionImpact{Item: item}
	for _, k := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		items, err := s.repo.List(k)
		if err != nil {
			return DeletionImpact{}, err
		}
		for _, candidate := range items {
			if candidate.ID == item.ID {
				continue
			}
			if refersTo(candidate.Parent, item) {
				impact.Children = append(impact.Children, candidate)
			}
			if slices.ContainsFunc(candidate.DependsOn, func(dep string) bool { return refersTo(dep, item) }) {
				impact.Dependents = append(impact.Dependents, candidate)
			}
		}
	}
	return impact, nil
}

// DeleteWorkItem moves a work item's file to the trash, detaches its
// children, removes it from other items' dependencies and forgets its
// synchronization state. Nothing is deleted in GitLab.
func (s *Service) DeleteWorkItem(kind domain.Kind, ref string) (DeleteResult, error) {
	impact, err := s.WorkItemDeletionImpact(kind, ref)
	if err != nil {
		return DeleteResult{}, err
	}
	item := impact.Item
	now := time.Now().UTC()

	// Update the other items first: if one fails, the item still exists and
	// the deletion can be retried.
	touched := map[string]*domain.WorkItem{}
	for _, child := range impact.Children {
		child.Parent = ""
		touched[child.ID] = child
	}
	for _, dependent := range impact.Dependents {
		if previous, ok := touched[dependent.ID]; ok {
			dependent = previous
		}
		dependent.DependsOn = slices.DeleteFunc(dependent.DependsOn, func(dep string) bool { return refersTo(dep, item) })
		touched[dependent.ID] = dependent
	}
	for _, candidate := range touched {
		candidate.UpdatedAt = now
		if err := s.repo.Save(candidate); err != nil {
			return DeleteResult{}, fmt.Errorf("update %s %s: %w", candidate.Kind, candidate.ID, err)
		}
	}

	trashPath, err := s.moveToTrash(item.Path, now)
	if err != nil {
		return DeleteResult{}, err
	}
	store := portfoliosync.NewStore(s.repo.Root())
	for remoteName, remoteRef := range item.Remotes {
		if err := store.ForgetWorkItem(remoteName, item.ID, remoteRef.ID); err != nil {
			return DeleteResult{}, fmt.Errorf("forget sync state of %s: %w", item.ID, err)
		}
	}
	return DeleteResult{DeletionImpact: impact, TrashPath: trashPath}, nil
}

// UnlinkWorkItem removes the mapping of a work item to remoteName and its
// synchronization state. The next sync plan proposes to create it again.
func (s *Service) UnlinkWorkItem(kind domain.Kind, ref, remoteName string) (*domain.WorkItem, error) {
	item, err := s.repo.Find(kind, ref)
	if err != nil {
		return nil, err
	}
	remoteRef, ok := item.Remotes[remoteName]
	if !ok {
		return nil, fmt.Errorf("%s %s is not linked to %s", item.Kind, item.ID, remoteName)
	}
	delete(item.Remotes, remoteName)
	item.UpdatedAt = time.Now().UTC()
	if err := s.repo.Save(item); err != nil {
		return nil, err
	}
	if err := portfoliosync.NewStore(s.repo.Root()).ForgetWorkItem(remoteName, item.ID, remoteRef.ID); err != nil {
		return nil, fmt.Errorf("forget sync state of %s: %w", item.ID, err)
	}
	return item, nil
}

func (s *Service) moveToTrash(path string, now time.Time) (string, error) {
	if path == "" {
		return "", errors.New("no file to delete")
	}
	root := s.repo.Root()
	relative, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(relative, "..") {
		relative = filepath.Base(path)
	}
	target := filepath.Join(root, filepath.FromSlash(TrashDir), now.Format("20060102T150405.000000000Z"), relative)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(path, target); err != nil {
		return "", fmt.Errorf("move to trash: %w", err)
	}
	return target, nil
}

func refersTo(value string, item *domain.WorkItem) bool {
	value = strings.TrimSpace(value)
	return value != "" && (value == item.ID || value == item.Slug)
}

// MilestoneDeletionImpact is what deleting a milestone changes in work items.
type MilestoneDeletionImpact struct {
	Milestone *domain.Milestone
	// Items lose their milestone: GitLab drops it on the next sync for the
	// items that are linked.
	Items []*domain.WorkItem
}

// MilestoneDeleteResult describes a completed milestone deletion.
type MilestoneDeleteResult struct {
	MilestoneDeletionImpact
	TrashPath string
}

// MilestoneDeletionImpact previews DeleteMilestoneAndDetach without changing
// anything.
func (s *Service) MilestoneDeletionImpact(ref string) (MilestoneDeletionImpact, error) {
	repo, err := s.milestoneRepository()
	if err != nil {
		return MilestoneDeletionImpact{}, err
	}
	milestone, err := repo.Find(ref)
	if err != nil {
		return MilestoneDeletionImpact{}, err
	}
	impact := MilestoneDeletionImpact{Milestone: milestone}
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		items, err := s.repo.List(kind)
		if err != nil {
			return MilestoneDeletionImpact{}, err
		}
		for _, item := range items {
			if referencesMilestone(item.Milestone, milestone) {
				impact.Items = append(impact.Items, item)
			}
		}
	}
	return impact, nil
}

// DeleteMilestoneAndDetach removes a milestone from the work items that use
// it, moves its file to the trash and forgets its synchronization state.
// Nothing is deleted in GitLab. It is the way to settle a milestone deleted
// in GitLab without recreating it.
func (s *Service) DeleteMilestoneAndDetach(ref string) (MilestoneDeleteResult, error) {
	impact, err := s.MilestoneDeletionImpact(ref)
	if err != nil {
		return MilestoneDeleteResult{}, err
	}
	// Update the work items first: if one fails, the milestone still exists
	// and the deletion can be retried.
	now := time.Now().UTC()
	for _, item := range impact.Items {
		item.Milestone = ""
		item.UpdatedAt = now
		if err := s.repo.Save(item); err != nil {
			return MilestoneDeleteResult{}, fmt.Errorf("update %s %s: %w", item.Kind, item.ID, err)
		}
	}
	return s.deleteMilestone(impact)
}

func (s *Service) deleteMilestone(impact MilestoneDeletionImpact) (MilestoneDeleteResult, error) {
	milestone := impact.Milestone
	trashPath, err := s.moveToTrash(milestone.Path, time.Now().UTC())
	if err != nil {
		return MilestoneDeleteResult{}, err
	}
	store := portfoliosync.NewStore(s.repo.Root())
	for remoteName := range milestone.Remotes {
		if err := store.ForgetMilestone(remoteName, milestone.ID); err != nil {
			return MilestoneDeleteResult{}, fmt.Errorf("forget sync state of %s: %w", milestone.ID, err)
		}
	}
	return MilestoneDeleteResult{MilestoneDeletionImpact: impact, TrashPath: trashPath}, nil
}

// referencesMilestone matches a work item's milestone field the way sync
// resolves it: by ID, slug or title.
func referencesMilestone(value string, milestone *domain.Milestone) bool {
	value = strings.TrimSpace(value)
	return value != "" && (value == milestone.ID || value == milestone.Slug || strings.EqualFold(value, milestone.Title))
}
