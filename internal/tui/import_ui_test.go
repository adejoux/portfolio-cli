package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/charmbracelet/x/ansi"
)

func TestProjectImportUsesSharedHeaderAndExplicitImportStates(t *testing.T) {
	m := Model{
		styles: stylesFor(themeByName("dark")),
		projectImport: &projectImportModel{
			Items: []projectImportEntry{
				{Remote: gitlabremote.Project{Name: "API", Path: "api", PathWithNamespace: "group/api"}},
				{Remote: gitlabremote.Project{Name: "Web", Path: "web", PathWithNamespace: "group/web"}, Imported: true, LocalID: "web-local", ImportState: importItemUpToDate},
			},
			Visible: []int{0, 1},
		},
	}
	output := ansi.Strip(m.renderProjectImport(120, 28))
	for _, expected := range []string{"All 2", "New 1", "Up to date 1", "Search: /", "NEW", "UP TO DATE", "local web-local", "? help"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("project import output does not contain %q: %q", expected, output)
		}
	}
}

func TestWorkItemImportShowsSelectionAndMetadataOnSeparateLines(t *testing.T) {
	created := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	m := Model{
		styles: stylesFor(themeByName("dark")),
		workItemImport: &workItemImportModel{
			Kind: domain.KindIssue,
			Items: []workItemImportEntry{{
				Kind: domain.KindIssue, IID: "42", Title: "Library migration", State: "opened",
				ProjectID: "api", ProjectPath: "group/api", CreatedAt: created,
			}},
			Visible:  []int{0},
			Selected: map[string]bool{"api:42": true},
		},
	}
	output := ansi.Strip(m.renderWorkItemImport(120, 24))
	for _, expected := range []string{"1 selected", "#42", "Library migration", "NEW", "group/api · OPENED · 2026-09-20"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("work item import output does not contain %q: %q", expected, output)
		}
	}
}

func TestImportHelpIsContextualAndDoesNotCloseBrowser(t *testing.T) {
	m := Model{
		styles: stylesFor(themeByName("dark")),
		workItemImport: &workItemImportModel{
			Kind: domain.KindEpic, Items: []workItemImportEntry{{Kind: domain.KindEpic, IID: "7", Title: "Platform"}},
			Visible: []int{0}, Selected: map[string]bool{},
		},
	}
	next, _ := m.handleWorkItemImportKey(tea.KeyPressMsg{Code: '?'})
	withHelp := next.(Model)
	if !withHelp.importHelp || withHelp.workItemImport == nil {
		t.Fatalf("help did not open without closing import browser: %#v", withHelp)
	}
	output := ansi.Strip(withHelp.renderWorkItemImport(100, 30))
	for _, expected := range []string{"Import actions", "select all visible entries", "toggle recursive children"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("help output does not contain %q: %q", expected, output)
		}
	}
	next, _ = withHelp.handleWorkItemImportKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	closed := next.(Model)
	if closed.importHelp || closed.workItemImport == nil {
		t.Fatalf("escape did not only close help: %#v", closed)
	}
}

func TestImportHelpExplainsOpenFilterPanel(t *testing.T) {
	m := Model{
		styles: stylesFor(themeByName("dark")),
		projectImport: &projectImportModel{
			Facets: importFilterState{Panel: &filterPanel{Draft: FilterSet{}}},
		},
		importHelp: true,
	}
	output := ansi.Strip(m.renderProjectImport(100, 30))
	for _, expected := range []string{"Filter facets", "change facet", "clear every facet"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("filter help output does not contain %q: %q", expected, output)
		}
	}
}

func TestImportDetailsShowFullGitLabURLAndLocalMapping(t *testing.T) {
	m := Model{
		styles: stylesFor(themeByName("dark")),
		milestoneImport: &milestoneImportModel{
			Items: []milestoneImportEntry{{
				Remote:   gitlabremote.Milestone{IID: 3, Title: "Q4", State: "active", WebURL: "https://gitlab.example.com/groups/platform/-/milestones/3"},
				Imported: true, LocalID: "mil_q4",
			}},
			Visible: []int{0},
		},
		importDetails: true,
	}
	output := ansi.Strip(m.renderMilestoneImport(120, 24))
	for _, expected := range []string{"Milestone import details", "https://gitlab.example.com/groups/platform/-/milestones/3", "mil_q4"} {
		if !strings.Contains(output, expected) {
			t.Fatalf("details output does not contain %q: %q", expected, output)
		}
	}
}
