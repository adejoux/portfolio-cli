package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestPortfolioIndexSecondaryIndexes(t *testing.T) {
	project := &domain.Project{ID: "api", GitLab: domain.ProjectGitLab{Path: "group/api"}}
	issue := &domain.WorkItem{
		ID: "iss_1", Kind: domain.KindIssue, Project: "api", Milestone: "q3",
		Labels: []string{"Security", "Backend"}, Assignees: []string{"Alice"},
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {IID: "42"}},
	}
	epic := &domain.WorkItem{
		ID: "epc_1", Kind: domain.KindEpic,
		Labels: []string{"Security"}, Assignees: []string{"Bob"},
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {IID: "9"}},
	}
	idx := NewPortfolioIndex([]*domain.WorkItem{issue, epic}, nil, []*domain.Project{project}, "gitlab-main")

	if got := idx.ProjectByGitLabPath("group/api"); got != project {
		t.Fatalf("project path lookup=%#v", got)
	}
	if got := idx.ItemByRemoteIID("api", "42", domain.KindIssue); got != issue {
		t.Fatalf("issue iid lookup=%#v", got)
	}
	if got := idx.ItemByRemoteIID("", "9", domain.KindEpic); got != epic {
		t.Fatalf("epic iid lookup=%#v", got)
	}
	if len(idx.ItemsByProject("api")) != 1 {
		t.Fatalf("project index=%#v", idx.ItemsByProject("api"))
	}
	if len(idx.ItemsByLabel("security")) != 2 {
		t.Fatalf("label index=%#v", idx.ItemsByLabel("security"))
	}
	if len(idx.ItemsByAssignee("alice")) != 1 {
		t.Fatalf("assignee index=%#v", idx.ItemsByAssignee("alice"))
	}
}
