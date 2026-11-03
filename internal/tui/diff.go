package tui

import (
	"fmt"
	"strings"

	"github.com/adejoux/tuikit/diff"
	"github.com/adejoux/tuikit/textutil"

	"charm.land/lipgloss/v2"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func (m Model) renderDiffView(r row, width, height int) string {
	choice := ""
	if p := m.resolutions[r.ID]; p != "" {
		choice = string(p)
	}

	header := syncBadge(m.styles, r.Action) + "  " + m.kindLabel(r.Kind) + "  " + m.styles.Title.Render(r.Title)
	lines := []string{header, strings.Repeat("─", max(4, min(width, 72)))}
	if choice != "" {
		lines = append(lines, m.styles.Muted.Render("Resolution: ")+m.styles.Conflict.Render(choice))
	}

	structured := make([]portfoliosync.FieldDiff, 0, len(r.Diffs))
	var description *portfoliosync.FieldDiff
	for i := range r.Diffs {
		d := r.Diffs[i]
		if d.Field == "description" {
			dCopy := d
			description = &dCopy
			continue
		}
		structured = append(structured, d)
	}

	if len(structured) > 0 {
		lines = append(lines, "", m.styles.Heading.Render("Changed fields"))
		for _, d := range structured {
			lines = append(lines, m.renderFieldDiff(d, width))
		}
	}

	if description != nil {
		lines = append(lines, "", m.styles.Heading.Render("Description diff"))
		if rendered := diff.Render(m.styles.Styles, diff.Lines(description.Local, description.Remote, 3), width); rendered != "" {
			lines = append(lines, rendered)
		}
	}

	if len(r.Diffs) == 0 {
		lines = append(lines, "", m.styles.Muted.Render("No current field-level difference is available for this item."))
	}

	if r.Action == portfoliosync.ActionConflict {
		lines = append(lines, "", m.hints(width, "l", "local wins", "r", "GitLab wins", "a", "apply this item"))
	} else {
		lines = append(lines, "", m.hints(width, "a", "apply this item", "esc", "back"))
	}
	return textutil.CropLines(strings.Join(lines, "\n"), m.detailOffset, height)
}

func (m Model) renderFieldDiff(d portfoliosync.FieldDiff, width int) string {
	field := m.styles.Title.Render(d.Field)
	local := d.Local
	remote := d.Remote
	if local == "" {
		local = "∅"
	}
	if remote == "" {
		remote = "∅"
	}
	if width >= 72 {
		colW := max(18, (width-5)/2)
		left := m.styles.DiffBox.Width(colW).Render(m.styles.Muted.Render("LOCAL") + "\n" + textutil.Wrap(local, colW-2))
		right := m.styles.DiffBox.Width(colW).Render(m.styles.Muted.Render("GITLAB") + "\n" + textutil.Wrap(remote, colW-2))
		return field + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}
	return fmt.Sprintf("%s\n%s %s\n%s %s", field, m.styles.DiffRemove.Render("- local:"), textutil.Wrap(local, max(10, width-10)), m.styles.DiffAdd.Render("+ gitlab:"), textutil.Wrap(remote, max(10, width-11)))
}
