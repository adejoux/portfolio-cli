package search

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestRebuildAndSearch(t *testing.T) {
	root := t.TempDir()
	index := New(root)
	items := []*domain.WorkItem{
		{
			ID: "epc_1", Slug: "platform-roadmap", Kind: domain.KindEpic,
			Title: "Platform roadmap", State: "open", Group: "platform",
			Description: "Modernize the internal developer platform.",
			Labels:      []string{"strategy", "platform"},
			Path:        filepath.Join(root, "portfolio/epics/platform-roadmap.md"),
		},
		{
			ID: "iss_1", Slug: "schematics-provider", Kind: domain.KindIssue,
			Title: "Implement Schematics provider", State: "open", Project: "platform/api",
			Description: "Create the Terraform provider integration for IBM Schematics.",
			Labels:      []string{"terraform", "backend"}, Assignees: []string{"alain"},
			Path: filepath.Join(root, "portfolio/issues/schematics-provider.md"),
		},
	}
	if err := index.Rebuild(context.Background(), items); err != nil {
		t.Fatal(err)
	}

	results, err := index.Search(context.Background(), "Schematics", Filters{})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != "iss_1" {
		t.Fatalf("unexpected results: %#v", results)
	}

	results, err = index.Search(context.Background(), "platform", Filters{Kind: domain.KindEpic})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != "epc_1" {
		t.Fatalf("unexpected filtered results: %#v", results)
	}
}

func TestLiteralQuery(t *testing.T) {
	got := LiteralQuery(`terraform provider`)
	want := `"terraform" AND "provider"`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
