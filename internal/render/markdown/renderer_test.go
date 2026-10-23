package markdown

import (
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/portfolio"
)

func TestRenderFriendlyMarkdown(t *testing.T) {
	weight := 3
	tree := &portfolio.Tree{TotalEpics: 2, TotalIssues: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{Title: "Platform", State: "open", Path: "portfolio/epics/platform.md", Weight: &weight},
		Children: []*portfolio.EpicNode{{
			Epic:   &domain.WorkItem{Title: "Provider", State: "open", Path: "portfolio/epics/provider.md"},
			Issues: []*domain.WorkItem{{Title: "Implement API", State: "open", Path: "portfolio/issues/api.md", Labels: []string{"backend"}, Weight: &weight}},
		}},
	}}}
	content, err := New(Options{Title: "Delivery portfolio", GeneratedAt: time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, expected := range []string{"# Delivery portfolio", "## 🟢 Platform", "**Weight:** 3", "**Child epics (1)**", "### 🟢 Provider", "| 🟢 | [Implement API](portfolio/issues/api.md) | 3 |"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in:\n%s", expected, text)
		}
	}
}

func TestRenderFullMarkdown(t *testing.T) {
	created := time.Date(2026, 7, 10, 9, 0, 0, 0, time.UTC)
	weight := 5
	tree := &portfolio.Tree{TotalEpics: 1, TotalIssues: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{
			ID: "epc_1", Slug: "platform", Kind: domain.KindEpic, Title: "Platform", State: "open",
			Project: "platform-api", Description: "Epic **description**.", CreatedAt: created, Weight: &weight,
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
		"| Weight | 5 |",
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

func TestRenderInlineDescriptionRebasesHeadingsAndPreservesCode(t *testing.T) {
	tree := &portfolio.Tree{TotalEpics: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{
			Kind: domain.KindEpic, Title: "Platform", State: "open",
			Description: "## Context\n\nText.\n\n### Details\n\n```markdown\n# Keep this heading\n```",
		},
	}}}
	content, err := New(Options{Full: true, DescriptionMode: DescriptionInline, GeneratedAt: time.Date(2026, 7, 17, 10, 0, 0, 0, time.UTC)}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, expected := range []string{"### Context", "#### Details", "```markdown\n# Keep this heading\n```"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in:\n%s", expected, text)
		}
	}
}

func TestRenderDetailsDescription(t *testing.T) {
	tree := &portfolio.Tree{TotalEpics: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{Kind: domain.KindEpic, Title: "Platform", State: "open", Description: "## Context\n\nText."},
	}}}
	content, err := New(Options{Full: true, DescriptionMode: DescriptionDetails}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, expected := range []string{"<details open>", "<summary>Description</summary>", "## Context", "</details>"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %q in:\n%s", expected, text)
		}
	}
}

func TestRenderCodeDescriptionUsesSafeFence(t *testing.T) {
	tree := &portfolio.Tree{TotalEpics: 1, Roots: []*portfolio.EpicNode{{
		Epic: &domain.WorkItem{Kind: domain.KindEpic, Title: "Platform", State: "open", Description: "## Context\n\n```go\nfmt.Println(\"hello\")\n```"},
	}}}
	content, err := New(Options{Full: true, DescriptionMode: DescriptionCode}).Render(tree)
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if !strings.Contains(text, "````markdown\n## Context") || !strings.Contains(text, "```go\nfmt.Println") || !strings.Contains(text, "\n````") {
		t.Fatalf("description was not safely fenced:\n%s", text)
	}
}

func TestRenderRejectsInvalidDescriptionMode(t *testing.T) {
	_, err := New(Options{DescriptionMode: "invalid"}).Render(&portfolio.Tree{})
	if err == nil || !strings.Contains(err.Error(), "invalid description mode") {
		t.Fatalf("expected invalid description mode error, got %v", err)
	}
}
