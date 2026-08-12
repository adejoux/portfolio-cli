package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

type diffLineKind int

const (
	diffContext diffLineKind = iota
	diffRemove
	diffAdd
)

type diffLine struct {
	Kind diffLineKind
	Text string
}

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
		for _, dl := range unifiedLineDiff(description.Local, description.Remote) {
			text := truncate(dl.Text, max(8, width-2))
			switch dl.Kind {
			case diffRemove:
				lines = append(lines, m.styles.DiffRemove.Render("- "+text))
			case diffAdd:
				lines = append(lines, m.styles.DiffAdd.Render("+ "+text))
			default:
				lines = append(lines, m.styles.DiffContext.Render("  "+text))
			}
		}
	}

	if len(r.Diffs) == 0 {
		lines = append(lines, "", m.styles.Muted.Render("No current field-level difference is available for this item."))
	}

	if r.Action == portfoliosync.ActionConflict {
		lines = append(lines, "", m.styles.FooterKey.Render("l")+" local wins   "+m.styles.FooterKey.Render("r")+" GitLab wins   "+m.styles.FooterKey.Render("a")+" apply this item")
	} else {
		lines = append(lines, "", m.styles.FooterKey.Render("a")+" apply this item   "+m.styles.FooterKey.Render("esc")+" back")
	}
	return cropLinesFrom(strings.Join(lines, "\n"), m.detailOffset, height)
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
		left := m.styles.DiffBox.Width(colW).Render(m.styles.Muted.Render("LOCAL") + "\n" + wrapPlain(local, colW-2))
		right := m.styles.DiffBox.Width(colW).Render(m.styles.Muted.Render("GITLAB") + "\n" + wrapPlain(remote, colW-2))
		return field + "\n" + lipgloss.JoinHorizontal(lipgloss.Top, left, " ", right)
	}
	return fmt.Sprintf("%s\n%s %s\n%s %s", field, m.styles.DiffRemove.Render("- local:"), wrapPlain(local, max(10, width-10)), m.styles.DiffAdd.Render("+ gitlab:"), wrapPlain(remote, max(10, width-11)))
}

func unifiedLineDiff(local, remote string) []diffLine {
	a := splitDiffLines(local)
	b := splitDiffLines(remote)
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]diffLine, 0, n+m)
	for i, j := 0, 0; i < n || j < m; {
		switch {
		case i < n && j < m && a[i] == b[j]:
			out = append(out, diffLine{Kind: diffContext, Text: a[i]})
			i++
			j++
		case j >= m || (i < n && dp[i+1][j] >= dp[i][j+1]):
			out = append(out, diffLine{Kind: diffRemove, Text: a[i]})
			i++
		default:
			out = append(out, diffLine{Kind: diffAdd, Text: b[j]})
			j++
		}
	}
	return trimUnchangedDiffContext(out, 3)
}

func splitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func trimUnchangedDiffContext(lines []diffLine, context int) []diffLine {
	if len(lines) == 0 {
		return lines
	}
	changed := make([]bool, len(lines))
	for i, line := range lines {
		if line.Kind == diffContext {
			continue
		}
		start := max(0, i-context)
		end := min(len(lines), i+context+1)
		for j := start; j < end; j++ {
			changed[j] = true
		}
	}
	var out []diffLine
	gap := false
	for i, line := range lines {
		if !changed[i] {
			gap = len(out) > 0
			continue
		}
		if gap {
			out = append(out, diffLine{Kind: diffContext, Text: "…"})
			gap = false
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return lines
	}
	return out
}
