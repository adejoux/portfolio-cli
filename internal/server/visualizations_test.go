package server

import (
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/service"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
	"github.com/example/portfolio-cli/internal/usercache"
)

func TestProjectVisualizationsBuildsRelationsAggregatesAndDimensions(t *testing.T) {
	weight := 8
	project := &domain.Project{ID: "api", Name: "API"}
	milestone := &domain.Milestone{ID: "mil_q4", Title: "Q4", State: "active", StartDate: "2026-10-01", DueDate: "2026-12-31"}
	epic := &domain.WorkItem{ID: "epc_auth", Kind: domain.KindEpic, Title: "Authentication", State: "open", Milestone: "Q4"}
	issue := &domain.WorkItem{
		ID: "iss_login", Kind: domain.KindIssue, Title: "Login", State: "closed", Status: "Done",
		Project: "api", Parent: "epc_auth", Milestone: "mil_q4", Weight: &weight,
		Labels: []string{"backend"}, Assignees: []string{"alice"}, DependsOn: []string{"epc_auth"},
	}
	items := []*domain.WorkItem{epic, issue}
	snapshot := service.Snapshot{
		Revision: 9, Epics: []*domain.WorkItem{epic}, Issues: []*domain.WorkItem{issue},
		Projects: []*domain.Project{project}, Milestones: []*domain.Milestone{milestone},
		Users: map[string]usercache.User{"alice": {Username: "alice", Name: "Alice Martin"}},
		Index: portfoliosync.NewPortfolioIndex(items, []*domain.Milestone{milestone}, []*domain.Project{project}, ""),
	}

	result := projectVisualizations(config.Default(), snapshot)
	if result.Revision != 9 || len(result.Items) != 2 {
		t.Fatalf("response=%#v", result)
	}
	if len(result.Relations) != 2 {
		t.Fatalf("relations=%#v", result.Relations)
	}
	if len(result.Projects) != 1 || result.Projects[0].Total != 1 || result.Projects[0].Progress != 100 || result.Projects[0].Weight != 8 {
		t.Fatalf("projects=%#v", result.Projects)
	}
	if len(result.Milestones) != 1 || result.Milestones[0].Total != 2 || result.Milestones[0].Progress != 50 {
		t.Fatalf("milestones=%#v", result.Milestones)
	}
	assertVisualizationBin(t, result.Dimensions["assignee"], "alice", 1, "Alice Martin")
	assertVisualizationBin(t, result.Dimensions["label"], "backend", 1, "backend")
	assertVisualizationBin(t, result.Dimensions["project"], "__none__", 1, "No project")
}

func assertVisualizationBin(t *testing.T, bins []VisualizationBin, value string, total int, label string) {
	t.Helper()
	for _, bin := range bins {
		if bin.Value == value {
			if bin.Total != total || bin.Label != label {
				t.Fatalf("bin %q=%#v", value, bin)
			}
			return
		}
	}
	t.Fatalf("bin %q not found in %#v", value, bins)
}
