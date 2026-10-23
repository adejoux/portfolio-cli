package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// keyHint is one "key description" pair of a help line.
type keyHint struct {
	Key, Desc string
}

const (
	helpSeparator = " • "
	helpEllipsis  = "…"
)

// helpHint is pinned at the end of the footer so the way to discover every
// shortcut stays visible however narrow the terminal is.
var helpHint = keyHint{Key: "?", Desc: "more"}

// renderKeyHints packs hints on a single line of at most width cells, in the
// style of Crush's short help: "key desc • key desc • …". Hints that do not
// fit are replaced by an ellipsis, and the line never ends on a separator.
// The pinned hint, when set, is always kept at the end.
func (m Model) renderKeyHints(hints []keyHint, pinned *keyHint, width int) string {
	if width <= 0 {
		return ""
	}
	sep := m.styles.HelpSeparator.Render(helpSeparator)
	segment := func(h keyHint) string {
		return m.styles.HelpKey.Render(h.Key) + " " + m.styles.HelpDesc.Render(h.Desc)
	}

	tail := ""
	if pinned != nil {
		tail = segment(*pinned)
		if lipgloss.Width(tail) > width {
			return ansi.Truncate(tail, width, helpEllipsis)
		}
	}
	budget := width
	if tail != "" {
		budget -= lipgloss.Width(sep) + lipgloss.Width(tail)
	}

	ellipsis := m.styles.HelpSeparator.Render(helpEllipsis)
	var b strings.Builder
	used := 0
	for i, h := range hints {
		seg := segment(h)
		if used > 0 {
			seg = sep + seg
		}
		w := lipgloss.Width(seg)
		// Keep room for " …" unless this is the last hint, so a cut line
		// always says that more hints exist.
		reserve := 0
		if i < len(hints)-1 {
			reserve = 1 + lipgloss.Width(ellipsis)
		}
		if used+w+reserve > budget {
			if used > 0 {
				b.WriteString(" ")
				used++
			}
			if used+lipgloss.Width(ellipsis) <= budget {
				b.WriteString(ellipsis)
				used += lipgloss.Width(ellipsis)
			}
			break
		}
		b.WriteString(seg)
		used += w
	}
	if tail != "" {
		if used > 0 {
			b.WriteString(sep)
		}
		b.WriteString(tail)
	}
	return b.String()
}

// dialogTitle renders a dialog title followed by a ╱╱╱ rule that fills the
// remaining width with a gradient, as in Crush's dialogs.
func (m Model) dialogTitle(title string, width int) string {
	rendered := m.styles.DialogTitle.Render(title)
	if lipgloss.Width(rendered) >= width {
		return ansi.Truncate(rendered, width, helpEllipsis)
	}
	n := width - lipgloss.Width(rendered) - 1
	if n <= 0 {
		return rendered
	}
	colors := lipgloss.Blend1D(n, m.styles.DialogGradFrom, m.styles.DialogGradTo)
	var rule strings.Builder
	for i := 0; i < n; i++ {
		style := lipgloss.NewStyle()
		if i < len(colors) && colors[i] != nil {
			style = style.Foreground(colors[i])
		}
		rule.WriteString(style.Render("╱"))
	}
	return rendered + " " + rule.String()
}

// overlay draws a dialog centred over base, which keeps the screen behind the
// dialog visible like Crush's modal dialogs.
func overlay(base, dialog string, width, height int) string {
	dw, dh := lipgloss.Width(dialog), lipgloss.Height(dialog)
	x := max(0, (width-dw)/2)
	y := max(0, (height-dh)/2)
	return lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(dialog).X(x).Y(y).Z(1),
	).Render()
}

// hints renders "key desc" pairs (alternating key and description) as a key
// hint line in the shared style. width <= 0 means no width limit.
func (m Model) hints(width int, pairs ...string) string {
	list := make([]keyHint, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		list = append(list, keyHint{Key: pairs[i], Desc: pairs[i+1]})
	}
	if width <= 0 {
		width = 1 << 16
	}
	return m.renderKeyHints(list, nil, width)
}
