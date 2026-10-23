package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestDirectIssueImportFormUsesProjectPicker(t *testing.T) {
	m := Model{
		remote: "gitlab-main",
		projects: []*domain.Project{
			{
				ID: "api", Name: "API",
				GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"},
			},
		},
		page: PageIssues,
	}
	form, err := m.newContextualImportForm()
	if err != nil {
		t.Fatal(err)
	}
	if !form.Import || form.Kind != domain.KindIssue {
		t.Fatalf("unexpected form %#v", form)
	}
	var project *createField
	for i := range form.Fields {
		if form.Fields[i].Key == "project" {
			project = &form.Fields[i]
		}
	}
	if project == nil || project.Kind != createPicker {
		t.Fatalf("issue project should use searchable picker: %#v", project)
	}
}

func TestDirectEpicImportKeepsRecursiveOption(t *testing.T) {
	m := Model{remote: "gitlab-main", page: PageEpics}
	form, err := m.newContextualImportForm()
	if err != nil {
		t.Fatal(err)
	}
	if !formBool(*form, "children") {
		t.Fatal("direct epic import should default to recursive children")
	}
}

func TestDirectProjectImportUsesGitLabPathCompletion(t *testing.T) {
	m := Model{
		remote: "gitlab-main",
		page:   PageProjects,
		cfg: config.Config{
			Remotes: map[string]config.Remote{
				"gitlab-main": {GroupPath: "group"},
			},
		},
		gitlabProjects: []gitlabremote.Project{
			{Name: "API", PathWithNamespace: "group/backend/api"},
		},
	}
	form, err := m.newContextualImportForm()
	if err != nil {
		t.Fatal(err)
	}
	var path *createField
	for i := range form.Fields {
		if form.Fields[i].Key == "path" {
			path = &form.Fields[i]
		}
	}
	if path == nil || path.Kind != createCompletion || !path.CompletionWhole {
		t.Fatalf("project path should use whole-path completion: %#v", path)
	}
}
