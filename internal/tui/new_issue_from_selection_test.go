package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func newIssueTestModel(page Page, rows []row) Model {
	m := testListModel(rows)
	m.page = page
	m.projects = []*domain.Project{{ID: "p1", Name: "Platform"}}
	m.milestones = []*domain.Milestone{{ID: "m1", Slug: "q3", Title: "Q3"}}
	return m
}

func TestNewIssueFromMilestone(t *testing.T) {
	for name, selected := range map[string]row{
		"milestone row":  {ID: "m1", Kind: domain.KindMilestone, Title: "Q3"},
		"issue below it": {ID: "i1", Kind: domain.KindIssue, Title: "Existing", Milestone: "Q3", Depth: 1},
		"epic below it":  {ID: "e1", Kind: domain.KindEpic, Title: "Epic", Milestone: "q3", Depth: 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := newIssueTestModel(PageMilestones, []row{selected})
			next, _ := m.handleKey(tea.KeyPressMsg{Code: 'N', Text: "N"})
			form := next.(Model).createForm
			if form == nil || form.Kind != domain.KindIssue || form.fieldValue("milestone") != "m1" {
				t.Fatalf("form=%#v err=%v", form, next.(Model).err)
			}
		})
	}
}

func TestNewIssueFromProject(t *testing.T) {
	m := newIssueTestModel(PageProjects, []row{{ID: "p1", Kind: "project", Title: "Platform", Project: "p1"}})
	m.detailView = true
	next, _ := m.handleKey(tea.KeyPressMsg{Code: 'N', Text: "N"})
	got := next.(Model)
	if got.createForm == nil || got.createForm.Kind != domain.KindIssue || got.createForm.fieldValue("project") != "p1" {
		t.Fatalf("form=%#v err=%v", got.createForm, got.err)
	}
	if got.detailView {
		t.Fatal("the form should replace the detail view")
	}
}

func TestNewIssueNeedsAMilestoneOrProject(t *testing.T) {
	m := newIssueTestModel(PageMilestones, []row{{ID: "i1", Kind: domain.KindIssue, Title: "No milestone"}})
	next, _ := m.handleKey(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if got := next.(Model); got.createForm != nil || got.err == nil {
		t.Fatalf("expected an error, got form=%#v", got.createForm)
	}
	m = newIssueTestModel(PageIssues, []row{{ID: "i1", Kind: domain.KindIssue, Title: "Issue"}})
	next, _ = m.handleKey(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if next.(Model).createForm != nil {
		t.Fatal("N only applies to the Milestones and Projects pages")
	}
}

func TestNewIssueHintIsShown(t *testing.T) {
	m := newIssueTestModel(PageMilestones, []row{{ID: "m1", Kind: domain.KindMilestone, Title: "Q3"}})
	if footer := ansi.Strip(m.renderFooter(240)); !strings.Contains(footer, "N new issue") {
		t.Fatalf("footer=%q", footer)
	}
}
