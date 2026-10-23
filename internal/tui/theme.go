package tui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

type Theme struct {
	Name       string
	Background color.Color
	Surface    color.Color
	SurfaceAlt color.Color
	Border     color.Color
	Text       color.Color
	Muted      color.Color
	Subtle     color.Color // between Text and Muted, for key names
	Accent     color.Color
	Epic       color.Color
	Issue      color.Color
	Milestone  color.Color
	Project    color.Color
	Open       color.Color
	Closed     color.Color
	Push       color.Color
	Pull       color.Color
	Conflict   color.Color
	Success    color.Color
	Danger     color.Color
}

type Styles struct {
	Panel           lipgloss.Style
	ActivePanel     lipgloss.Style
	Tab             lipgloss.Style
	ActiveTab       lipgloss.Style
	SelectionMarker lipgloss.Style
	ListHeader      lipgloss.Style
	Muted           lipgloss.Style
	Title           lipgloss.Style
	Heading         lipgloss.Style
	Search          lipgloss.Style
	Status          lipgloss.Style
	Error           lipgloss.Style
	Epic            lipgloss.Style
	Issue           lipgloss.Style
	Milestone       lipgloss.Style
	Project         lipgloss.Style
	Conflict        lipgloss.Style
	Pull            lipgloss.Style
	Push            lipgloss.Style
	Open            lipgloss.Style
	Closed          lipgloss.Style
	Chip            lipgloss.Style
	HeaderBrand     lipgloss.Style
	HeaderMetric    lipgloss.Style
	// Key hints, after Crush: keys in a subtle tone, descriptions one step
	// dimmer and a discreet separator, so hints never compete with content.
	HelpKey       lipgloss.Style
	HelpDesc      lipgloss.Style
	HelpAction    lipgloss.Style // action names in the shortcut dialog
	HelpSeparator lipgloss.Style
	// Dialogs: rounded accent frame and a title followed by a ╱╱╱ gradient
	// from DialogGradFrom to DialogGradTo.
	Dialog         lipgloss.Style
	DialogTitle    lipgloss.Style
	DialogGradFrom color.Color
	DialogGradTo   color.Color
	DialogPill     lipgloss.Style
	DialogPillOn   lipgloss.Style
	DialogPrompt   lipgloss.Style
	ConflictBox    lipgloss.Style
	DiffBox        lipgloss.Style
	DiffAdd        lipgloss.Style
	DiffRemove     lipgloss.Style
	DiffContext    lipgloss.Style
}

func themeByName(name string) Theme {
	switch name {
	case "light":
		return Theme{
			Name: "light", Background: lipgloss.Color("#F7F8FA"), Surface: lipgloss.Color("#FFFFFF"), SurfaceAlt: lipgloss.Color("#EEF2F7"),
			Border: lipgloss.Color("#CBD5E1"), Text: lipgloss.Color("#18212F"), Muted: lipgloss.Color("#64748B"), Subtle: lipgloss.Color("#475569"), Accent: lipgloss.Color("#2563EB"),
			Epic: lipgloss.Color("#7C3AED"), Issue: lipgloss.Color("#0891B2"), Milestone: lipgloss.Color("#B45309"), Project: lipgloss.Color("#0F766E"),
			Open: lipgloss.Color("#15803D"), Closed: lipgloss.Color("#64748B"), Push: lipgloss.Color("#2563EB"), Pull: lipgloss.Color("#7C3AED"),
			Conflict: lipgloss.Color("#DC2626"), Success: lipgloss.Color("#15803D"), Danger: lipgloss.Color("#DC2626"),
		}
	default:
		return Theme{
			Name: "dark", Background: lipgloss.Color("#0B1020"), Surface: lipgloss.Color("#121A2B"), SurfaceAlt: lipgloss.Color("#162035"),
			Border: lipgloss.Color("#334155"), Text: lipgloss.Color("#E5E7EB"), Muted: lipgloss.Color("#8290A6"), Subtle: lipgloss.Color("#AEB8C8"), Accent: lipgloss.Color("#38BDF8"),
			Epic: lipgloss.Color("#C084FC"), Issue: lipgloss.Color("#22D3EE"), Milestone: lipgloss.Color("#FBBF24"), Project: lipgloss.Color("#2DD4BF"),
			Open: lipgloss.Color("#4ADE80"), Closed: lipgloss.Color("#94A3B8"), Push: lipgloss.Color("#60A5FA"), Pull: lipgloss.Color("#C084FC"),
			Conflict: lipgloss.Color("#FB7185"), Success: lipgloss.Color("#4ADE80"), Danger: lipgloss.Color("#FB7185"),
		}
	}
}

