package completion

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

func TestBuildKeepsCanonicalValuesAndRichSearchText(t *testing.T) {
	snap := service.Snapshot{
		Projects:   []*domain.Project{{ID: "platform-api", Name: "Platform API", GitLab: domain.ProjectGitLab{Path: "platform/backend/api"}, Defaults: domain.ProjectDefaults{Labels: []string{"backend"}, Assignees: []string{"jsmith"}}}},
		Epics:      []*domain.WorkItem{{ID: "epc_auth", Slug: "authentication-roadmap", Kind: domain.KindEpic, Title: "Authentication roadmap", Assignees: []string{"jsmith"}}},
		Issues:     []*domain.WorkItem{{ID: "iss_oauth", Slug: "oauth-migration", Kind: domain.KindIssue, Title: "OAuth migration", Project: "platform-api", Labels: []string{"oauth"}, Status: "In progress"}},
		Milestones: []*domain.Milestone{{ID: "mil_q3", Slug: "2026-q3", Title: "2026 Q3", State: "active"}},
		Users:      map[string]usercache.User{"jsmith": {Username: "jsmith", Name: "John Smith"}},
	}
	catalog := Build(snap)
	if got := catalog.Projects[0].Value; got != "platform-api" {
		t.Fatalf("project value=%q", got)
	}
	if got := catalog.Users[0].Value; got != "jsmith" {
		t.Fatalf("user value=%q", got)
	}
	if got := catalog.Users[0].Label; got != "John Smith" {
		t.Fatalf("user label=%q", got)
	}
	if got := catalog.Epics[0].Value; got != "epc_auth" {
		t.Fatalf("epic value=%q", got)
	}
	if len(catalog.WorkItems) != 2 {
		t.Fatalf("work items=%d", len(catalog.WorkItems))
	}
	if len(catalog.Labels) != 2 {
		t.Fatalf("labels=%d", len(catalog.Labels))
	}
	if len(catalog.ProjectPaths) < 3 {
		t.Fatalf("project paths=%#v", catalog.ProjectPaths)
	}
}

func TestTemplateOptionsUsesMarkdownBasename(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "templates", "issues")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feature.md"), []byte("# feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.txt"), []byte("ignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := TemplateOptions(root, "templates/issues")
	if len(got) != 1 || got[0].Value != "feature" {
		t.Fatalf("templates=%#v", got)
	}
}

func TestLabelOptionsKeepTheLabelCase(t *testing.T) {
	issues := []*domain.WorkItem{{ID: "iss_1", Kind: domain.KindIssue, Labels: []string{"Backend", "Team::API"}}}
	snap := service.Snapshot{
		Issues: issues,
		Index:  portfoliosync.NewPortfolioIndex(issues, nil, nil, "gitlab-main"),
	}
	got := map[string]bool{}
	for _, option := range LabelOptions(snap) {
		got[option.Value] = true
		if option.Label != option.Value {
			t.Fatalf("option label %q differs from value %q", option.Label, option.Value)
		}
	}
	if !got["Backend"] || !got["Team::API"] || len(got) != 2 {
		t.Fatalf("label options = %v, want Backend and Team::API as written", got)
	}
}
