package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestResolveTargetUsesGroupForEpicsAndProjectForIssues(t *testing.T) {
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {Type: "gitlab", GroupPath: "acme/portfolio"},
	}
	project := &domain.Project{ID: "platform-api", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "acme/platform/api"}}

	epicTarget, err := ResolveTarget(cfg, "gitlab-main", &domain.WorkItem{ID: "epc_1", Kind: domain.KindEpic}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if epicTarget.Scope != TargetScopeGroup || epicTarget.Path != "acme/portfolio" {
		t.Fatalf("unexpected epic target: %#v", epicTarget)
	}

	issueTarget, err := ResolveTarget(cfg, "gitlab-main", &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Project: "platform-api"}, project)
	if err != nil {
		t.Fatal(err)
	}
	if issueTarget.Scope != TargetScopeProject || issueTarget.Path != "acme/platform/api" {
		t.Fatalf("unexpected issue target: %#v", issueTarget)
	}
}
