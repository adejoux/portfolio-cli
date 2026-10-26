package tui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/config"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func projectCacheTestModel(t *testing.T) Model {
	t.Helper()
	m := testListModel(nil)
	m.cfg = config.Default()
	m.cfg.Storage.Root = t.TempDir()
	m.cfg.Remotes = map[string]config.Remote{"gl": {URL: "https://gitlab.example", GroupPath: "acme", TokenEnv: "TOKEN"}}
	m.remote = "gl"
	m.page = PageProjects
	return m
}

func TestProjectCacheRoundTrip(t *testing.T) {
	root := t.TempDir()
	saved := time.Date(2026, 10, 26, 9, 0, 0, 0, time.UTC)
	projects := []gitlabremote.Project{{Name: "API", PathWithNamespace: "acme/api"}}
	if err := saveProjectCache(root, "gl", "acme", projects, saved); err != nil {
		t.Fatal(err)
	}
	cache, ok := loadProjectCache(root, "gl", "acme")
	if !ok || !cache.SavedAt.Equal(saved) || len(cache.Projects) != 1 || cache.Projects[0].PathWithNamespace != "acme/api" {
		t.Fatalf("cache=%+v ok=%v", cache, ok)
	}
	if _, ok := loadProjectCache(root, "gl", "other-group"); ok {
		t.Fatal("a list saved for another group must be ignored")
	}
}

func TestDirectProjectImportOpensWithoutWaitingForTheList(t *testing.T) {
	m := projectCacheTestModel(t)
	next, cmd := m.handleKey(tea.KeyPressMsg{Code: 'I', Text: "I"})
	m = next.(Model)
	if m.createForm == nil || !m.createForm.Import || m.busy {
		t.Fatalf("the import form should open at once (form=%v busy=%v)", m.createForm, m.busy)
	}
	if cmd == nil || !m.projectListLoading {
		t.Fatal("the GitLab list should load in the background")
	}

	// The list arrives while the form is open: completion uses it.
	field := m.projectPathField()
	field.Input.SetValue("acme/pay")
	next, _ = m.Update(projectCacheMsg{projects: []gitlabremote.Project{{Name: "Payments", PathWithNamespace: "acme/payments"}}, savedAt: time.Now()})
	m = next.(Model)
	if m.projectListLoading || m.createForm == nil {
		t.Fatal("the form must stay open when the list arrives")
	}
	if field := m.projectPathField(); len(field.Suggestions) == 0 || field.Suggestions[0].Value != "acme/payments" {
		t.Fatalf("suggestions=%+v", field.Suggestions)
	}
}

func TestFreshProjectListIsNotReloaded(t *testing.T) {
	m := projectCacheTestModel(t)
	m.gitlabProjects = []gitlabremote.Project{{Name: "API", PathWithNamespace: "acme/api"}}
	m.projectCacheSavedAt = time.Now().Add(-time.Hour)
	if cmd := m.refreshProjectListCmd(false); cmd != nil {
		t.Fatal("a list younger than the TTL should be reused")
	}
	if cmd := m.refreshProjectListCmd(true); cmd == nil {
		t.Fatal("a forced refresh should reload")
	}
	if cmd := m.refreshProjectListCmd(true); cmd != nil {
		t.Fatal("a load already running should not start another")
	}
}

func TestProjectBrowserOpensFromTheSavedList(t *testing.T) {
	m := projectCacheTestModel(t)
	if err := saveProjectCache(m.cfg.Storage.Root, "gl", "acme", []gitlabremote.Project{{Name: "API", PathWithNamespace: "acme/api"}}, time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	m.loadProjectCacheFromDisk()
	next, cmd := m.handleKey(tea.KeyPressMsg{Code: 'i', Text: "i"})
	m = next.(Model)
	if m.projectImport == nil || len(m.projectImport.Items) != 1 || m.busy {
		t.Fatalf("the browser should open from the saved list: %+v", m.projectImport)
	}
	if cmd == nil {
		t.Fatal("a stale list should refresh in the background")
	}
	m.projectImport.Query = "pay"
	next, _ = m.Update(projectCacheMsg{projects: []gitlabremote.Project{
		{Name: "API", PathWithNamespace: "acme/api"}, {Name: "Payments", PathWithNamespace: "acme/payments"},
	}, savedAt: time.Now()})
	m = next.(Model)
	if len(m.projectImport.Items) != 2 || m.projectImport.Query != "pay" {
		t.Fatalf("the open browser should update in place: %+v", m.projectImport)
	}
}

func TestProjectBrowserWaitsWithoutAnyList(t *testing.T) {
	m := projectCacheTestModel(t)
	next, cmd := m.handleKey(tea.KeyPressMsg{Code: 'i', Text: "i"})
	m = next.(Model)
	if m.projectImport != nil || !m.busy || cmd == nil {
		t.Fatal("without any list the browser waits for GitLab")
	}
	next, _ = m.Update(projectCacheMsg{projects: []gitlabremote.Project{{Name: "API", PathWithNamespace: "acme/api"}}, savedAt: time.Now()})
	if got := next.(Model); got.projectImport == nil || got.busy {
		t.Fatal("the browser should open when the list arrives")
	}
}

func TestProjectPathSearchesGitLabWhenTheListHasNoMatch(t *testing.T) {
	m := projectCacheTestModel(t)
	m.gitlabProjects = []gitlabremote.Project{{Name: "API", PathWithNamespace: "acme/api"}}
	m.projectCacheSavedAt = time.Now()
	form, err := m.newContextualImportForm()
	if err != nil {
		t.Fatal(err)
	}
	m.createForm = form

	field := m.projectPathField()
	field.Input.SetValue("acme/pa")
	refreshCompletion(field)
	if cmd := m.scheduleProjectSearch(); cmd != nil {
		t.Fatal("a two-letter segment is too short to search")
	}
	field.Input.SetValue("acme/pay")
	refreshCompletion(field)
	if cmd := m.scheduleProjectSearch(); cmd == nil {
		t.Fatal("a path without a match should be searched")
	}
	stale := projectSearchTickMsg{seq: m.projectSearchSeq - 1, query: "pay"}
	if _, cmd := m.Update(stale); cmd != nil {
		t.Fatal("a superseded search must not run")
	}
	next, cmd := m.Update(projectSearchTickMsg{seq: m.projectSearchSeq, query: "pay"})
	m = next.(Model)
	if cmd == nil || !m.projectSearched["pay"] {
		t.Fatal("the current search should run once")
	}
	if cmd := m.scheduleProjectSearch(); cmd != nil {
		t.Fatal("the same query is searched only once")
	}
	next, _ = m.Update(projectSearchMsg{query: "pay", projects: []gitlabremote.Project{{Name: "Payments", PathWithNamespace: "acme/payments"}}})
	m = next.(Model)
	if field := m.projectPathField(); len(field.Suggestions) == 0 || field.Suggestions[0].Value != "acme/payments" {
		t.Fatalf("suggestions=%+v", field.Suggestions)
	}
	if len(m.gitlabProjects) != 2 {
		t.Fatalf("search results should join the list: %+v", m.gitlabProjects)
	}
}
