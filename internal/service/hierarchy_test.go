package service

import (
	"os"
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	tpl "github.com/adejoux/portfolio-cli/internal/template"
)

func newHierarchyService(t *testing.T) *Service {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Templates.IssueDefault, cfg.Templates.EpicDefault = "", ""
	return New(markdown.New(cfg), markdown.NewProjectRepository(cfg), tpl.New(cfg))
}

func createEpic(t *testing.T, svc *Service, title, parent string) *domain.WorkItem {
	t.Helper()
	epic, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: title, Parent: parent})
	if err != nil {
		t.Fatal(err)
	}
	return epic
}

func TestCreateKeepsItemsWithTheSameTitle(t *testing.T) {
	svc := newHierarchyService(t)
	first := createEpic(t, svc, "Roadmap", "")
	second := createEpic(t, svc, "roadmap!", "")

	if first.Slug != "roadmap" {
		t.Fatalf("first slug = %q", first.Slug)
	}
	if second.Slug == first.Slug || !strings.HasPrefix(second.Slug, "roadmap-") {
		t.Fatalf("second slug = %q", second.Slug)
	}
	epics, err := svc.List(domain.KindEpic)
	if err != nil {
		t.Fatal(err)
	}
	if len(epics) != 2 {
		t.Fatalf("%d epics on disk, want 2", len(epics))
	}
}

func TestSaveRefusesToReplaceAnotherItem(t *testing.T) {
	svc := newHierarchyService(t)
	first := createEpic(t, svc, "Roadmap", "")
	before, err := os.ReadFile(first.Path)
	if err != nil {
		t.Fatal(err)
	}
	other := *first
	other.ID = "epc_other"
	if err := svc.repo.Save(&other); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected an already exists error, got %v", err)
	}
	if after, err := os.ReadFile(first.Path); err != nil || string(after) != string(before) {
		t.Fatalf("the first item changed: %v", err)
	}
	if err := svc.repo.Save(first); err != nil {
		t.Fatalf("saving the same item again: %v", err)
	}
}

func TestCreateResolvesParent(t *testing.T) {
	svc := newHierarchyService(t)
	parent := createEpic(t, svc, "Roadmap", "")
	for _, ref := range []string{parent.ID, parent.Slug, "ROADMAP"} {
		if child := createEpic(t, svc, "Child of "+ref, ref); child.Parent != parent.ID {
			t.Errorf("parent %q stored as %q, want %q", ref, child.Parent, parent.ID)
		}
	}
	if _, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: "Orphan", Parent: "missing"}); err == nil {
		t.Fatal("expected an unknown parent error")
	}
	if _, err := svc.repo.Find(domain.KindEpic, "orphan"); err == nil {
		t.Fatal("the epic was written despite its unknown parent")
	}
}

func TestUpdateRejectsInvalidParent(t *testing.T) {
	svc := newHierarchyService(t)
	top := createEpic(t, svc, "Top", "")
	middle := createEpic(t, svc, "Middle", top.ID)
	leaf := createEpic(t, svc, "Leaf", middle.ID)

	title := "Renamed"
	for _, parent := range []string{top.ID, middle.ID, leaf.ID, "missing"} {
		if _, err := svc.UpdateWorkItem(domain.KindEpic, top.ID, UpdateWorkItemInput{Title: &title, Parent: &parent}); err == nil {
			t.Errorf("parent %q was accepted", parent)
		}
	}
	if current, err := svc.repo.Find(domain.KindEpic, top.ID); err != nil || current.Title != "Top" || current.Parent != "" {
		t.Fatalf("a rejected update changed the epic: %+v, %v", current, err)
	}
	if moved, err := svc.UpdateWorkItem(domain.KindEpic, leaf.ID, UpdateWorkItemInput{Parent: &top.Slug}); err != nil || moved.Parent != top.ID {
		t.Fatalf("valid move: %+v, %v", moved, err)
	}
}

// Forms send every field back. A parent that is already broken must not
// prevent other changes.
func TestUpdateKeepsUnchangedBrokenParent(t *testing.T) {
	svc := newHierarchyService(t)
	epic := createEpic(t, svc, "Epic", "")
	epic.Parent = "gone"
	if err := svc.repo.Save(epic); err != nil {
		t.Fatal(err)
	}
	description := "New text"
	if _, err := svc.UpdateWorkItem(domain.KindEpic, epic.ID, UpdateWorkItemInput{Parent: &epic.Parent, Description: &description}); err != nil {
		t.Fatal(err)
	}
}

func TestCheckParents(t *testing.T) {
	epic := func(id, parent string) *domain.WorkItem {
		return &domain.WorkItem{ID: id, Slug: "slug-" + id, Title: "Title " + id, Kind: domain.KindEpic, Parent: parent}
	}
	issue := &domain.WorkItem{ID: "i", Kind: domain.KindIssue, Parent: "a"}
	for name, c := range map[string]struct {
		epics []*domain.WorkItem
		want  string
	}{
		"valid":   {[]*domain.WorkItem{epic("a", ""), epic("b", "slug-a"), epic("c", "title b")}, ""},
		"unknown": {[]*domain.WorkItem{epic("a", "gone")}, "unknown parent"},
		"self":    {[]*domain.WorkItem{epic("a", "a")}, "cycle"},
		"cycle":   {[]*domain.WorkItem{epic("a", "b"), epic("b", "a")}, "cycle"},
		"issue":   {[]*domain.WorkItem{epic("b", "")}, "unknown parent"},
	} {
		err := CheckParents(c.epics, []*domain.WorkItem{issue})
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}
