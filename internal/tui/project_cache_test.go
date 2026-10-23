package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestProjectPathCandidatesUseGitLabCacheAndPrefixes(t *testing.T) {
	m := Model{
		remote: "gitlab-main",
		cfg: config.Config{
			Remotes: map[string]config.Remote{
				"gitlab-main": {GroupPath: "platform"},
			},
		},
		gitlabProjects: []gitlabremote.Project{
			{Name: "API", PathWithNamespace: "platform/backend/api"},
			{Name: "Worker", PathWithNamespace: "platform/backend/worker"},
		},
		projects: []*domain.Project{
			{ID: "web", GitLab: domain.ProjectGitLab{Path: "platform/frontend/web"}},
		},
	}
	got := m.projectPathCandidates()
	want := map[string]bool{
		"platform/":               true,
		"platform/backend/":       true,
		"platform/backend/api":    true,
		"platform/backend/worker": true,
		"platform/frontend/":      true,
		"platform/frontend/web":   true,
	}
	for _, value := range got {
		delete(want, value)
	}
	if len(want) != 0 {
		t.Fatalf("missing candidates %#v; got %#v", want, got)
	}
}

func TestProjectGitLabPathIsWholeValueCompletion(t *testing.T) {
	m := Model{
		gitlabProjects: []gitlabremote.Project{
			{PathWithNamespace: "platform/backend/api"},
		},
	}
	form := m.newProjectForm()
	var pathField *createField
	for i := range form.Fields {
		if form.Fields[i].Key == "gitlab_path" {
			pathField = &form.Fields[i]
			break
		}
	}
	if pathField == nil {
		t.Fatal("gitlab_path field missing")
	}
	if pathField.Kind != createCompletion || !pathField.CompletionWhole {
		t.Fatalf("gitlab path should be whole-value completion: %#v", pathField)
	}
}

func TestProjectImportBrowserMarksMappedProjects(t *testing.T) {
	m := Model{
		remote: "gitlab-main",
		gitlabProjects: []gitlabremote.Project{
			{Name: "API", PathWithNamespace: "platform/api"},
			{Name: "Worker", PathWithNamespace: "platform/worker"},
		},
		projects: []*domain.Project{
			{ID: "api", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"}},
		},
	}
	m.openProjectImportBrowser()
	if m.projectImport == nil || len(m.projectImport.Items) != 2 {
		t.Fatal("project import browser not initialized")
	}
	if !m.projectImport.Items[0].Imported || m.projectImport.Items[0].LocalID != "api" {
		t.Fatalf("imported project not recognized: %#v", m.projectImport.Items[0])
	}
}
