package tui

import (
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestIssueImportKeyUsesContextualImportForm(t *testing.T) {
	m := Model{
		page:   PageIssues,
		remote: "gitlab-main",
		projects: []*domain.Project{
			{
				ID:   "api",
				Name: "API",
				GitLab: domain.ProjectGitLab{
					Remote: "gitlab-main",
					Path:   "group/api",
				},
			},
		},
	}
	form, err := m.newContextualImportForm()
	if err != nil {
		t.Fatal(err)
	}
	if form == nil || !form.Import || form.Kind != domain.KindIssue {
		t.Fatalf("unexpected form %#v", form)
	}
}

func TestStatusBarIsSeparateFromFooterHints(t *testing.T) {
	m := Model{
		status: "Imported issue OAuth",
		styles: stylesFor(themeByName("dark")),
		page:   PageIssues,
	}
	status := m.renderStatusBar(100)
	footer := m.renderFooter(100)

	if !strings.Contains(status, "Imported issue OAuth") {
		t.Fatalf("status message missing: %q", status)
	}
	if strings.Contains(footer, "Imported issue OAuth") {
		t.Fatalf("status leaked into footer: %q", footer)
	}
	if !strings.Contains(footer, "import") {
		t.Fatalf("contextual import hint missing from footer: %q", footer)
	}
}

func TestErrorStatusBarDoesNotReplaceKeyboardFooter(t *testing.T) {
	m := Model{
		status: "Import failed",
		err:    errForStatusTest("GitLab item not found"),
		styles: stylesFor(themeByName("dark")),
		page:   PageIssues,
	}
	if !strings.Contains(m.renderStatusBar(100), "GitLab item not found") {
		t.Fatal("error missing from status bar")
	}
	if !strings.Contains(m.renderFooter(100), "navigate") {
		t.Fatal("keyboard footer should remain visible on error")
	}
}

type errForStatusTest string

func (e errForStatusTest) Error() string { return string(e) }
