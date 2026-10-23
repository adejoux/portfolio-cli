package tui

import (
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestEpicEvidenceIncludesLinkedIssuesAndProjects(t *testing.T) {
	m := Model{
		epics:    []*domain.WorkItem{{ID: "epic-a", Title: "Platform"}, {ID: "child", Parent: "epic-a", Title: "Child"}},
		issues:   []*domain.WorkItem{{ID: "one", Parent: "epic-a", Title: "Deploy", Project: "api", Description: "Deploy service"}, {ID: "two", Parent: "child", Title: "Monitor", Project: "api"}, {ID: "three", Parent: "other", Title: "Unrelated"}},
		projects: []*domain.Project{{ID: "api", Name: "API", Description: "Service API"}},
	}
	evidence, issues, projects := m.epicEvidence("epic-a")
	if issues != 2 || projects != 1 {
		t.Fatalf("issues=%d projects=%d", issues, projects)
	}
	for _, want := range []string{"Deploy", "Monitor", "Service API"} {
		if !strings.Contains(evidence, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(evidence, "Unrelated") {
		t.Fatal("unrelated issue leaked into context")
	}
}

func TestEpicEvidenceMissingEpic(t *testing.T) {
	evidence, issues, projects := (Model{}).epicEvidence("missing")
	if evidence != "" || issues != 0 || projects != 0 {
		t.Fatal("expected empty evidence")
	}
}
