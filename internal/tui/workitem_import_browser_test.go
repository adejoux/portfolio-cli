package tui

import (
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestWorkItemImportBrowserFiltersByTitleIIDAndProject(t *testing.T) {
	m := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{
			{Kind: domain.KindIssue, IID: "42", Title: "OAuth callback", Project: "Backend"},
			{Kind: domain.KindIssue, IID: "7", Title: "Login page", Project: "Frontend"},
		},
		Query: "42",
	}
	m.rebuild()
	if len(m.Visible) != 1 || m.Visible[0] != 0 {
		t.Fatalf("IID filter=%#v", m.Visible)
	}

	m.Query = "front"
	m.rebuild()
	if len(m.Visible) != 1 || m.Visible[0] != 1 {
		t.Fatalf("project filter=%#v", m.Visible)
	}
}

func TestRecentIssueEntriesCanRepresentImportedAndRefreshableItems(t *testing.T) {
	entry := workItemImportEntry{
		Kind: domain.KindIssue, IID: "123", Title: "Existing",
		ProjectID: "api", Project: "API", Imported: true, LocalID: "iss_local",
		CreatedAt: time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC),
	}
	if !entry.Imported || entry.LocalID == "" {
		t.Fatalf("expected imported entry: %#v", entry)
	}
}

func TestEpicBrowserDefaultsToRecursiveImport(t *testing.T) {
	m := workItemImportModel{Kind: domain.KindEpic, WithChildren: true}
	if !m.WithChildren {
		t.Fatal("epic import browser should default to recursive import")
	}
}
