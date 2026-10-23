package sync

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestRemoteMilestonePlanDetectsDeletionDuringIncrementalPlan(t *testing.T) {
	server := emptyMilestoneServer(t)
	defer server.Close()

	t.Setenv("MILESTONE_DELETION_TOKEN", "secret")
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: server.URL, TokenEnv: "MILESTONE_DELETION_TOKEN", GroupPath: "platform",
	}}
	milestone := deletionTestMilestone()
	store := NewStore(cfg.Storage.Root)
	if err := store.Save(Snapshot{Remote: "gitlab-main", Items: map[string]SnapshotItem{
		milestone.ID: {ID: milestone.ID, Kind: domain.KindMilestone, Checksum: ChecksumMilestone(milestone), RemoteID: "42"},
	}}); err != nil {
		t.Fatal(err)
	}

	changes, err := RemoteMilestonePlanWithOptions(context.Background(), cfg, "gitlab-main", []*domain.Milestone{milestone}, store, false, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Action != ActionPull {
		t.Fatalf("changes = %#v", changes)
	}
	if len(changes[0].Fields) != 1 || changes[0].Fields[0] != "remote deletion" {
		t.Fatalf("fields = %#v", changes[0].Fields)
	}
}

func TestApplyTargetedItemCanAcceptRemoteMilestoneDeletion(t *testing.T) {
	server := emptyMilestoneServer(t)
	defer server.Close()
	client, err := gitlabremote.NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	itemRepo := markdown.New(cfg)
	milestoneRepo := markdown.NewMilestoneRepository(cfg)
	store := NewStore(cfg.Storage.Root)
	milestone := deletionTestMilestone()
	issue := &domain.WorkItem{
		ID: "issue-1", Slug: "issue-1", Kind: domain.KindIssue, Title: "Issue", State: "open", Milestone: milestone.ID,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := milestoneRepo.Save(milestone); err != nil {
		t.Fatal(err)
	}
	if err := itemRepo.Save(issue); err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{Remote: "gitlab-main", Items: map[string]SnapshotItem{
		milestone.ID: {ID: milestone.ID, Kind: domain.KindMilestone, Checksum: ChecksumMilestone(milestone), RemoteID: "42"},
		issue.ID:     {ID: issue.ID, Kind: issue.Kind, Checksum: Checksum(issue)},
	}}
	if err := store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	result, byRef, err := applyMilestones(context.Background(), client, itemRepo, []*domain.WorkItem{issue}, milestoneRepo, store, "gitlab-main", "platform", &snapshot, ApplyOptions{
		ItemIDs: []string{issue.ID}, ConflictPolicy: ConflictFail,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Pulled != 1 || result.Blocked != 0 {
		t.Fatalf("result = %#v", result)
	}
	if issue.Milestone != "" {
		t.Fatalf("issue milestone = %q", issue.Milestone)
	}
	if resolveMilestoneRef(byRef, milestone.ID) != nil {
		t.Fatalf("deleted milestone remains indexed: %#v", byRef)
	}
	remaining, err := milestoneRepo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("remaining milestones = %#v", remaining)
	}
	reloaded, err := itemRepo.Find(domain.KindIssue, issue.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Milestone != "" {
		t.Fatalf("persisted issue milestone = %q", reloaded.Milestone)
	}
	saved, err := store.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := saved.Items[milestone.ID]; exists {
		t.Fatalf("deleted milestone remains in snapshot: %#v", saved.Items[milestone.ID])
	}
}

func TestRemoteMilestoneDeletionConflictsWhenLocalMilestoneChanged(t *testing.T) {
	server := emptyMilestoneServer(t)
	defer server.Close()

	t.Setenv("MILESTONE_DELETION_CONFLICT_TOKEN", "secret")
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {
		Type: "gitlab", URL: server.URL, TokenEnv: "MILESTONE_DELETION_CONFLICT_TOKEN", GroupPath: "platform",
	}}
	milestone := deletionTestMilestone()
	store := NewStore(cfg.Storage.Root)
	baseline := *milestone
	baseline.Title = "Previous release title"
	if err := store.Save(Snapshot{Remote: "gitlab-main", Items: map[string]SnapshotItem{
		milestone.ID: {ID: milestone.ID, Kind: domain.KindMilestone, Checksum: ChecksumMilestone(&baseline), RemoteID: "42"},
	}}); err != nil {
		t.Fatal(err)
	}

	changes, err := RemoteMilestonePlanWithOptions(context.Background(), cfg, "gitlab-main", []*domain.Milestone{milestone}, store, false, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Action != ActionConflict {
		t.Fatalf("changes = %#v", changes)
	}
}

func emptyMilestoneServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("[]"))
	}))
}

func deletionTestMilestone() *domain.Milestone {
	now := time.Now().UTC()
	return &domain.Milestone{
		ID: "milestone-1", Slug: "milestone-1", Title: "Release", State: "active", CreatedAt: now, UpdatedAt: now,
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "42", IID: "7", Reference: "%7"}},
	}
}
