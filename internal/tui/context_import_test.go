package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestContextualImportForms(t *testing.T) {
	project := &domain.Project{
		ID:     "api",
		Name:   "API",
		GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"},
	}
	cases := []struct {
		page    Page
		kind    domain.Kind
		project bool
	}{
		{PageIssues, domain.KindIssue, false},
		{PageEpics, domain.KindEpic, false},
		{PageMilestones, domain.KindMilestone, false},
		{PageProjects, "", true},
	}
	for _, tc := range cases {
		m := Model{
			page:     tc.page,
			remote:   "gitlab-main",
			projects: []*domain.Project{project},
		}
		form, err := m.newContextualImportForm()
		if err != nil {
			t.Fatalf("page %v: %v", tc.page, err)
		}
		if !form.Import {
			t.Fatalf("page %v: expected import form", tc.page)
		}
		if form.Kind != tc.kind || form.Project != tc.project {
			t.Fatalf("page %v: kind=%q project=%v", tc.page, form.Kind, form.Project)
		}
	}
}

func TestIssueImportRequiresMappedProject(t *testing.T) {
	m := Model{
		page:   PageIssues,
		remote: "gitlab-main",
		projects: []*domain.Project{
			{ID: "local", Name: "Local"},
		},
	}
	if _, err := m.newContextualImportForm(); err == nil {
		t.Fatal("expected error without GitLab-mapped project")
	}
}
