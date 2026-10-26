package tui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/template"
)

func deleteTestModel(t *testing.T) (Model, *markdown.Repository) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	repo := markdown.New(cfg)
	now := time.Now().UTC()
	epic := &domain.WorkItem{ID: "epc_1", Slug: "auth", Kind: domain.KindEpic, Title: "Auth", State: "open", CreatedAt: now, UpdatedAt: now,
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/9", Reference: "&9", URL: "https://gitlab.example/groups/acme/-/epics/9"}}}
	gone := &domain.WorkItem{ID: "iss_1", Slug: "gone", Kind: domain.KindIssue, Title: "Gone issue", State: "open", Parent: "auth", CreatedAt: now, UpdatedAt: now,
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/1", Reference: "#1"}}}
	other := &domain.WorkItem{ID: "iss_2", Slug: "other", Kind: domain.KindIssue, Title: "Other", State: "open", Parent: "auth", DependsOn: []string{"iss_1"}, CreatedAt: now, UpdatedAt: now}
	for _, item := range []*domain.WorkItem{epic, gone, other} {
		if err := repo.Save(item); err != nil {
			t.Fatal(err)
		}
	}
	m := testListModel(nil)
	m.cfg, m.remote = cfg, "gl"
	m.itemService = service.New(repo, markdown.NewProjectRepository(cfg), template.New(cfg))
	m.epics, m.issues = []*domain.WorkItem{epic}, []*domain.WorkItem{gone, other}
	m.page = PageSync
	m.syncChanges = []portfoliosync.Change{
		{ID: "epc_1", Kind: domain.KindEpic, Title: "Auth", Action: portfoliosync.ActionBlocked, Fields: []string{portfoliosync.FieldRemoteMissing}},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "Gone issue", Action: portfoliosync.ActionBlocked, Fields: []string{portfoliosync.FieldRemoteMissing}},
		{ID: "iss_2", Kind: domain.KindIssue, Title: "Other", Action: portfoliosync.ActionUpdate, Fields: []string{"title"}},
	}
	m.rebuildRows()
	return m, repo
}

func pressKey(t *testing.T, m Model, text string) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.handleKey(tea.KeyPressMsg{Code: rune(text[0]), Text: text})
	return next.(Model), cmd
}

func selectRow(t *testing.T, m *Model, id string) {
	t.Helper()
	for i, r := range m.rows {
		if r.ID == id {
			m.cursor = i
			return
		}
	}
	t.Fatalf("no row %s in %+v", id, m.rows)
}

func TestMissingItemDialogOffersDeleteUnlinkAndAll(t *testing.T) {
	m, _ := deleteTestModel(t)
	selectRow(t, &m, "iss_2")
	m, _ = pressKey(t, m, "X")
	if m.deleteDialog != nil {
		t.Fatal("X only applies to rows whose GitLab item is missing")
	}

	selectRow(t, &m, "iss_1")
	m, _ = pressKey(t, m, "X")
	d := m.deleteDialog
	if d == nil || !d.Missing || len(d.Targets) != 1 || len(d.AllMissing) != 2 {
		t.Fatalf("dialog=%+v", d)
	}
	if len(d.Dependents) != 1 || d.Dependents[0].ID != "iss_2" {
		t.Fatalf("dependents=%+v", d.Dependents)
	}
	screen := ansi.Strip(m.renderDeleteDialog(100, 30))
	for _, want := range []string{"GitLab item missing", "Gone issue", "(#1)", "Delete locally", "Unlink", "Open in GitLab", "All 2 missing", "1 item loses a dependency"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q:\n%s", want, screen)
		}
	}

	m, _ = pressKey(t, m, "a")
	if len(m.deleteDialog.Targets) != 2 {
		t.Fatal("a should extend the dialog to every missing item")
	}
	// With the epic deleted too, its other child loses its parent.
	if len(m.deleteDialog.Children) != 1 || m.deleteDialog.Children[0].ID != "iss_2" {
		t.Fatalf("children=%+v", m.deleteDialog.Children)
	}
	m, _ = pressKey(t, m, "a")
	if len(m.deleteDialog.Targets) != 1 {
		t.Fatal("a again should go back to the selected item")
	}
	if _, cmd := m.handleDeleteDialogKey(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil {
		t.Fatal("enter must not pick between delete and unlink")
	}
	m, _ = pressKey(t, m, "q")
	if m.deleteDialog != nil {
		t.Fatal("q should cancel")
	}
}

