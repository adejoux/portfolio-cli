package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func linkTestModel() Model {
	var cfg config.Config
	cfg.Remotes = map[string]config.Remote{
		"gitlab-main": {
			URL:       "https://gitlab.example.com/",
			GroupPath: "platform/team",
		},
	}
	return Model{
		cfg:    cfg,
		remote: "gitlab-main",
		projects: []*domain.Project{
			{
				ID:   "api",
				Name: "API",
				GitLab: domain.ProjectGitLab{
					// Empty remote is intentionally supported: the active
					// TUI remote is the fallback.
					Path: "platform/team/api",
				},
			},
		},
	}
}

func TestGitLabProjectURLIsAbsolute(t *testing.T) {
	m := linkTestModel()
	got := m.gitLabProjectURL(m.projects[0])
	want := "https://gitlab.example.com/platform/team/api"
	if got != want {
		t.Fatalf("url=%q want=%q", got, want)
	}
}

func TestGitLabIssueURLFallsBackFromRemoteIID(t *testing.T) {
	m := linkTestModel()
	item := &domain.WorkItem{
		Kind:    domain.KindIssue,
		Project: "api",
	}
	ref := domain.RemoteRef{IID: "482", Reference: "#482"}
	got := m.gitLabWorkItemURL(item, ref)
	want := "https://gitlab.example.com/platform/team/api/-/issues/482"
	if got != want {
		t.Fatalf("url=%q want=%q", got, want)
	}
}

func TestGitLabIssueURLCanExtractIIDFromReference(t *testing.T) {
	m := linkTestModel()
	item := &domain.WorkItem{
		Kind:    domain.KindIssue,
		Project: "api",
	}
	got := m.gitLabWorkItemURL(item, domain.RemoteRef{Reference: "#37"})
	want := "https://gitlab.example.com/platform/team/api/-/issues/37"
	if got != want {
		t.Fatalf("url=%q want=%q", got, want)
	}
}

func TestGitLabEpicURLUsesConfiguredGroup(t *testing.T) {
	m := linkTestModel()
	item := &domain.WorkItem{Kind: domain.KindEpic}
	got := m.gitLabWorkItemURL(item, domain.RemoteRef{IID: "91", Reference: "&91"})
	want := "https://gitlab.example.com/groups/platform/team/-/epics/91"
	if got != want {
		t.Fatalf("url=%q want=%q", got, want)
	}
}

func TestGitLabWorkItemURLPrefersAbsoluteStoredURL(t *testing.T) {
	m := linkTestModel()
	item := &domain.WorkItem{Kind: domain.KindEpic}
	want := "https://gitlab.example.com/groups/platform/team/-/work_items/123"
	got := m.gitLabWorkItemURL(item, domain.RemoteRef{
		IID: "91",
		URL: want,
	})
	if got != want {
		t.Fatalf("url=%q want=%q", got, want)
	}
}

func TestRemoteIIDFromReference(t *testing.T) {
	for input, want := range map[string]string{
		"#123": "123",
		"&42":  "42",
		"!7":   "7",
		"19":   "19",
	} {
		if got := remoteIIDFromReference(input); got != want {
			t.Fatalf("%q => %q want %q", input, got, want)
		}
	}
}
