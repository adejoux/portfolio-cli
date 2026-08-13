package sync

import (
	"strings"

	"github.com/example/portfolio-cli/internal/domain"
)

// PortfolioIndex provides O(1) lookup for the references repeatedly resolved
// during planning and apply. It is immutable after construction and scoped to
// one sync operation.
type PortfolioIndex struct {
	remoteName string

	itemsByID         map[string]*domain.WorkItem
	itemsBySlug       map[string]*domain.WorkItem
	itemsByTitle      map[string]*domain.WorkItem
	itemsByRemoteID   map[string]*domain.WorkItem
	milestonesByID    map[string]*domain.Milestone
	milestonesBySlug  map[string]*domain.Milestone
	milestonesByTitle map[string]*domain.Milestone
	projectsByID      map[string]*domain.Project
}

func NewPortfolioIndex(
	items []*domain.WorkItem,
	milestones []*domain.Milestone,
	projects []*domain.Project,
	remoteName string,
) *PortfolioIndex {
	idx := &PortfolioIndex{
		remoteName:        remoteName,
		itemsByID:         make(map[string]*domain.WorkItem, len(items)),
		itemsBySlug:       make(map[string]*domain.WorkItem, len(items)),
		itemsByTitle:      make(map[string]*domain.WorkItem, len(items)),
		itemsByRemoteID:   make(map[string]*domain.WorkItem, len(items)),
		milestonesByID:    make(map[string]*domain.Milestone, len(milestones)),
		milestonesBySlug:  make(map[string]*domain.Milestone, len(milestones)),
		milestonesByTitle: make(map[string]*domain.Milestone, len(milestones)),
		projectsByID:      make(map[string]*domain.Project, len(projects)),
	}

	for _, item := range items {
		if item == nil {
			continue
		}
		idx.itemsByID[item.ID] = item
		putFirst(idx.itemsBySlug, item.Slug, item)
		putFirst(idx.itemsByTitle, normalizeIndexKey(item.Title), item)
		if ref, ok := item.Remotes[remoteName]; ok && strings.TrimSpace(ref.ID) != "" {
			idx.itemsByRemoteID[ref.ID] = item
		}
	}

	for _, milestone := range milestones {
		if milestone == nil {
			continue
		}
		idx.milestonesByID[milestone.ID] = milestone
		putFirst(idx.milestonesBySlug, milestone.Slug, milestone)
		putFirst(idx.milestonesByTitle, normalizeIndexKey(milestone.Title), milestone)
	}

	for _, project := range projects {
		if project == nil {
			continue
		}
		idx.projectsByID[project.ID] = project
	}

	return idx
}

func normalizeIndexKey(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func putFirst[T any](m map[string]T, key string, value T) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if _, exists := m[key]; !exists {
		m[key] = value
	}
}

func (idx *PortfolioIndex) Item(ref string) *domain.WorkItem {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if item := idx.itemsByID[ref]; item != nil {
		return item
	}
	if item := idx.itemsBySlug[ref]; item != nil {
		return item
	}
	return idx.itemsByTitle[normalizeIndexKey(ref)]
}

func (idx *PortfolioIndex) ItemByRemoteID(remoteID string) *domain.WorkItem {
	return idx.itemsByRemoteID[strings.TrimSpace(remoteID)]
}

func (idx *PortfolioIndex) ItemTitle(ref string) string {
	if strings.TrimSpace(ref) == "" {
		return ""
	}
	if item := idx.Item(ref); item != nil {
		return item.Title
	}
	return ref
}

func (idx *PortfolioIndex) RemoteItemTitle(remoteID string) string {
	if strings.TrimSpace(remoteID) == "" {
		return ""
	}
	if item := idx.ItemByRemoteID(remoteID); item != nil {
		return item.Title
	}
	return remoteID
}

func (idx *PortfolioIndex) Milestone(ref string) *domain.Milestone {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if milestone := idx.milestonesByID[ref]; milestone != nil {
		return milestone
	}
	if milestone := idx.milestonesBySlug[ref]; milestone != nil {
		return milestone
	}
	return idx.milestonesByTitle[normalizeIndexKey(ref)]
}

func (idx *PortfolioIndex) MilestoneTitle(ref string) string {
	if strings.TrimSpace(ref) == "" {
		return ""
	}
	if milestone := idx.Milestone(ref); milestone != nil {
		return milestone.Title
	}
	return ref
}

func (idx *PortfolioIndex) Project(id string) *domain.Project {
	return idx.projectsByID[strings.TrimSpace(id)]
}
