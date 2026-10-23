package tui

import (
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

// epicEvidence is a bounded, local-only snapshot. The caller never writes it to disk.
func (m Model) epicEvidence(id string) (string, int, int) {
	var epic *domain.WorkItem
	for _, e := range m.epics {
		if e.ID == id {
			epic = e
			break
		}
	}
	if epic == nil {
		return "", 0, 0
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Epic: %s (ID: %s)\n", epic.Title, epic.ID)
	fmt.Fprintf(&b, "Status: %s; Labels: %s\n", epic.State, strings.Join(epic.Labels, ", "))
	if epic.Description != "" {
		fmt.Fprintf(&b, "Existing description: %s\n", limitEvidence(epic.Description, 1800))
	}
	// Resolve descendants by local IDs and avoid cycles.
	descendants := map[string]bool{id: true}
	for depth := 0; depth < 2; depth++ {
		for _, e := range m.epics {
			if descendants[e.Parent] {
				descendants[e.ID] = true
			}
		}
	}
	count := 0
	projectIDs := map[string]bool{}
	for _, issue := range m.issues {
		if !descendants[issue.Parent] {
			continue
		}
		if count >= 60 {
			break
		}
		count++
		projectIDs[issue.Project] = true
		fmt.Fprintf(&b, "\nIssue %d: %s [ID %s; project %s; state %s; status %s]\n%s\n", count, issue.Title, issue.ID, issue.Project, issue.State, issue.Status, limitEvidence(issue.Description, 1200))
	}
	projects := 0
	for _, p := range m.projects {
		if !projectIDs[p.ID] {
			continue
		}
		projects++
		fmt.Fprintf(&b, "\nProject %s: %s\n%s\n", p.ID, p.Name, limitEvidence(p.Description, 1600))
	}
	if count == 60 {
		b.WriteString("\nWarning: issue selection truncated to 60 items.\n")
	}
	return b.String(), count, projects
}

func limitEvidence(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	// Avoid splitting UTF-8 when limiting text.
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + " [truncated]"
}