func stylesFor(t Theme) Styles {
	return Styles{
		Panel:           lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Border).Padding(0, 1),
		ActivePanel:     lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Accent).Padding(0, 1),
		Tab:             lipgloss.NewStyle().Foreground(t.Muted).Padding(0, 1),
		ActiveTab:       lipgloss.NewStyle().Foreground(t.Accent).Bold(true).Padding(0, 1),
		SelectionMarker: lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		ListHeader:      lipgloss.NewStyle().Foreground(t.Muted).Background(t.SurfaceAlt),
		Muted:           lipgloss.NewStyle().Foreground(t.Muted),
		Title:           lipgloss.NewStyle().Foreground(t.Text).Bold(true),
		Heading:         lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		Search:          lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		Status:          lipgloss.NewStyle().Foreground(t.Muted),
		Error:           lipgloss.NewStyle().Foreground(t.Danger).Bold(true),
		Epic:            lipgloss.NewStyle().Foreground(t.Epic).Bold(true),
		Issue:           lipgloss.NewStyle().Foreground(t.Issue).Bold(true),
		Milestone:       lipgloss.NewStyle().Foreground(t.Milestone).Bold(true),
		Project:         lipgloss.NewStyle().Foreground(t.Project).Bold(true),
		Conflict:        lipgloss.NewStyle().Foreground(t.Conflict).Bold(true),
		Pull:            lipgloss.NewStyle().Foreground(t.Pull).Bold(true),
		Push:            lipgloss.NewStyle().Foreground(t.Push).Bold(true),
		Open:            lipgloss.NewStyle().Foreground(t.Open).Bold(true),
		Closed:          lipgloss.NewStyle().Foreground(t.Closed),
		Chip:            lipgloss.NewStyle().Foreground(t.Text).Background(t.SurfaceAlt).Padding(0, 1),
		HeaderBrand:     lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		HeaderMetric:    lipgloss.NewStyle().Foreground(t.Muted),
		ConflictBox:     lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Conflict).Padding(0, 1),
		DiffBox:         lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Border).Padding(0, 1),
		DiffAdd:         lipgloss.NewStyle().Foreground(t.Success),
		DiffRemove:      lipgloss.NewStyle().Foreground(t.Danger),
		DiffContext:     lipgloss.NewStyle().Foreground(t.Muted),
		HelpKey:         lipgloss.NewStyle().Foreground(t.Subtle),
		HelpDesc:        lipgloss.NewStyle().Foreground(t.Muted),
		HelpAction:      lipgloss.NewStyle().Foreground(t.Text),
		HelpSeparator:   lipgloss.NewStyle().Foreground(t.Border),
		Dialog:          lipgloss.NewStyle().Foreground(t.Text).Border(lipgloss.RoundedBorder()).BorderForeground(t.Accent).Padding(0, 1),
		DialogTitle:     lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
		DialogGradFrom:  t.Accent,
		DialogGradTo:    t.Epic,
		DialogPill:      lipgloss.NewStyle().Foreground(t.Muted).Padding(0, 1),
		DialogPillOn:    lipgloss.NewStyle().Foreground(t.Surface).Background(t.Accent).Bold(true).Padding(0, 1),
		DialogPrompt:    lipgloss.NewStyle().Foreground(t.Accent).Bold(true),
	}
}
