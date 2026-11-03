package tui

import (
	"github.com/adejoux/tuikit/dialog"
	"github.com/adejoux/tuikit/keyhints"
)

// keyHint is one "key description" pair of a help line.
type keyHint = keyhints.Hint

// helpHint is pinned at the end of the footer so the way to discover every
// shortcut stays visible however narrow the terminal is.
var helpHint = keyhints.More

// renderKeyHints packs hints on a single line of at most width cells, in the
// style of Crush's short help. The pinned hint, when set, is always kept at
// the end.
func (m Model) renderKeyHints(hints []keyHint, pinned *keyHint, width int) string {
	return keyhints.Render(m.styles.Styles, hints, pinned, width)
}

// dialogTitle renders a dialog title followed by a ╱╱╱ gradient rule.
func (m Model) dialogTitle(title string, width int) string {
	return dialog.Title(m.styles.Styles, title, width)
}

// overlay draws a dialog centred over base.
func overlay(base, d string, width, height int) string {
	return dialog.Overlay(base, d, width, height)
}

// hints renders "key desc" pairs (alternating key and description) as a key
// hint line in the shared style. width <= 0 means no width limit.
func (m Model) hints(width int, pairs ...string) string {
	return keyhints.Pairs(m.styles.Styles, width, pairs...)
}
