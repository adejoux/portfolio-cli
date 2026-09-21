package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	tpl "github.com/example/portfolio-cli/internal/template"
)

func TestCreateEpicUsesDefaultTemplate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "templates", "epics"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "templates", "epics", "product.md"), []byte("# {{ .Title }}\n\n## Vision\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Storage.Root = root
	svc := New(markdown.New(cfg), markdown.NewProjectRepository(cfg), tpl.New(cfg))

	item, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: "Platform roadmap"})
	if err != nil {
		t.Fatal(err)
	}
	if item.Template != "product" {
		t.Fatalf("expected product template, got %q", item.Template)
	}
	if !strings.Contains(item.Description, "# Platform roadmap") {
		t.Fatalf("template was not rendered: %q", item.Description)
	}
}

func TestIssuesByEpicMatchesParentIDAndSlug(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	cfg.Templates.IssueDefault = ""
	cfg.Templates.EpicDefault = ""
	projects := markdown.NewProjectRepository(cfg)
	now := time.Now().UTC()
	if err := projects.Save(&domain.Project{ID: "platform-api", Name: "Platform API", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := New(markdown.New(cfg), projects, tpl.New(cfg))

	epic, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: "Platform roadmap"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(CreateInput{Kind: domain.KindIssue, Title: "By ID", Project: "platform-api", Parent: epic.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(CreateInput{Kind: domain.KindIssue, Title: "By slug", Project: "platform-api", Parent: epic.Slug}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(CreateInput{Kind: domain.KindIssue, Title: "Other", Project: "platform-api"}); err != nil {
		t.Fatal(err)
	}

	foundEpic, issues, err := svc.IssuesByEpic("Platform roadmap")
	if err != nil {
		t.Fatal(err)
	}
	if foundEpic.ID != epic.ID {
		t.Fatalf("expected epic %s, got %s", epic.ID, foundEpic.ID)
	}
	if len(issues) != 2 {
		t.Fatalf("expected 2 issues, got %d", len(issues))
	}
}

func TestCreateUsesProjectDefaults(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	cfg.Templates.IssueDefault = ""
	projects := markdown.NewProjectRepository(cfg)
	now := time.Now().UTC()
	if err := projects.Save(&domain.Project{ID: "platform-api", Name: "Platform API", Defaults: domain.ProjectDefaults{Labels: []string{"platform"}}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := New(markdown.New(cfg), projects, tpl.New(cfg))
	item, err := svc.Create(CreateInput{Kind: domain.KindIssue, Title: "Build API", Project: "Platform API", Labels: []string{"backend"}})
	if err != nil {
		t.Fatal(err)
	}
	if item.Project != "platform-api" {
		t.Fatalf("got project %q", item.Project)
	}
	if strings.Join(item.Labels, ",") != "platform,backend" {
		t.Fatalf("got labels %#v", item.Labels)
	}
}

func TestSlugForRename(t *testing.T) {
	if got := Slug("New API title"); got != "new-api-title" {
		t.Fatalf("unexpected slug: %s", got)
	}
}

func TestCreateAndClearWorkItemWeight(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Root = root
	cfg.Templates.EpicDefault = ""
	svc := New(markdown.New(cfg), markdown.NewProjectRepository(cfg), tpl.New(cfg))

	weight := 8
	item, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: "Weighted epic", Weight: &weight})
	if err != nil {
		t.Fatal(err)
	}
	if item.Weight == nil || *item.Weight != 8 {
		t.Fatalf("weight=%v", item.Weight)
	}

	item, err = svc.UpdateWorkItem(domain.KindEpic, item.ID, UpdateWorkItemInput{WeightSet: true})
	if err != nil {
		t.Fatal(err)
	}
	if item.Weight != nil {
		t.Fatalf("weight was not cleared: %v", item.Weight)
	}
}

func TestCreateRejectsNegativeWeight(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	svc := New(markdown.New(cfg), markdown.NewProjectRepository(cfg), tpl.New(cfg))
	weight := -1
	if _, err := svc.Create(CreateInput{Kind: domain.KindEpic, Title: "Invalid", Weight: &weight}); err == nil {
		t.Fatal("expected negative weight to be rejected")
	}
}
