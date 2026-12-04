package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
)

type cannedGenerator struct{ calls int }

func (g *cannedGenerator) Generate(context.Context, llm.GenerateRequest) (string, error) {
	g.calls++
	return `{"summary":"Q1 done.","sections":[{"title":"Other changes","items":[{"text":"Other work.","refs":["iss_2"]}]}],"comingNext":"More."}`, nil
}

func TestReleaseNotesDialog(t *testing.T) {
	m, repo := deleteTestModel(t)
	m.cfg.Remotes = map[string]config.Remote{"gl": {Type: "gitlab"}}
	milestones := markdown.NewMilestoneRepository(m.cfg)
	now := time.Now().UTC()
	milestone := &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "active", CreatedAt: now, UpdatedAt: now}
	if err := milestones.Save(milestone); err != nil {
		t.Fatal(err)
	}
	other := m.issues[1]
	other.Milestone, other.State = "q1", "closed"
	if err := repo.Save(other); err != nil {
		t.Fatal(err)
	}
	gen := &cannedGenerator{}
	m.llm, m.llmStatus = gen, llm.Status{Available: true}
	m.milestones = []*domain.Milestone{milestone}
	m.page = PageMilestones
	m.rebuildRows()
	selectRow(t, &m, "mil_1")

	m, _ = pressKey(t, m, "R")
	d := m.releaseNotes
	if d == nil || d.Delivered != 1 || d.NotDelivered != 0 {
		t.Fatalf("dialog=%+v", d)
	}
	screen := ansi.Strip(m.renderReleaseNotesDialog(100, 30))
	if !strings.Contains(screen, "Release notes · Q1") || !strings.Contains(screen, "Generate") || strings.Contains(screen, "Publish") {
		t.Fatalf("screen:\n%s", screen)
	}

	m, cmd := pressKey(t, m, "g")
	if cmd == nil || m.releaseNotes.Running == "" {
		t.Fatal("g should start writing")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	if m.err != nil || gen.calls != 1 || !m.releaseNotes.Exists[releasenotes.AudienceCustomers] {
		t.Fatalf("err=%v calls=%d dialog=%+v", m.err, gen.calls, m.releaseNotes)
	}

	m, cmd = pressKey(t, m, "g")
	if cmd != nil || !m.releaseNotes.ConfirmReplace {
		t.Fatal("g must ask before replacing existing files")
	}
	if screen := ansi.Strip(m.renderReleaseNotesDialog(100, 30)); !strings.Contains(screen, "Press G to replace") {
		t.Fatalf("screen:\n%s", screen)
	}

	m, cmd = pressKey(t, m, "p")
	if cmd == nil {
		t.Fatal("p should publish")
	}
	next, _ = m.Update(cmd())
	m = next.(Model)
	if m.err != nil || !strings.Contains(m.status, "Published") {
		t.Fatalf("err=%v status=%q", m.err, m.status)
	}
	saved, _ := milestones.Find("q1")
	if !strings.Contains(saved.Description, "Other work.") {
		t.Fatalf("description=%q", saved.Description)
	}
	if _, err := os.Stat(releasenotes.Path(m.cfg, milestone, releasenotes.AudienceInternal)); err != nil {
		t.Fatal(err)
	}
	m, _ = pressKey(t, m, "q")
	if m.releaseNotes != nil {
		t.Fatal("q closes the dialog")
	}
}
