package portfolio

import (
	"fmt"
	"sort"
	"strings"

	"github.com/example/portfolio-cli/internal/domain"
)

type Tree struct {
	Roots       []*EpicNode
	TotalEpics  int
	TotalIssues int
}

type EpicNode struct {
	Epic     *domain.WorkItem
	Children []*EpicNode
	Issues   []*domain.WorkItem
}

type BuildOptions struct {
	IncludeClosed bool
}

func Build(epics, issues []*domain.WorkItem, opts BuildOptions) (*Tree, error) {
	nodes := make(map[string]*EpicNode, len(epics))
	aliases := make(map[string][]*EpicNode)

	for _, epic := range epics {
		if !opts.IncludeClosed && !isOpen(epic.State) {
			continue
		}
		node := &EpicNode{Epic: epic}
		nodes[epic.ID] = node
		seenAliases := map[string]struct{}{}
		for _, alias := range []string{epic.ID, epic.Slug, epic.Title} {
			key := normalize(alias)
			if key == "" {
				continue
			}
			if _, exists := seenAliases[key]; exists {
				continue
			}
			seenAliases[key] = struct{}{}
			aliases[key] = append(aliases[key], node)
		}
	}

	roots := make([]*EpicNode, 0, len(nodes))
	for _, node := range nodes {
		parentRef := strings.TrimSpace(node.Epic.Parent)
		if parentRef == "" {
			roots = append(roots, node)
			continue
		}
		parent, err := resolveEpic(aliases, parentRef)
		if err != nil {
			return nil, fmt.Errorf("epic %q: %w", node.Epic.Title, err)
		}
		if parent == nil {
			// The parent can be closed and filtered out. Keep the open child visible as a root.
			roots = append(roots, node)
			continue
		}
		if parent.Epic.ID == node.Epic.ID {
			return nil, fmt.Errorf("epic %q cannot be its own parent", node.Epic.Title)
		}
		parent.Children = append(parent.Children, node)
	}

	issueCount := 0
	for _, issue := range issues {
		if !opts.IncludeClosed && !isOpen(issue.State) {
			continue
		}
		parentRef := strings.TrimSpace(issue.Parent)
		if parentRef == "" {
			continue
		}
		parent, err := resolveEpic(aliases, parentRef)
		if err != nil {
			return nil, fmt.Errorf("issue %q: %w", issue.Title, err)
		}
		if parent == nil {
			continue
		}
		parent.Issues = append(parent.Issues, issue)
		issueCount++
	}

	sortNodes(roots)
	return &Tree{Roots: roots, TotalEpics: len(nodes), TotalIssues: issueCount}, nil
}

func resolveEpic(aliases map[string][]*EpicNode, ref string) (*EpicNode, error) {
	matches := aliases[normalize(ref)]
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("parent reference %q is ambiguous; use the epic ID", ref)
	}
}

func sortNodes(nodes []*EpicNode) {
	sort.Slice(nodes, func(i, j int) bool {
		return workItemBefore(nodes[i].Epic, nodes[j].Epic)
	})
	for _, node := range nodes {
		sort.Slice(node.Issues, func(i, j int) bool {
			return workItemBefore(node.Issues[i], node.Issues[j])
		})
		sortNodes(node.Children)
	}
}

func workItemBefore(a, b *domain.WorkItem) bool {
	if a.UpdatedAt != b.UpdatedAt {
		if a.UpdatedAt.IsZero() {
			return false
		}
		if b.UpdatedAt.IsZero() {
			return true
		}
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	return strings.ToLower(a.Title) < strings.ToLower(b.Title)
}

func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
func isOpen(state string) bool      { return state == "" || strings.EqualFold(state, "open") }
