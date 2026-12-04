package tui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/tuikit/textutil"
)

func (m Model) renderDetails(width, height int) string {
	r, ok := m.selected()
	if !ok {
		return m.styles.Muted.Render("Select an item")
	}
	if r.Action == portfoliosync.ActionConflict {
		return m.renderConflictDetails(r, width, height)
	}
	if r.Action == portfoliosync.ActionBlocked {
		return m.renderBlockedDetails(r, width, height)
	}
	var lines []string
	lines = append(lines, m.stateTitleStyle(r.State).Render(textutil.Truncate(r.Title, max(1, width))), strings.Repeat("─", max(4, min(width, 44))))
	meta := []string{}
	if r.Kind != "" {
		meta = append(meta, m.kindLabel(r.Kind))
	}
	if len(meta) > 0 {
		lines = append(lines, strings.Join(meta, "  "))
	}
	if r.ID != "" {
		lines = append(lines, detailFieldLine("ID  ", r.ID, width, m.styles.Muted))
	}

	planning := []string{}
	if r.Kind == domain.KindIssue && r.Status != "" {
		planning = append(planning, detailFieldLine("Status  ", r.Status, width, m.styles.Muted))
	}
	if r.Weight != nil {
		planning = append(planning, detailFieldLine("Weight  ", strconv.Itoa(*r.Weight), width, m.styles.Muted))
	}
	if r.Milestone != "" {
		milestone := r.Milestone
		if item := m.findMilestone(r.Milestone); item != nil {
			milestone = detailReference(item.Title, item.ID)
		}
		planning = append(planning, detailFieldLine("Milestone  ", milestone, width, m.styles.Muted))
	}
	if r.OpenCount+r.ClosedCount > 0 {
		progress := fmt.Sprintf("%d active / %d done", r.OpenCount, r.ClosedCount)
		planning = append(planning, detailFieldLine("Progress  ", progress, width, m.styles.Muted))
	}
	if r.StartDate != "" {
		planning = append(planning, detailFieldLine("Start  ", r.StartDate, width, m.styles.Muted))
	}
	if r.DueDate != "" {
		planning = append(planning, detailFieldLine("Due  ", r.DueDate, width, m.styles.Muted))
	}
	if !r.CreatedAt.IsZero() {
		planning = append(planning, detailFieldLine("Created  ", formatDetailTime(r.CreatedAt), width, m.styles.Muted))
	}
	if !r.UpdatedAt.IsZero() {
		planning = append(planning, detailFieldLine("Updated  ", formatDetailTime(r.UpdatedAt), width, m.styles.Muted))
	}
	if len(planning) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Planning"))
		lines = append(lines, planning...)
	}

	relations := []string{}
	if r.Project != "" {
		project := r.Project
		if item := m.findProject(r.Project); item != nil {
			project = detailReference(item.Name, item.ID)
		}
		relations = append(relations, detailFieldLine("Project  ", project, width, m.styles.Muted))
	}
	if r.Parent != "" {
		parent := r.Parent
		if item := m.findWorkItem(r.Parent); item != nil {
			parent = detailReference(item.Title, item.ID)
		}
		relations = append(relations, detailFieldLine("Epic  ", parent, width, m.styles.Muted))
	}
	if r.Template != "" {
		relations = append(relations, detailFieldLine("Template  ", r.Template, width, m.styles.Muted))
	}
	if len(relations) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Relations"))
		lines = append(lines, relations...)
	}
	if len(r.Owners) > 0 {
		owners := make([]string, 0, len(r.Owners))
		for _, owner := range r.Owners {
			owners = append(owners, m.assigneeDisplayLabel(owner))
		}
		lines = append(lines, "", m.styles.Heading.Render("Owners"))
		lines = append(lines, detailChipLines(owners, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if len(r.Assignees) > 0 {
		assignees := make([]string, 0, len(r.Assignees))
		for _, assignee := range r.Assignees {
			assignees = append(assignees, m.assigneeDisplayLabel(assignee))
		}
		lines = append(lines, "", m.styles.Heading.Render("Assignees"))
		lines = append(lines, detailChipLines(assignees, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if len(r.Labels) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Labels"))
		lines = append(lines, detailChipLines(sortedUniqueLabels(r.Labels), width, func(value string) string {
			return m.renderLabel(value)
		})...)
	}
	if len(r.DependsOn) > 0 {
		dependencies := make([]string, 0, len(r.DependsOn))
		for _, dependencyID := range r.DependsOn {
			dependency := dependencyID
			if item := m.findWorkItem(dependencyID); item != nil {
				dependency = detailReference(item.Title, item.ID)
			}
			dependencies = append(dependencies, dependency)
		}
		lines = append(lines, "", m.styles.Heading.Render("Depends on"))
		lines = append(lines, detailChipLines(dependencies, width, func(value string) string {
			return m.styles.Chip.Render(value)
		})...)
	}
	if r.RemoteURL != "" {
		lines = append(lines, "", m.styles.Heading.Render("GitLab"), m.styles.Pull.Render(r.RemoteURL))
	} else if r.RemoteRef != "" {
		lines = append(lines, "", m.styles.Heading.Render("GitLab"), m.styles.Pull.Render(r.RemoteRef))
	}
	if r.Action != "" {
		lines = append(lines, "", m.styles.Heading.Render("Sync"), syncBadge(m.styles, r.Action))
		if len(r.Fields) > 0 {
			lines = append(lines, m.styles.Muted.Render("Changed: ")+strings.Join(r.Fields, ", "))
		}
	}
	if r.Kind == domain.KindMilestone && !r.Synthetic {
		lines = append(lines, m.releaseNotesDetailLines(r.ID, width)...)
	}
	if r.Path != "" {
		path := r.Path
		if abs, err := filepath.Abs(path); err == nil {
			path = osc8("file://"+abs, path)
		}
		lines = append(lines, "", m.styles.Muted.Render("File  ")+path)
	}
	if r.Description != "" {
		description := m.markdownRenderer.Render(r.ID, r.Description, max(20, width-2), m.theme.Name, m.markdownMode)
		lines = append(lines, "", m.styles.Heading.Render("Description"), description)
	}
	return textutil.CropLines(strings.Join(lines, "\n"), m.detailOffset, height)
}

func detailReference(title, id string) string {
	title = strings.TrimSpace(title)
	id = strings.TrimSpace(id)
	if title == "" || strings.EqualFold(title, id) {
		return id
	}
	if id == "" {
		return title
	}
	return fmt.Sprintf("%s (%s)", title, id)
}

func detailChipLines(values []string, width int, render func(string) string) []string {
	if len(values) == 0 {
		return nil
	}
	width = max(4, width)
	lines := make([]string, 0, len(values))
	current := ""
	for _, value := range values {
		value = textutil.Truncate(value, max(1, width-4))
		chip := render(value)
		if current != "" && lipgloss.Width(current)+1+lipgloss.Width(chip) > width {
			lines = append(lines, current)
			current = chip
			continue
		}
		if current == "" {
			current = chip
		} else {
			current += " " + chip
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

func detailFieldLine(label, value string, width int, style lipgloss.Style) string {
	prefix := style.Render(label)
	available := max(1, width-lipgloss.Width(prefix))
	return prefix + textutil.Truncate(value, available)
}

func formatDetailTime(value time.Time) string {
	return value.Local().Format("2006-01-02 15:04 MST")
}

func (m Model) assigneeDisplayLabel(value string) string {
	username := strings.TrimSpace(strings.TrimPrefix(value, "@"))
	if username == "" {
		return value
	}
	name := strings.TrimSpace(m.assigneeNames[strings.ToLower(username)])
	if name == "" || strings.EqualFold(name, username) {
		return "@" + username
	}
	return name
}

func (m Model) renderBlockedDetails(r row, width, height int) string {
	reason := strings.TrimSpace(r.BlockedReason)
	hint := strings.TrimSpace(r.BlockedHint)
	for _, c := range m.syncChanges {
		if c.ID == r.ID && c.BlockedReason != "" {
			reason = c.BlockedReason
			hint = c.BlockedHint
			break
		}
	}
	if r.CollectionAction == portfoliosync.CollectionBlocked {
		for _, c := range m.collectionChanges {
			if c.ID == r.ID && c.Reason != "" {
				reason = c.Reason
				hint = c.BlockedHint
				break
			}
		}
	}
	if reason == "" {
		reason = "The item cannot be synchronized yet."
	}
	lines := []string{
		m.styles.Conflict.Render("⚠ BLOCKED"),
		m.styles.Title.Render(r.Title),
		strings.Repeat("─", max(4, min(width, 44))),
		"",
		m.styles.Heading.Render("Reason"),
		reason,
	}
	if hint != "" {
		lines = append(lines, "", m.styles.Heading.Render("How to fix"), hint)
	}
	lines = append(lines, "", m.styles.Muted.Render("This item will be skipped; independent sync items can still be applied."))
	if r.CollectionAction == "" && strings.Contains(strings.ToLower(reason), "milestone") {
		lines = append(lines, "", m.hints(width, "m", "choose/remove milestone", "e", "edit fields"))
	}
	if r.CollectionAction == "" && (r.BlockedDependency == "parent" || r.BlockedDependency == "milestone") {
		lines = append(lines, "", m.hints(width, "r", "take GitLab + import dependency", "D", "detach relation"))
	}
	return textutil.CropLines(strings.Join(lines, "\n"), m.detailOffset, height)
}

func (m Model) renderConflictDetails(r row, width, height int) string {
	choice := "unresolved"
	if p := m.resolutions[r.ID]; p != "" {
		choice = string(p)
	}
	lines := []string{m.styles.Conflict.Render("! CONFLICT"), m.styles.Title.Render(r.Title), strings.Repeat("─", max(4, min(width, 44)))}
	if len(r.Diffs) > 0 {
		lines = append(lines, "", m.styles.Heading.Render(fmt.Sprintf("%d field difference(s)", len(r.Diffs))))
		shown := 0
		for _, d := range r.Diffs {
			if d.Field == "description" {
				continue
			}
			lines = append(lines, m.renderFieldDiff(d, width))
			shown++
			if shown >= 3 {
				break
			}
		}
		if containsFieldDiff(r.Diffs, "description") {
			lines = append(lines, m.styles.Muted.Render("Description also differs — press d or Enter for the full diff."))
		}
	} else if len(r.Fields) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Fields changed on both sides"), strings.Join(r.Fields, ", "))
	}
	lines = append(lines, "", "Resolution: "+m.styles.Conflict.Render(choice), m.hints(width, "l", "local wins", "r", "GitLab wins", "a", "apply item", "d", "full diff"))
	return textutil.CropLines(strings.Join(lines, "\n"), m.detailOffset, height)
}

func containsFieldDiff(diffs []portfoliosync.FieldDiff, field string) bool {
	for _, d := range diffs {
		if d.Field == field {
			return true
		}
	}
	return false
}
