package server

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

func TestProjectGraphBuildsHierarchyAndGitLabURLs(t *testing.T) {
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {
			URL:       "https://gitlab.example.com",
			GroupPath: "platform",
		},
	}
	project := &domain.Project{
		ID: "api", Name: "API",
		GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"},
	}
	epic := &domain.WorkItem{
		ID: "epc_auth", Slug: "auth", Kind: domain.KindEpic,
		Title: "Authentication", State: "open",
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {IID: "12", Reference: "&12"},
		},
	}
	issue := &domain.WorkItem{
		ID: "iss_oauth", Slug: "oauth", Kind: domain.KindIssue,
		Title: "OAuth callback", State: "open", Project: "api", Parent: "epc_auth",
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {IID: "42", Reference: "#42"},
		},
	}
	items := []*domain.WorkItem{epic, issue}
	snap := service.Snapshot{
		Revision: 7, Remote: "gitlab-main",
		Epics: []*domain.WorkItem{epic}, Issues: []*domain.WorkItem{issue},
		Projects: []*domain.Project{project},
		Index:    portfoliosync.NewPortfolioIndex(items, nil, []*domain.Project{project}, "gitlab-main"),
	}

	graph := projectGraph(cfg, snap)
	if len(graph.Nodes) != 2 {
		t.Fatalf("nodes=%d", len(graph.Nodes))
	}
	if len(graph.Edges) != 1 {
		t.Fatalf("edges=%#v", graph.Edges)
	}
	if graph.Edges[0].Source != epic.ID || graph.Edges[0].Target != issue.ID {
		t.Fatalf("unexpected hierarchy edge %#v", graph.Edges[0])
	}

	var issueNode GraphNode
	for _, node := range graph.Nodes {
		if node.ID == issue.ID {
			issueNode = node
		}
	}
	if issueNode.URL != "https://gitlab.example.com/platform/api/-/issues/42" {
		t.Fatalf("issue url=%q", issueNode.URL)
	}
}

func TestAbsoluteRemoteURLWins(t *testing.T) {
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {URL: "https://gitlab.example.com", GroupPath: "platform"},
	}
	item := &domain.WorkItem{
		ID: "epc_1", Kind: domain.KindEpic,
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {
				IID: "1",
				URL: "https://gitlab.example.com/groups/platform/-/work_items/999",
			},
		},
	}
	snap := service.Snapshot{Remote: "gitlab-main"}
	got := gitLabWorkItemURL(cfg, snap, item, item.Remotes["gitlab-main"])
	if got != item.Remotes["gitlab-main"].URL {
		t.Fatalf("url=%q", got)
	}
}

func TestWorkItemDTOEnrichesAssigneeNameFromCache(t *testing.T) {
	cfg := config.Default()
	item := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Issue", Assignees: []string{"alice", "unknown"}}
	snap := service.Snapshot{
		Remote: "gitlab-main",
		Users: map[string]usercache.User{
			"alice": {Username: "alice", Name: "Alice Martin"},
		},
	}
	dto := workItemDTO(cfg, snap, item)
	if len(dto.Assignees) != 2 {
		t.Fatalf("assignees=%#v", dto.Assignees)
	}
	if dto.Assignees[0].Username != "alice" || dto.Assignees[0].Name != "Alice Martin" {
		t.Fatalf("first=%#v", dto.Assignees[0])
	}
	if dto.Assignees[1].Username != "unknown" || dto.Assignees[1].Name != "" {
		t.Fatalf("fallback=%#v", dto.Assignees[1])
	}
}

func TestWorkItemDTOIncludesWeight(t *testing.T) {
	weight := 13
	item := &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic, Title: "Epic", Weight: &weight}
	dto := workItemDTO(config.Default(), service.Snapshot{}, item)
	if dto.Weight == nil || *dto.Weight != 13 {
		t.Fatalf("weight=%v", dto.Weight)
	}
}
