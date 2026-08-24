package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/service"
	"github.com/example/portfolio-cli/internal/usercache"
)

func TestRefreshAssigneeNamesCachesGitLabName(t *testing.T) {
	gitlab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"data":{"users":{"nodes":[{"username":"alice","name":"Alice Martin"}]}}}`))
	}))
	defer gitlab.Close()

	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: gitlab.URL, TokenEnv: "PORTFOLIO_TEST_GITLAB_TOKEN", GroupPath: "group",
	}}
	t.Setenv("PORTFOLIO_TEST_GITLAB_TOKEN", "token")
	srv, err := New(cfg, Options{})
	if err != nil {
		t.Fatal(err)
	}
	snap := service.Snapshot{
		Remote: "gitlab-main",
		Issues: []*domain.WorkItem{{ID: "iss_1", Assignees: []string{"alice"}}},
		Users:  map[string]usercache.User{},
	}
	changed, err := srv.refreshAssigneeNames(context.Background(), snap)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected cache refresh")
	}
	directory, err := srv.userCache.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	if directory.Users["alice"].Name != "Alice Martin" {
		t.Fatalf("users=%#v", directory.Users)
	}
}