func TestMissingItemDeletion(t *testing.T) {
	m, repo := deleteTestModel(t)
	selectRow(t, &m, "iss_1")
	m, _ = pressKey(t, m, "X")
	m, cmd := pressKey(t, m, "d")
	if cmd == nil || !m.busy {
		t.Fatal("d should start the deletion")
	}
	result := cmd().(deleteResultMsg)
	if result.err != nil || len(result.deleted) != 1 {
		t.Fatalf("result=%+v", result)
	}
	next, loadCmd := m.Update(result)
	m = next.(Model)
	if m.deleteDialog != nil || m.busy || loadCmd == nil {
		t.Fatal("the dialog should close and the portfolio reload")
	}
	for _, change := range m.syncChanges {
		if change.ID == "iss_1" {
			t.Fatal("the deleted item should leave the sync plan")
		}
	}
	if _, err := repo.Find(domain.KindIssue, "iss_1"); err == nil {
		t.Fatal("the issue should be deleted")
	}
	if other, _ := repo.Find(domain.KindIssue, "iss_2"); len(other.DependsOn) != 0 {
		t.Fatalf("depends_on=%v", other.DependsOn)
	}
	if !strings.Contains(m.status, ".portfolio/trash") {
		t.Fatalf("status=%q", m.status)
	}
}

func TestMissingItemUnlink(t *testing.T) {
	m, repo := deleteTestModel(t)
	selectRow(t, &m, "iss_1")
	m, _ = pressKey(t, m, "X")
	m, cmd := pressKey(t, m, "u")
	next, _ := m.Update(cmd())
	m = next.(Model)
	issue, err := repo.Find(domain.KindIssue, "iss_1")
	if err != nil {
		t.Fatal(err)
	}
	if _, linked := issue.Remotes["gl"]; linked {
		t.Fatal("the issue should be unlinked")
	}
	if !m.syncReplanAfterLoad || !strings.Contains(m.status, "Unlinked 1 item") {
		t.Fatalf("replan=%v status=%q", m.syncReplanAfterLoad, m.status)
	}
	if _, err := os.Stat(issue.Path); err != nil {
		t.Fatal("unlinking keeps the file")
	}
}

func TestDeleteFromIssuesPage(t *testing.T) {
	m, repo := deleteTestModel(t)
	m.page = PageIssues
	m.rebuildRows()
	selectRow(t, &m, "iss_2")
	m, _ = pressKey(t, m, "D")
	if m.deleteDialog == nil || m.deleteDialog.Missing {
		t.Fatalf("dialog=%+v", m.deleteDialog)
	}
	screen := ansi.Strip(m.renderDeleteDialog(100, 30))
	if strings.Contains(screen, "Unlink") || !strings.Contains(screen, "Delete local item") {
		t.Fatalf("a plain deletion offers no unlink:\n%s", screen)
	}
	m, cmd := m.handleDeleteDialogKeyEnter()
	next, _ := m.Update(cmd())
	if _, err := repo.Find(domain.KindIssue, "iss_2"); err == nil {
		t.Fatal("the issue should be deleted")
	}
	if next.(Model).err != nil {
		t.Fatal(next.(Model).err)
	}
}

func TestDeleteWarnsAboutLinkedItems(t *testing.T) {
	m, _ := deleteTestModel(t)
	m.page = PageEpics
	m.rebuildRows()
	selectRow(t, &m, "epc_1")
	m, _ = pressKey(t, m, "D")
	screen := ansi.Strip(m.renderDeleteDialog(100, 30))
	for _, want := range []string{"GitLab item is kept", "2 items lose their parent (pushed to GitLab on the next sync)"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q:\n%s", want, screen)
		}
	}
}

func (m Model) handleDeleteDialogKeyEnter() (Model, tea.Cmd) {
	next, cmd := m.handleDeleteDialogKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	return next.(Model), cmd
}
