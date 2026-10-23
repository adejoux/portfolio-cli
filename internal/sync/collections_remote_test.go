package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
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

func TestMilestoneRefreshDiscoversClosedIssueInUnmappedProject(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/milestones"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 17, "iid": 3, "title": "Release"}})
		case strings.HasSuffix(r.URL.Path, "/issues"):
			if r.URL.Query().Get("state") != "all" {
				t.Errorf("milestone issue state = %q", r.URL.Query().Get("state"))
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"id": 101, "iid": 42, "title": "Completed work", "state": "closed",
				"created_at": time.Now().UTC(),
				"references": map[string]string{"full": "platform/new-api#42"},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	t.Setenv("MILESTONE_REFRESH_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: api.URL, TokenEnv: "MILESTONE_REFRESH_TOKEN", GroupPath: "platform",
	}}
	milestone := &domain.Milestone{ID: "mil_1", Title: "Release", Remotes: map[string]domain.RemoteRef{
		"gitlab-main": {ID: "17", IID: "3"},
	}}
	store := NewStore(t.TempDir())
	// Older baselines had IncludeClosed=false; a refresh must recover them.
	if err := store.RecordCollectionBaseline("gitlab-main", CollectionSnapshot{
		Kind: CollectionMilestone, LocalID: milestone.ID, RemoteID: "17",
	}); err != nil {
		t.Fatal(err)
	}
	plan, err := RemoteCollectionPlanFor(context.Background(), cfg, "gitlab-main",
		CollectionMilestone, milestone.ID, nil, nil, []*domain.Milestone{milestone}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || plan.Changes[0].Action != CollectionImport ||
		plan.Changes[0].Member.IID != "42" ||
		plan.Changes[0].Member.ProjectPath != "platform/new-api" {
		t.Fatalf("closed issue from unmapped project should be importable: %#v", plan.Changes)
	}
	if !plan.Current[CollectionKey(CollectionMilestone, milestone.ID)].IncludeClosed {
		t.Fatal("milestone refresh did not include completed issues")
	}
}

func TestRemoteCollectionPlanTreatsDeletedMilestoneAsMissingWithoutDirectRead(t *testing.T) {
	listed := false
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "secret" {
			http.Error(w, "missing token", http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "/milestones/17") {
			http.Error(w, "deleted milestone must not be read directly", http.StatusTeapot)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/milestones") {
			listed = true
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{})
			return
		}
		http.NotFound(w, r)
	}))
	defer api.Close()

	t.Setenv("DELETED_MILESTONE_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: api.URL, TokenEnv: "DELETED_MILESTONE_TOKEN", GroupPath: "platform",
	}}
	milestone := &domain.Milestone{ID: "mil_1", Title: "Release", Remotes: map[string]domain.RemoteRef{
		"gitlab-main": {ID: "17", IID: "3"},
	}}
	key := CollectionKey(CollectionMilestone, milestone.ID)
	tracked := CollectionSnapshot{
		Key: key, Kind: CollectionMilestone, LocalID: milestone.ID, RemoteID: "17", Title: milestone.Title,
		Members: []CollectionMember{{Kind: domain.KindIssue, IID: "42", ProjectPath: "platform/api"}},
	}

	plan, err := RemoteCollectionPlanWithCollections(
		context.Background(), cfg, "gitlab-main", nil, nil, []*domain.Milestone{milestone},
		map[string]CollectionSnapshot{key: tracked},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !listed {
		t.Fatal("group milestones were not listed")
	}
	if len(plan.Changes) != 0 || len(plan.Removed) != 0 {
		t.Fatalf("deleted remote milestone should be left to milestone reconciliation: %#v", plan)
	}
	if current, ok := plan.Current[key]; !ok || current.RemoteID != "17" || len(current.Members) != 1 {
		t.Fatalf("collection baseline should be retained until deletion is reconciled: %#v", plan.Current)
	}
}

func TestRemoteCollectionPlanRemovesMilestoneCollectionAfterLocalDeletion(t *testing.T) {
	t.Setenv("UNUSED_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: "https://gitlab.example.com", TokenEnv: "UNUSED_TOKEN", GroupPath: "platform",
	}}
	key := CollectionKey(CollectionMilestone, "mil_1")
	tracked := CollectionSnapshot{Key: key, Kind: CollectionMilestone, LocalID: "mil_1", RemoteID: "17"}

	plan, err := RemoteCollectionPlanWithCollections(
		context.Background(), cfg, "gitlab-main", nil, nil, nil,
		map[string]CollectionSnapshot{key: tracked},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Removed) != 1 || plan.Removed[0] != key {
		t.Fatalf("removed collections=%#v", plan.Removed)
	}

	store := NewStore(t.TempDir())
	if err := store.RecordCollectionBaseline("gitlab-main", tracked); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordCollectionPlan("gitlab-main", plan); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := snapshot.Collections[key]; exists {
		t.Fatalf("obsolete milestone collection was retained: %#v", snapshot.Collections)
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
