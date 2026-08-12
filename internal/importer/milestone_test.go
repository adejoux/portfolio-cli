package importer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestMilestoneGitLabImporterImportsByIID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{
			"id": 91,
			"iid": 12,
			"title": "2026 Q3",
			"description": "Quarter three",
			"state": "active",
			"start_date": "2026-07-01",
			"due_date": "2026-09-30",
			"web_url": "https://gitlab.example/groups/acme/portfolio/-/milestones/12"
		}]`))
	}))
	defer server.Close()

	client, err := gitlabremote.NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.NewMilestoneRepository(cfg)
	imp := NewMilestoneGitLab(client, repo)

	m, created, err := imp.ImportByIID(context.Background(), "gitlab-main", "acme/portfolio", 12, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !created {
		t.Fatal("expected milestone to be created")
	}
	if m.Title != "2026 Q3" || m.Remotes["gitlab-main"].ID != "91" || m.Remotes["gitlab-main"].IID != "12" {
		t.Fatalf("unexpected imported milestone: %#v", m)
	}
	if _, err := os.Stat(m.Path); err != nil {
		t.Fatalf("expected milestone file %s: %v", filepath.Base(m.Path), err)
	}
}

func TestMilestoneGitLabImporterSkipsExistingWithoutUpdate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":91,"iid":12,"title":"Remote title","state":"active"}]`))
	}))
	defer server.Close()

	client, _ := gitlabremote.NewWithHTTP(server.URL, "token", server.Client())
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.NewMilestoneRepository(cfg)
	imp := NewMilestoneGitLab(client, repo)

	first, _, err := imp.ImportByIID(context.Background(), "gitlab-main", "acme/portfolio", 12, false, false)
	if err != nil {
		t.Fatal(err)
	}
	first.Title = "Local title"
	if err := repo.Save(first); err != nil {
		t.Fatal(err)
	}

	second, created, err := imp.ImportByIID(context.Background(), "gitlab-main", "acme/portfolio", 12, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("did not expect duplicate import")
	}
	if second.Title != "Local title" {
		t.Fatalf("existing milestone should be preserved without --update, got %q", second.Title)
	}
}
