package sync

import (
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// PortfolioIndex provides immutable O(1) lookup indexes over a loaded
// portfolio. It is shared by sync, TUI and server code.
type PortfolioIndex struct {
	remoteName string

	itemsByID            map[string]*domain.WorkItem
	itemsBySlug          map[string]*domain.WorkItem
	itemsByTitle         map[string]*domain.WorkItem
	itemsByRemoteID      map[string]*domain.WorkItem
	milestonesByID       map[string]*domain.Milestone
	milestonesBySlug     map[string]*domain.Milestone
	milestonesByTitle    map[string]*domain.Milestone
	projectsByID         map[string]*domain.Project
	projectsByGitLabPath map[string]*domain.Project

	itemsByProject   map[string][]*domain.WorkItem
	itemsByMilestone map[string][]*domain.WorkItem
	itemsByLabel     map[string][]*domain.WorkItem
	itemsByAssignee  map[string][]*domain.WorkItem
	itemsByRemoteIID map[string]*domain.WorkItem

	// Lookups by label or assignee ignore case; these keep the spelling of
	// the first occurrence, which is what GitLab and the files use.
	labelNames    map[string]string
	assigneeNames map[string]string
}

func NewPortfolioIndex(
	items []*domain.WorkItem,
	milestones []*domain.Milestone,
	projects []*domain.Project,
	remoteName string,
) *PortfolioIndex {
	idx := &PortfolioIndex{
		remoteName:           remoteName,
		itemsByID:            make(map[string]*domain.WorkItem, len(items)),
		itemsBySlug:          make(map[string]*domain.WorkItem, len(items)),
		itemsByTitle:         make(map[string]*domain.WorkItem, len(items)),
		itemsByRemoteID:      make(map[string]*domain.WorkItem, len(items)),
		milestonesByID:       make(map[string]*domain.Milestone, len(milestones)),
		milestonesBySlug:     make(map[string]*domain.Milestone, len(milestones)),
		milestonesByTitle:    make(map[string]*domain.Milestone, len(milestones)),
		projectsByID:         make(map[string]*domain.Project, len(projects)),
		projectsByGitLabPath: make(map[string]*domain.Project, len(projects)),
		itemsByProject:       make(map[string][]*domain.WorkItem),
		itemsByMilestone:     make(map[string][]*domain.WorkItem),
		itemsByLabel:         make(map[string][]*domain.WorkItem),
		itemsByAssignee:      make(map[string][]*domain.WorkItem),
		labelNames:           make(map[string]string),
		assigneeNames:        make(map[string]string),
		itemsByRemoteIID:     make(map[string]*domain.WorkItem),
	}

	for _, item := range items {
		if item == nil {
			continue
		}
		idx.itemsByID[item.ID] = item
		putFirst(idx.itemsBySlug, item.Slug, item)
		putFirst(idx.itemsByTitle, normalizeIndexKey(item.Title), item)
		if ref, ok := item.Remotes[remoteName]; ok {
			if strings.TrimSpace(ref.ID) != "" {
				idx.itemsByRemoteID[ref.ID] = item
			}
			if strings.TrimSpace(ref.IID) != "" {
				key := strings.TrimSpace(ref.IID)
				if item.Kind == domain.KindIssue {
					key = strings.TrimSpace(item.Project) + ":" + key
				}
				idx.itemsByRemoteIID[key] = item
			}
		}
		if project := strings.TrimSpace(item.Project); project != "" {
			idx.itemsByProject[project] = append(idx.itemsByProject[project], item)
		}
		if milestone := normalizeIndexKey(item.Milestone); milestone != "" {
			idx.itemsByMilestone[milestone] = append(idx.itemsByMilestone[milestone], item)
		}
		for _, label := range item.Labels {
			key := normalizeIndexKey(label)
			if key != "" {
				if _, known := idx.labelNames[key]; !known {
					idx.labelNames[key] = strings.TrimSpace(label)
				}
				idx.itemsByLabel[key] = append(idx.itemsByLabel[key], item)
			}
		}
		for _, assignee := range item.Assignees {
			key := normalizeIndexKey(strings.TrimPrefix(assignee, "@"))
			if key != "" {
				if _, known := idx.assigneeNames[key]; !known {
					idx.assigneeNames[key] = strings.TrimSpace(strings.TrimPrefix(assignee, "@"))
				}
				idx.itemsByAssignee[key] = append(idx.itemsByAssignee[key], item)
			}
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
		if path := strings.TrimSpace(project.GitLab.Path); path != "" {
			putFirst(idx.projectsByGitLabPath, path, project)
		}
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

func (idx *PortfolioIndex) ProjectByGitLabPath(path string) *domain.Project {
	return idx.projectsByGitLabPath[strings.TrimSpace(path)]
}

func (idx *PortfolioIndex) ItemByRemoteIID(projectID, iid string, kind domain.Kind) *domain.WorkItem {
	iid = strings.TrimSpace(iid)
	if iid == "" {
		return nil
	}
	key := iid
	if kind == domain.KindIssue {
		key = strings.TrimSpace(projectID) + ":" + iid
	}
	return idx.itemsByRemoteIID[key]
}

func (idx *PortfolioIndex) ItemsByProject(projectID string) []*domain.WorkItem {
	return append([]*domain.WorkItem(nil), idx.itemsByProject[strings.TrimSpace(projectID)]...)
}

func (idx *PortfolioIndex) ItemsByMilestone(ref string) []*domain.WorkItem {
	return append([]*domain.WorkItem(nil), idx.itemsByMilestone[normalizeIndexKey(ref)]...)
}

func (idx *PortfolioIndex) ItemsByLabel(label string) []*domain.WorkItem {
	return append([]*domain.WorkItem(nil), idx.itemsByLabel[normalizeIndexKey(label)]...)
}

func (idx *PortfolioIndex) ItemsByAssignee(assignee string) []*domain.WorkItem {
	return append([]*domain.WorkItem(nil), idx.itemsByAssignee[normalizeIndexKey(strings.TrimPrefix(assignee, "@"))]...)
}

// Labels returns each label once, spelled as in the portfolio. Labels that
// differ only by case are returned once, with the first spelling found.
func (idx *PortfolioIndex) Labels() []string {
	return sortedNames(idx.labelNames)
}

// Assignees returns each assignee once, spelled as in the portfolio.
func (idx *PortfolioIndex) Assignees() []string {
	return sortedNames(idx.assigneeNames)
}

func sortedNames(names map[string]string) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i]), strings.ToLower(out[j])
		if a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out
}
