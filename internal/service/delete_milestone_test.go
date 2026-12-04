package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	tpl "github.com/adejoux/portfolio-cli/internal/template"
)

func newMilestoneDeleteFixture(t *testing.T) (deleteFixture, *markdown.MilestoneRepository) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.New(cfg)
	milestones := markdown.NewMilestoneRepository(cfg)
	return deleteFixture{
		svc: New(repo, markdown.NewProjectRepository(cfg), tpl.New(cfg), milestones), repo: repo,
		store: portfoliosync.NewStore(cfg.Storage.Root), root: cfg.Storage.Root,
	}, milestones
}

func saveMilestone(t *testing.T, repo *markdown.MilestoneRepository, m *domain.Milestone) *domain.Milestone {
	t.Helper()
	m.CreatedAt, m.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	if err := repo.Save(m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestDeleteMilestoneAndDetach(t *testing.T) {
	f, milestones := newMilestoneDeleteFixture(t)
	milestone := saveMilestone(t, milestones, &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "active",
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/Milestone/4"}}})
	byID := f.save(t, &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "By ID", Milestone: "mil_1"})
	f.save(t, &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic, Title: "By title", Milestone: "q1"})
	f.save(t, &domain.WorkItem{ID: "iss_2", Kind: domain.KindIssue, Title: "Other", Milestone: "Q2"})

	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Items[milestone.ID] = portfoliosync.SnapshotItem{ID: milestone.ID, Kind: domain.KindMilestone}
	snapshot.Items[byID.ID] = portfoliosync.SnapshotItem{ID: byID.ID}
	snapshot.Collections = map[string]portfoliosync.CollectionSnapshot{
		portfoliosync.CollectionKey(portfoliosync.CollectionMilestone, milestone.ID): {Kind: portfoliosync.CollectionMilestone, LocalID: milestone.ID},
	}
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.DeleteMilestone("mil_1"); err == nil || !strings.Contains(err.Error(), "in use by 2") {
		t.Fatalf("DeleteMilestone should refuse a milestone in use, got %v", err)
	}

	result, err := f.svc.DeleteMilestoneAndDetach("q1")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 2 {
		t.Fatalf("items=%+v", result.Items)
	}
	if _, err := os.Stat(result.TrashPath); err != nil {
		t.Fatalf("trash file: %v", err)
	}
	if !strings.HasPrefix(result.TrashPath, filepath.Join(f.root, TrashDir)) {
		t.Fatalf("trash path %s", result.TrashPath)
	}
	if _, err := milestones.Find("mil_1"); err == nil {
		t.Fatal("the milestone should be gone")
	}
	for _, id := range []string{"iss_1", "epc_1"} {
		kind := domain.KindIssue
		if id == "epc_1" {
			kind = domain.KindEpic
		}
		item, err := f.repo.Find(kind, id)
		if err != nil {
			t.Fatal(err)
		}
		if item.Milestone != "" {
			t.Fatalf("%s still has milestone %q", id, item.Milestone)
		}
	}
	if other, _ := f.repo.Find(domain.KindIssue, "iss_2"); other.Milestone != "Q2" {
		t.Fatalf("unrelated item changed: %q", other.Milestone)
	}

	after, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := after.Items[milestone.ID]; ok {
		t.Fatal("the milestone baseline should be forgotten")
	}
	if _, ok := after.Items[byID.ID]; !ok {
		t.Fatal("work item baselines must be kept")
	}
	if len(after.Collections) != 0 {
		t.Fatalf("collections=%+v", after.Collections)
	}
}

func TestDeleteUnusedMilestoneMovesItToTrash(t *testing.T) {
	f, milestones := newMilestoneDeleteFixture(t)
	saveMilestone(t, milestones, &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "active"})
	deleted, err := f.svc.DeleteMilestone("mil_1")
	if err != nil {
		t.Fatal(err)
	}
	if deleted.ID != "mil_1" {
		t.Fatalf("deleted=%+v", deleted)
	}
	entries, err := os.ReadDir(filepath.Join(f.root, TrashDir))
	if err != nil || len(entries) != 1 {
		t.Fatalf("trash entries=%v err=%v", entries, err)
	}
}
