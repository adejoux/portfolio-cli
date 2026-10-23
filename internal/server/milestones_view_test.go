package server

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestMilestoneViewAggregatesWorkItems(t *testing.T) {
	milestone := &domain.Milestone{
		ID: "mil_release", Slug: "release", Title: "Release 1.0",
		State: "open", StartDate: "2026-08-01", DueDate: "2026-09-01",
		Description: "Ship the first release.",
	}
	epic := &domain.WorkItem{
		ID: "epc_auth", Kind: domain.KindEpic, Title: "Authentication",
		State: "closed", Milestone: milestone.ID,
	}
	issue := &domain.WorkItem{
		ID: "iss_oauth", Kind: domain.KindIssue, Title: "OAuth callback",
		State: "open", Status: "In progress", Project: "api", Milestone: milestone.Slug,
	}
	project := &domain.Project{ID: "api", Name: "API"}

	items := []*domain.WorkItem{epic, issue}
	snapshot := service.Snapshot{
		Revision:   7,
		Remote:     "gitlab-main",
		Epics:      []*domain.WorkItem{epic},
		Issues:     []*domain.WorkItem{issue},
		Projects:   []*domain.Project{project},
		Milestones: []*domain.Milestone{milestone},
		Index:      portfoliosync.NewPortfolioIndex(items, []*domain.Milestone{milestone}, []*domain.Project{project}, "gitlab-main"),
	}

	view := milestoneViewDTO(config.Default(), snapshot, milestone)
	if view.TotalItems != 2 || view.OpenItems != 1 || view.ClosedItems != 1 {
		t.Fatalf("counts=%#v", view.MilestoneSummaryDTO)
	}
	if view.Epics != 1 || view.Issues != 1 {
		t.Fatalf("kind counts=%#v", view.MilestoneSummaryDTO)
	}
	if view.Progress != 50 {
		t.Fatalf("progress=%d want 50", view.Progress)
	}
	if len(view.Items) != 2 {
		t.Fatalf("items=%#v", view.Items)
	}
}

func TestMilestonesViewOrdersOpenBeforeClosedAndByDueDate(t *testing.T) {
	openLater := &domain.Milestone{ID: "mil_b", Title: "Later", State: "open", DueDate: "2026-10-01"}
	openSoon := &domain.Milestone{ID: "mil_a", Title: "Soon", State: "open", DueDate: "2026-09-01"}
	closed := &domain.Milestone{ID: "mil_c", Title: "Closed", State: "closed", DueDate: "2026-08-01"}

	snapshot := service.Snapshot{
		Revision:   4,
		Milestones: []*domain.Milestone{closed, openLater, openSoon},
		Index:      portfoliosync.NewPortfolioIndex(nil, []*domain.Milestone{closed, openLater, openSoon}, nil, ""),
	}
	view := projectMilestonesView(config.Default(), snapshot)
	if len(view.Milestones) != 3 {
		t.Fatalf("milestones=%#v", view.Milestones)
	}
	got := []string{view.Milestones[0].ID, view.Milestones[1].ID, view.Milestones[2].ID}
	want := []string{"mil_a", "mil_b", "mil_c"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order=%#v want=%#v", got, want)
		}
	}
}
