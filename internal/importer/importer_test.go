package importer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
)

func TestImportCreatesHierarchyAndRemoteMappings(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	repo := markdown.New(cfg)
	imp := New(repo)

	doc := Document{
		Version: 1,
		Epics: []ExternalItem{
			{ID: "200", Title: "Child epic", ParentID: "100"},
			{ID: "100", Title: "Root epic", URL: "https://gitlab/epics/100"},
		},
		Issues: []ExternalItem{{ID: "300", Title: "Imported issue", ParentID: "200", Description: "Body"}},
	}
	results, err := imp.Import(doc, Options{Remote: "gitlab-main", DefaultProject: "platform-api"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 3 {
		t.Fatalf("got %d results", len(results))
	}

	epics, err := repo.List(domain.KindEpic)
	if err != nil {
		t.Fatal(err)
	}
	issues, err := repo.List(domain.KindIssue)
	if err != nil {
		t.Fatal(err)
	}
	if len(epics) != 2 || len(issues) != 1 {
		t.Fatalf("epics=%d issues=%d", len(epics), len(issues))
	}

	ids := map[string]string{}
	for _, epic := range epics {
		ids[epic.Remotes["gitlab-main"].ID] = epic.ID
	}
	if child, _ := repo.Find(domain.KindEpic, ids["200"]); child.Parent != ids["100"] {
		t.Fatalf("child parent=%q want %q", child.Parent, ids["100"])
	}
	if issues[0].Parent != ids["200"] {
		t.Fatalf("issue parent=%q", issues[0].Parent)
	}
	if issues[0].Project != "platform-api" {
		t.Fatalf("project=%q", issues[0].Project)
	}
}

func TestImportSkipsThenUpdatesExistingRemoteItem(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	repo := markdown.New(cfg)
	imp := New(repo)
	first := Document{Version: 1, Issues: []ExternalItem{{ID: "1", Title: "Before", Project: "platform-api"}}}
	if _, err := imp.Import(first, Options{Remote: "gitlab"}); err != nil {
		t.Fatal(err)
	}

	second := Document{Version: 1, Issues: []ExternalItem{{ID: "1", Title: "After", Project: "platform-api"}}}
	results, err := imp.Import(second, Options{Remote: "gitlab"})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Action != ActionSkip {
		t.Fatalf("action=%s", results[0].Action)
	}
	results, err = imp.Import(second, Options{Remote: "gitlab", Update: true})
	if err != nil {
		t.Fatal(err)
	}
	if results[0].Action != ActionUpdate {
		t.Fatalf("action=%s", results[0].Action)
	}
	items, _ := repo.List(domain.KindIssue)
	if items[0].Title != "After" {
		t.Fatalf("title=%q", items[0].Title)
	}
}

func TestLoadYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "import.yaml")
	if err := os.WriteFile(path, []byte("version: 1\nepics:\n  - id: '1'\n    title: Roadmap\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Epics) != 1 || doc.Epics[0].Title != "Roadmap" {
		t.Fatalf("unexpected doc: %#v", doc)
	}
}
