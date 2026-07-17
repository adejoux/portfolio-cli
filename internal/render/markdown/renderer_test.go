package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/portfolio"
)

func TestRenderFriendlyMarkdown(t *testing.T) {
	tree := &portfolio.Tree{TotalEpics: 2, TotalIssues: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{Title: "Platform", State: "open", Path: "portfolio/epics/platform.md"},
		Children: []*portfolio.EpicNode{{
			Epic:   &domain.WorkItem{Title: "Provider", State: "open", Path: "portfolio/epics/provider.md"},
			Issues: []*domain.WorkItem{{Title: "Implement API", State: "open", Path: "portfolio/issues/api.md", Labels: []string{"backend"}}},
		}},
	}}}
	content, err := New(Options{Title: "Delivery portfolio", GeneratedAt: time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, expected := range []string{"# Delivery portfolio", "## 🟢 Platform", "**Child epics (1)**", "### 🟢 Provider", "[Implement API](portfolio/issues/api.md)"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in:\n%s", expected, text)
		}
	}
}

func TestRenderFullMarkdown(t *testing.T) {
	created := time.Date(2026, 7, 10, 9, 0, 0, 0, time.UTC)
	tree := &portfolio.Tree{TotalEpics: 1, TotalIssues: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{
			ID: "epc_1", Slug: "platform", Kind: domain.KindEpic, Title: "Platform", State: "open",
			Project: "platform-api", Description: "Epic **description**.", CreatedAt: created,
			Path: "portfolio/epics/platform.md",
		},
		Issues: []*domain.WorkItem{{
			ID: "iss_1", Slug: "api", Kind: domain.KindIssue, Title: "Implement API", State: "open",
			Project: "platform-api", Parent: "epc_1", Description: "Issue description.",
			Labels: []string{"backend"}, DependsOn: []string{"iss_0"}, Path: "portfolio/issues/api.md",
		}},
	}}}
	content, err := New(Options{Full: true, GeneratedAt: created}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, expected := range []string{
		"| ID | epc_1 |",
		"**Description**\n\nEpic **description**.",
		"### 🟢 [Implement API](portfolio/issues/api.md)",
		"| Parent | epc_1 |",
		"| Depends on | iss_0 |",
		"Issue description.",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in:\n%s", expected, text)
		}
	}
}
