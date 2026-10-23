package sync

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestLocalCollectionSnapshotProjectUsesAlreadyLinkedIssuesAsBaseline(t *testing.T) {
	projects := []*domain.Project{{ID: "api", Name: "API", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"}}}
	items := []*domain.WorkItem{{
		ID: "iss_1", Kind: domain.KindIssue, Title: "One", Project: "api", State: "open",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "gid://gitlab/WorkItem/1", IID: "42"}},
	}}

	got, err := LocalCollectionSnapshot("gitlab-main", CollectionProject, "api", items, projects, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != "project:api" || got.RemotePath != "group/api" || len(got.Members) != 1 {
		t.Fatalf("snapshot=%#v", got)
	}
	if got.Members[0].LocalID != "iss_1" || got.Members[0].IID != "42" || got.Members[0].ProjectPath != "group/api" {
		t.Fatalf("member=%#v", got.Members[0])
	}
}

func TestLocalCollectionSnapshotMilestoneUsesLocalMembership(t *testing.T) {
	projects := []*domain.Project{{ID: "api", Name: "API", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "group/api"}}}
	milestones := []*domain.Milestone{{
		ID: "mil_1", Slug: "release", Title: "Release",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "123", IID: "7"}},
	}}
	items := []*domain.WorkItem{{
		ID: "iss_1", Kind: domain.KindIssue, Title: "One", Project: "api", Milestone: "release",
		Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: "gid://gitlab/WorkItem/1", IID: "42"}},
	}}

	got, err := LocalCollectionSnapshot("gitlab-main", CollectionMilestone, "mil_1", items, projects, milestones, false)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != "milestone:mil_1" || got.RemoteID != "123" || len(got.Members) != 1 {
		t.Fatalf("snapshot=%#v", got)
	}
	if got.Members[0].LocalID != "iss_1" {
		t.Fatalf("member=%#v", got.Members[0])
	}
}
