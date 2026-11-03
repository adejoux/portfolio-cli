package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
	tuitheme "github.com/adejoux/tuikit/theme"
)

// Theme adds portfolio's domain colours to the shared tuikit roles.
type Theme struct {
	tuitheme.Theme
	Epic      color.Color
	Issue     color.Color
	Milestone color.Color
	Project   color.Color
	Open      color.Color
	Closed    color.Color
	Push      color.Color
	Pull      color.Color
	Conflict  color.Color
}

// Styles adds portfolio's domain styles to the shared tuikit styles.
type Styles struct {
	tuitheme.Styles
	Epic        lipgloss.Style
	Issue       lipgloss.Style
	Milestone   lipgloss.Style
	Project     lipgloss.Style
	Conflict    lipgloss.Style
	Pull        lipgloss.Style
	Push        lipgloss.Style
	Open        lipgloss.Style
	Closed      lipgloss.Style
	ConflictBox lipgloss.Style
}

func themeByName(name string) Theme {
	base := tuitheme.ByName(name)
	if base.Name == "light" {
		return Theme{
			Theme: base,
			Epic:  lipgloss.Color("#7C3AED"), Issue: lipgloss.Color("#0891B2"), Milestone: lipgloss.Color("#B45309"), Project: lipgloss.Color("#0F766E"),
			Open: lipgloss.Color("#15803D"), Closed: lipgloss.Color("#64748B"), Push: lipgloss.Color("#2563EB"), Pull: lipgloss.Color("#7C3AED"),
			Conflict: lipgloss.Color("#DC2626"),
		}
	}
	return Theme{
		Theme: base,
		Epic:  lipgloss.Color("#C084FC"), Issue: lipgloss.Color("#22D3EE"), Milestone: lipgloss.Color("#FBBF24"), Project: lipgloss.Color("#2DD4BF"),
		Open: lipgloss.Color("#4ADE80"), Closed: lipgloss.Color("#94A3B8"), Push: lipgloss.Color("#60A5FA"), Pull: lipgloss.Color("#C084FC"),
		Conflict: lipgloss.Color("#FB7185"),
	}
}

func stylesFor(t Theme) Styles {
	return Styles{
		Styles:      tuitheme.NewStyles(t.Theme),
		Epic:        lipgloss.NewStyle().Foreground(t.Epic).Bold(true),
		Issue:       lipgloss.NewStyle().Foreground(t.Issue).Bold(true),
		Milestone:   lipgloss.NewStyle().Foreground(t.Milestone).Bold(true),
		Project:     lipgloss.NewStyle().Foreground(t.Project).Bold(true),
		Conflict:    lipgloss.NewStyle().Foreground(t.Conflict).Bold(true),
		Pull:        lipgloss.NewStyle().Foreground(t.Pull).Bold(true),
		Push:        lipgloss.NewStyle().Foreground(t.Push).Bold(true),
		Open:        lipgloss.NewStyle().Foreground(t.Open).Bold(true),
		Closed:      lipgloss.NewStyle().Foreground(t.Closed),
		ConflictBox: lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Conflict).Padding(0, 1),
	}
}
