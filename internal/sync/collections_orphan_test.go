package sync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestRemoteCollectionPlanPrunesOrphanEpic(t *testing.T) {
	cfg := config.Default()
	cfg.Remotes = make(map[string]config.Remote)
	cfg.Remotes["test"] = config.Remote{Type: "gitlab", URL: "http://127.0.0.1:1", GroupPath: "group", TokenEnv: "PORTFOLIO_TEST_MISSING_TOKEN"}
	t.Setenv("PORTFOLIO_TEST_MISSING_TOKEN", "test-token")
	// No network request is needed: the tracked epic no longer has a local owner.
	collections := map[string]CollectionSnapshot{
		"epic:missing": {Key: "epic:missing", Kind: CollectionEpic, LocalID: "missing", RemoteID: "gid://gitlab/WorkItem/123"},
	}
	plan, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "test", nil, nil, nil, collections)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Removed) != 1 || plan.Removed[0] != "epic:missing" {
		t.Fatalf("removed=%v", plan.Removed)
	}
	if len(plan.Current) != 0 {
		t.Fatalf("current=%v", plan.Current)
	}
}

func TestRemoteCollectionPlanPreservesEpicWhenGitLabRootMissing(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errors":[{"message":"The resource that you are attempting to access does not exist"}]}`))
	}))
	defer upstream.Close()
	t.Setenv("PORTFOLIO_TEST_MISSING_TOKEN", "test-token")
	cfg := config.Default()
	cfg.Remotes = make(map[string]config.Remote)
	cfg.Remotes["test"] = config.Remote{Type: "gitlab", URL: upstream.URL, GroupPath: "group", TokenEnv: "PORTFOLIO_TEST_MISSING_TOKEN"}
	tracked := CollectionSnapshot{Key: "epic:missing", Kind: CollectionEpic, LocalID: "missing", RemoteID: "gid://gitlab/WorkItem/123", Title: "Missing remote", Members: []CollectionMember{{RemoteID: "gid://gitlab/WorkItem/456", Title: "Preserved child"}}}
	epic := &domain.WorkItem{ID: "missing", Kind: domain.KindEpic, Title: "Missing remote"}
	plan, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "test", []*domain.WorkItem{epic}, nil, nil, map[string]CollectionSnapshot{tracked.Key: tracked})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Removed) != 0 {
		t.Fatalf("unexpected removals: %v", plan.Removed)
	}
	got, ok := plan.Current[tracked.Key]
	if !ok || len(got.Members) != 1 || got.Members[0].Title != "Preserved child" {
		t.Fatalf("baseline was lost: %+v", got)
	}
}
