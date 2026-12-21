package service

import (
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// ResolveParent returns the stable ID of the epic designated by ref, which
// may be an ID, a slug or an exact title. An empty ref means no parent.
// itemID is the item receiving the parent; when that item is an epic, a parent
// found below it is refused because it would create a cycle.
func (s *Service) ResolveParent(itemID, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil
	}
	parent, err := s.repo.Find(domain.KindEpic, ref)
	if err != nil {
		return "", fmt.Errorf("parent: %w", err)
	}
	if itemID == "" {
		return parent.ID, nil
	}
	epics, err := s.repo.List(domain.KindEpic)
	if err != nil {
		return "", err
	}
	index := indexEpics(epics)
	seen := map[string]bool{}
	for current := parent; current != nil && !seen[current.ID]; current = index.find(current.Parent) {
		if current.ID == itemID {
			return "", fmt.Errorf("epic %q cannot be the parent: it would create a cycle", parent.Title)
		}
		seen[current.ID] = true
	}
	return parent.ID, nil
}

// CheckParents reports the first epic or issue whose parent does not exist,
// or the first epic that is its own ancestor.
func CheckParents(epics, issues []*domain.WorkItem) error {
	index := indexEpics(epics)
	for _, items := range [][]*domain.WorkItem{epics, issues} {
		for _, item := range items {
			if strings.TrimSpace(item.Parent) != "" && index.find(item.Parent) == nil {
				return fmt.Errorf("%s references unknown parent %q", item.Path, item.Parent)
			}
		}
	}
	for _, epic := range epics {
		seen := map[string]bool{epic.ID: true}
		for current := index.find(epic.Parent); current != nil; current = index.find(current.Parent) {
			if current.ID == epic.ID {
				return fmt.Errorf("%s: the parents of epic %q form a cycle", epic.Path, epic.Title)
			}
			if seen[current.ID] {
				break // a cycle further up, reported for the epics in it
			}
			seen[current.ID] = true
		}
	}
	return nil
}

// epicIndex finds epics by ID, slug or case-insensitive title, in that order.
type epicIndex struct {
	byRef   map[string]*domain.WorkItem
	byTitle map[string]*domain.WorkItem
}

func indexEpics(epics []*domain.WorkItem) epicIndex {
	index := epicIndex{byRef: map[string]*domain.WorkItem{}, byTitle: map[string]*domain.WorkItem{}}
	for _, epic := range epics {
		if _, taken := index.byRef[epic.Slug]; !taken {
			index.byRef[epic.Slug] = epic
		}
		if title := strings.ToLower(epic.Title); index.byTitle[title] == nil {
			index.byTitle[title] = epic
		}
	}
	for _, epic := range epics {
		index.byRef[epic.ID] = epic
	}
	return index
}

func (i epicIndex) find(ref string) *domain.WorkItem {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if epic := i.byRef[ref]; epic != nil {
		return epic
	}
	return i.byTitle[strings.ToLower(ref)]
}

// freeSlug returns the slug of title, completed with the start of the item ID
// when another item of the same kind already uses it.
func (s *Service) freeSlug(kind domain.Kind, title, id string) (string, error) {
	slug := Slug(title)
	items, err := s.repo.List(kind)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.Slug == slug {
			_, suffix, _ := strings.Cut(id, "_")
			return slug + "-" + suffix[:min(8, len(suffix))], nil
		}
	}
	return slug, nil
}
