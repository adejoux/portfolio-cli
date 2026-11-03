package tui

import (
	"image/color"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/adejoux/tuikit/textutil"
)

func sortedUniqueLabels(values []string) []string {
	seen := map[string]string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; !exists {
			seen[key] = value
		}
	}
	out := make([]string, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i]) < strings.ToLower(out[j])
	})
	return out
}

func (m Model) labelStyle(value string) lipgloss.Style {
	palette := []color.Color{
		lipgloss.Color("#38BDF8"), lipgloss.Color("#C084FC"), lipgloss.Color("#2DD4BF"), lipgloss.Color("#FBBF24"), lipgloss.Color("#FB7185"),
	}
	if m.theme.Name == "light" {
		palette = []color.Color{
			lipgloss.Color("#0369A1"), lipgloss.Color("#7E22CE"), lipgloss.Color("#0F766E"), lipgloss.Color("#A16207"), lipgloss.Color("#BE123C"),
		}
	}
	var hash uint32 = 2166136261
	for _, value := range []byte(strings.ToLower(strings.TrimSpace(value))) {
		hash ^= uint32(value)
		hash *= 16777619
	}
	return lipgloss.NewStyle().Foreground(palette[int(hash%uint32(len(palette)))]).Bold(true)
}

func (m Model) renderLabel(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return m.labelStyle(value).Render("#" + value)
}

func (m Model) compactLabels(values []string, width int) string {
	labels := sortedUniqueLabels(values)
	if len(labels) == 0 || width <= 0 {
		return ""
	}
	separator := "  "
	render := func(shown int) string {
		parts := make([]string, 0, shown+1)
		for _, label := range labels[:shown] {
			parts = append(parts, m.renderLabel(label))
		}
		if hidden := len(labels) - shown; hidden > 0 {
			parts = append(parts, m.styles.Muted.Bold(true).Render("+"+strconv.Itoa(hidden)))
		}
		return strings.Join(parts, separator)
	}

	for shown := len(labels); shown >= 1; shown-- {
		candidate := render(shown)
		if lipgloss.Width(candidate) <= width {
			return candidate
		}
	}

	// Extremely narrow layouts still show the first label and the hidden count.
	overflow := m.styles.Muted.Bold(true).Render("+" + strconv.Itoa(len(labels)-1))
	available := max(1, width-lipgloss.Width(separator)-lipgloss.Width(overflow))
	first := "#" + labels[0]
	first = m.labelStyle(labels[0]).Render(textutil.Truncate(first, available))
	if len(labels) == 1 {
		return textutil.TruncateANSI(first, width)
	}
	return textutil.TruncateANSI(first+separator+overflow, width)
}
