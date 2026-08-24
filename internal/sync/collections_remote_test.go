package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestRemoteCollectionPlanDiscoversNewProjectIssue(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 101, "iid": 1, "title": "Existing", "state": "opened", "created_at": time.Now().UTC()},
			{"id": 102, "iid": 2, "title": "Discovered", "state": "opened", "created_at": time.Now().UTC()},
		})
	}))
	defer api.Close()

	t.Setenv("COLLECTION_SYNC_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {
			Type:      "gitlab",
			URL:       api.URL,
			TokenEnv:  "COLLECTION_SYNC_TOKEN",
			GroupPath: "platform",
		},
	}

	project := &domain.Project{
		ID: "api", Name: "API",
		GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"},
	}
	local := &domain.WorkItem{
		ID: "iss_existing", Kind: domain.KindIssue, Project: "api",
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {IID: "1"},
		},
	}

	store := NewStore(t.TempDir())
	if err := store.RecordCollectionBaseline("gitlab-main", CollectionSnapshot{
		Kind:       CollectionProject,
		LocalID:    "api",
		Title:      "API",
		RemotePath: "platform/api",
		Members: []CollectionMember{
			{Kind: domain.KindIssue, IID: "1", ProjectPath: "platform/api", Title: "Existing"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	plan, err := RemoteCollectionPlan(
		context.Background(), cfg, "gitlab-main",
		[]*domain.WorkItem{local},
		[]*domain.Project{project},
		nil,
		store,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 {
		t.Fatalf("changes=%#v", plan.Changes)
	}
	change := plan.Changes[0]
	if change.Action != CollectionImport || change.Member.IID != "2" || change.Member.ProjectPath != "platform/api" {
		t.Fatalf("change=%#v", change)
	}
	current := plan.Current[CollectionKey(CollectionProject, "api")]
	if len(current.Members) != 2 {
		t.Fatalf("current members=%#v", current.Members)
	}
	for _, member := range current.Members {
		if member.IID == "1" && member.LocalID != "iss_existing" {
			t.Fatalf("existing member lost local ID: %#v", member)
		}
	}
}

func TestRemoteCollectionPlanForSeedsUntrackedProjectFromLocalMembers(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 101, "iid": 1, "title": "Existing", "state": "opened", "created_at": time.Now().UTC()},
			{"id": 102, "iid": 2, "title": "Discovered", "state": "opened", "created_at": time.Now().UTC()},
		})
	}))
	defer api.Close()

	t.Setenv("COLLECTION_REFRESH_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {
			Type:      "gitlab",
			URL:       api.URL,
			TokenEnv:  "COLLECTION_REFRESH_TOKEN",
			GroupPath: "platform",
		},
	}
	project := &domain.Project{
		ID: "api", Name: "API",
		GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"},
	}
	local := &domain.WorkItem{
		ID: "iss_existing", Kind: domain.KindIssue, Project: "api", State: "open",
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {ID: "gid://gitlab/WorkItem/101", IID: "1"},
		},
	}
	store := NewStore(t.TempDir())
	plan, err := RemoteCollectionPlanFor(
		context.Background(), cfg, "gitlab-main", CollectionProject, "api",
		[]*domain.WorkItem{local}, []*domain.Project{project}, nil, store, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != CollectionImport || plan.Changes[0].Member.IID != "2" {
		t.Fatalf("changes=%#v", plan.Changes)
	}
	current := plan.Current[CollectionKey(CollectionProject, "api")]
	if len(current.Members) != 2 {
		t.Fatalf("current=%#v", current)
	}
	for _, member := range current.Members {
		if member.IID == "1" && member.LocalID != "iss_existing" {
			t.Fatalf("existing local ID was not retained: %#v", member)
		}
	}
	if snapshot, err := store.Load("gitlab-main"); err != nil {
		t.Fatal(err)
	} else if len(snapshot.Collections) != 0 {
		t.Fatalf("planning an untracked collection must not persist it: %#v", snapshot.Collections)
	}
}
