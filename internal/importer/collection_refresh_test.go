package importer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestMilestoneMemberCanImportMissingProject(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects/platform/new-api" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":42,"name":"New API","path":"new-api","path_with_namespace":"platform/new-api"}`))
	}))
	defer api.Close()
	client, err := gitlabremote.NewWithHTTP(api.URL, "token", api.Client())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.NewProjectRepository(cfg)
	project, created, err := ensureCollectionProject(context.Background(), client, repo, "gitlab-main", "platform", "platform/new-api")
	if err != nil {
		t.Fatal(err)
	}
	if !created || project.GitLab.Path != "platform/new-api" {
		t.Fatalf("missing project not imported: %#v created=%v", project, created)
	}
}
