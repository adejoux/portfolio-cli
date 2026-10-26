package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	tpl "github.com/adejoux/portfolio-cli/internal/template"
)

type deleteFixture struct {
	svc   *Service
	repo  *markdown.Repository
	store *portfoliosync.Store
	root  string
}

func newDeleteFixture(t *testing.T) deleteFixture {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.New(cfg)
	return deleteFixture{
		svc: New(repo, markdown.NewProjectRepository(cfg), tpl.New(cfg)), repo: repo,
		store: portfoliosync.NewStore(cfg.Storage.Root), root: cfg.Storage.Root,
	}
}

func (f deleteFixture) save(t *testing.T, item *domain.WorkItem) *domain.WorkItem {
	t.Helper()
	if item.Slug == "" {
		item.Slug = item.ID
	}
	item.CreatedAt, item.UpdatedAt = time.Now().UTC(), time.Now().UTC()
	if err := f.repo.Save(item); err != nil {
		t.Fatal(err)
	}
	return item
}

func TestDeleteWorkItemMovesItToTrashAndCleansReferences(t *testing.T) {
	f := newDeleteFixture(t)
	epic := f.save(t, &domain.WorkItem{ID: "epc_1", Slug: "auth", Kind: domain.KindEpic, Title: "Auth",
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/9", IID: "9"}}})
	child := f.save(t, &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Child", Parent: "auth"})
	dependent := f.save(t, &domain.WorkItem{ID: "iss_2", Kind: domain.KindIssue, Title: "Dependent", DependsOn: []string{"epc_1", "iss_1"}})

	snapshot, err := f.store.Load("gl")
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Items[epic.ID] = portfoliosync.SnapshotItem{ID: epic.ID}
	snapshot.PendingRemoteChanges["gid://gitlab/WorkItem/9"] = time.Now()
	snapshot.Collections["epic:x"] = portfoliosync.CollectionSnapshot{Members: []portfoliosync.CollectionMember{{LocalID: epic.ID}, {LocalID: "other"}}}
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	impact, err := f.svc.WorkItemDeletionImpact(domain.KindEpic, "auth")
	if err != nil || len(impact.Children) != 1 || len(impact.Dependents) != 1 {
		t.Fatalf("impact=%+v err=%v", impact, err)
	}

	result, err := f.svc.DeleteWorkItem(domain.KindEpic, "epc_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(epic.Path); !os.IsNotExist(err) {
		t.Fatalf("the epic file should be gone: %v", err)
	}
	if !strings.HasPrefix(result.TrashPath, filepath.Join(f.root, ".portfolio", "trash")) {
		t.Fatalf("trash path = %s", result.TrashPath)
	}
	if _, err := os.Stat(result.TrashPath); err != nil {
		t.Fatalf("the file should be in the trash: %v", err)
	}
	if _, err := f.repo.Find(domain.KindEpic, "epc_1"); err == nil {
		t.Fatal("a trashed epic must not be listed")
	}

	reloadedChild, _ := f.repo.Find(domain.KindIssue, child.ID)
	if reloadedChild.Parent != "" {
		t.Fatalf("child parent = %q", reloadedChild.Parent)
	}
	reloadedDependent, _ := f.repo.Find(domain.KindIssue, dependent.ID)
	if !slices.Equal(reloadedDependent.DependsOn, []string{"iss_1"}) {
		t.Fatalf("depends_on = %v", reloadedDependent.DependsOn)
	}

	snapshot, _ = f.store.Load("gl")
	if _, ok := snapshot.Items[epic.ID]; ok || len(snapshot.PendingRemoteChanges) != 0 {
		t.Fatalf("sync state not forgotten: %+v", snapshot)
	}
	if members := snapshot.Collections["epic:x"].Members; len(members) != 1 || members[0].LocalID != "other" {
		t.Fatalf("collection members = %+v", members)
	}
}

func TestUnlinkWorkItemRemovesTheRemoteMapping(t *testing.T) {
	f := newDeleteFixture(t)
	issue := f.save(t, &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue",
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/1"}, "other": {ID: "x"}}})
	snapshot, _ := f.store.Load("gl")
	snapshot.Items[issue.ID] = portfoliosync.SnapshotItem{ID: issue.ID}
	if err := f.store.Save(snapshot); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.UnlinkWorkItem(domain.KindIssue, issue.ID, "gl"); err != nil {
		t.Fatal(err)
	}
	reloaded, _ := f.repo.Find(domain.KindIssue, issue.ID)
	if _, linked := reloaded.Remotes["gl"]; linked || reloaded.Remotes["other"].ID != "x" {
		t.Fatalf("remotes = %+v", reloaded.Remotes)
	}
	snapshot, _ = f.store.Load("gl")
	if _, ok := snapshot.Items[issue.ID]; ok {
		t.Fatal("the baseline must be forgotten")
	}
	if _, err := f.svc.UnlinkWorkItem(domain.KindIssue, issue.ID, "gl"); err == nil {
		t.Fatal("unlinking twice should fail")
	}
}
