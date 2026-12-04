package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/portfolio-cli/internal/template"
)

func TestDeleteMilestoneFromMilestonesPage(t *testing.T) {
	m, repo := deleteTestModel(t)
	milestones := markdown.NewMilestoneRepository(m.cfg)
	m.itemService = service.New(repo, markdown.NewProjectRepository(m.cfg), template.New(m.cfg), milestones)
	now := time.Now().UTC()
	milestone := &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "active", CreatedAt: now, UpdatedAt: now,
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/Milestone/4", Reference: "%4"}}}
	if err := milestones.Save(milestone); err != nil {
		t.Fatal(err)
	}
	issue := m.issues[0]
	issue.Milestone = "q1"
	if err := repo.Save(issue); err != nil {
		t.Fatal(err)
	}
	m.milestones = []*domain.Milestone{milestone}
	m.page = PageMilestones
	m.rebuildRows()
	selectRow(t, &m, "mil_1")

	m, _ = pressKey(t, m, "D")
	d := m.deleteDialog
	if d == nil || d.Milestone == nil || len(d.MilestoneItems) != 1 {
		t.Fatalf("dialog=%+v", d)
	}
	screen := ansi.Strip(m.renderDeleteDialog(100, 30))
	for _, want := range []string{"Delete local milestone", "Q1 (%4)", "the GitLab milestone is", "1 item loses its milestone (pushed to GitLab on the next sync)", "Delete locally"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("missing %q:\n%s", want, screen)
		}
	}

	m, cmd := pressKey(t, m, "d")
	if cmd == nil || !m.busy {
		t.Fatal("d should start the deletion")
	}
	next, _ := m.Update(cmd())
	m = next.(Model)
	if m.err != nil || m.deleteDialog != nil || !strings.Contains(m.status, "Deleted milestone Q1") {
		t.Fatalf("err=%v status=%q", m.err, m.status)
	}
	if _, err := milestones.Find("mil_1"); err == nil {
		t.Fatal("the milestone should be deleted")
	}
	if saved, _ := repo.Find(domain.KindIssue, issue.ID); saved.Milestone != "" {
		t.Fatalf("milestone=%q", saved.Milestone)
	}
}
