package authoring

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type fakeRepositoryFile struct {
	content  []byte
	revision string
	err      error
	calls    int
	tree     []gitlabremote.RepositoryEntry
}

func (f *fakeRepositoryFile) RepositoryTree(context.Context, string, string, string) ([]gitlabremote.RepositoryEntry, error) {
	return f.tree, nil
}

func (f *fakeRepositoryFile) RepositoryFile(context.Context, string, string, string, int64) ([]byte, string, error) {
	f.calls++
	return f.content, f.revision, f.err
}

func contextFixture(t *testing.T) (config.Config, *domain.Project) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Authoring.AgentsContext.Enabled = true
	cfg.Remotes = map[string]config.Remote{"gitlab": {URL: "https://gitlab.example", TokenEnv: "TOKEN"}}
	project := &domain.Project{
		ID: "api", Name: "API", GitLab: domain.ProjectGitLab{Remote: "gitlab", Path: "acme/api"},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := markdown.NewProjectRepository(cfg).Save(project); err != nil {
		t.Fatal(err)
	}
	return cfg, project
}

func TestContextResolverUsesGlobalAndLocalProjectFiles(t *testing.T) {
	cfg, project := contextFixture(t)
	if err := os.WriteFile(filepath.Join(cfg.Storage.Root, "AGENTS.md"), []byte("global rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(cfg.Storage.Root, "repos", "api")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("project rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	project.Authoring.Workspace = filepath.Join("repos", "api")
	if err := markdown.NewProjectRepository(cfg).Save(project); err != nil {
		t.Fatal(err)
	}

	result := NewContextResolver(cfg).Resolve(context.Background(), "api")
	if len(result.Documents) != 2 {
		t.Fatalf("documents=%#v warnings=%v", result.Documents, result.Warnings)
	}
	if result.Documents[0].Source != "global" || result.Documents[1].Source != "local" {
		t.Fatalf("sources=%#v", result.Documents)
	}
}

func TestContextResolverFallsBackToCache(t *testing.T) {
	cfg, _ := contextFixture(t)
	fake := &fakeRepositoryFile{content: []byte("remote rules"), revision: "abc123"}
	resolver := NewContextResolver(cfg)
	resolver.client = func(config.Remote) (repositoryFileReader, error) { return fake, nil }
	first := resolver.Resolve(context.Background(), "api")
	if len(first.Documents) != 1 || first.Documents[0].Source != "gitlab" {
		t.Fatalf("first=%#v", first)
	}

	fake.err = errors.New("offline")
	second := resolver.Resolve(context.Background(), "api")
	if len(second.Documents) != 1 || second.Documents[0].Source != "cache" {
		t.Fatalf("second=%#v", second)
	}
	if second.Documents[0].Content != "remote rules" || second.Documents[0].Revision != "abc123" {
		t.Fatalf("cached=%#v", second.Documents[0])
	}
}

func TestContextResolverRejectsTraversal(t *testing.T) {
	cfg, project := contextFixture(t)
	project.Authoring.AgentsFile = "../secret"
	if err := markdown.NewProjectRepository(cfg).Save(project); err != nil {
		t.Fatal(err)
	}
	result := NewContextResolver(cfg).Resolve(context.Background(), "api")
	if len(result.Documents) != 0 || len(result.Warnings) == 0 {
		t.Fatalf("result=%#v", result)
	}
}

func TestContextResolverOnlyReadsMarkdownAgentsFiles(t *testing.T) {
	cfg, project := contextFixture(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, ".env"), []byte("SECRET=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	project.Authoring.Workspace = outside
	project.Authoring.AgentsFile = ".env"
	if err := markdown.NewProjectRepository(cfg).Save(project); err != nil {
		t.Fatal(err)
	}

	result := NewContextResolver(cfg).Resolve(context.Background(), "api")
	for _, doc := range result.Documents {
		if doc.Content == "SECRET=1" {
			t.Fatalf("non-Markdown agents file was exposed: %#v", doc)
		}
	}
	if len(result.Warnings) == 0 {
		t.Fatal("expected a warning for the rejected agents file")
	}
}
