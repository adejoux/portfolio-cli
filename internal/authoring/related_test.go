package authoring

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type recordingGenerator struct {
	requests []llm.GenerateRequest
}

func (g *recordingGenerator) Generate(_ context.Context, req llm.GenerateRequest) (string, error) {
	g.requests = append(g.requests, req)
	return `{"title":"Title","description":"Body","labels":[]}`, nil
}

func TestAgentsContextIsEnabledByDefault(t *testing.T) {
	if !config.Default().Authoring.AgentsContext.Enabled {
		t.Fatal("AGENTS.md context should be sent unless the configuration turns it off")
	}
}

func TestDisabledContextIsReported(t *testing.T) {
	cfg, _ := contextFixture(t)
	cfg.Authoring.AgentsContext.Enabled = false
	result := NewContextResolver(cfg).Resolve(context.Background(), "api")
	if !result.Disabled || len(result.Warnings) != 1 || result.Warnings[0] != DisabledWarning {
		t.Fatalf("a disabled context must say so: %#v", result)
	}
}

func TestContextResolverFindsAgentsFileRegardlessOfCase(t *testing.T) {
	cfg, project := contextFixture(t)
	if err := os.WriteFile(filepath.Join(cfg.Storage.Root, "Agents.md"), []byte("global rules"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := &caseSensitiveRepository{files: map[string]string{"docs/agents.md": "project rules"}}
	project.Authoring.AgentsFile = "docs/AGENTS.md"
	if err := markdown.NewProjectRepository(cfg).Save(project); err != nil {
		t.Fatal(err)
	}
	resolver := NewContextResolver(cfg)
	resolver.client = func(config.Remote) (repositoryFileReader, error) { return fake, nil }

	result := resolver.Resolve(context.Background(), "api")
	if len(result.Documents) != 2 {
		t.Fatalf("documents=%#v warnings=%v", result.Documents, result.Warnings)
	}
	if doc := result.Documents[0]; doc.Path != "Agents.md" || doc.Content != "global rules" {
		t.Fatalf("global=%#v", doc)
	}
	if doc := result.Documents[1]; doc.Path != "docs/agents.md" || doc.Content != "project rules" || doc.Source != "gitlab" {
		t.Fatalf("project=%#v", doc)
	}
}

func TestMissingRemoteAgentsFileIsExplained(t *testing.T) {
	cfg, _ := contextFixture(t)
	resolver := NewContextResolver(cfg)
	resolver.client = func(config.Remote) (repositoryFileReader, error) {
		return &caseSensitiveRepository{files: map[string]string{}}, nil
	}
	result := resolver.Resolve(context.Background(), "api")
	if len(result.Documents) != 0 || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "AGENTS.md not found in acme/api") {
		t.Fatalf("result=%#v", result)
	}
}

// caseSensitiveRepository serves files by exact path, like GitLab.
type caseSensitiveRepository struct{ files map[string]string }

func (r *caseSensitiveRepository) RepositoryFile(_ context.Context, _, file, _ string, _ int64) ([]byte, string, error) {
	content, ok := r.files[file]
	if !ok {
		return nil, "", &gitlabremote.APIError{StatusCode: http.StatusNotFound, Message: "404 File Not Found"}
	}
	return []byte(content), "rev", nil
}

func (r *caseSensitiveRepository) RepositoryTree(_ context.Context, _, dir, _ string) ([]gitlabremote.RepositoryEntry, error) {
	var entries []gitlabremote.RepositoryEntry
	for file := range r.files {
		if filepath.ToSlash(filepath.Dir(file))+"/" == dir || (dir == "" && !strings.Contains(file, "/")) {
			entries = append(entries, gitlabremote.RepositoryEntry{Name: filepath.Base(file), Path: file, Type: "blob"})
		}
	}
	return entries, nil
}

func TestDraftSendsRelatedItemsAndOnlyMentionsContextItHas(t *testing.T) {
	cfg, _ := contextFixture(t)
	cfg.Remotes = nil // no GitLab: the project AGENTS.md cannot be read
	epic := &domain.WorkItem{
		ID: "epic_auth", Slug: "single-sign-on", Kind: domain.KindEpic, Title: "Single sign-on", State: "open",
		Description: "Let customers sign in with their identity provider.", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := markdown.New(cfg).Save(epic); err != nil {
		t.Fatal(err)
	}
	generator := &recordingGenerator{}
	svc := New(cfg, generator)
	result, err := svc.DraftResult(context.Background(), Request{
		Kind: domain.KindIssue, Instruction: "OIDC callback", Project: "api", Parent: "epic_auth", Milestone: "missing",
	})
	if err != nil {
		t.Fatal(err)
	}
	request := generator.requests[0]
	var input struct {
		Related Related           `json:"related"`
		Context []ContextDocument `json:"authoringContext"`
	}
	if err := json.Unmarshal([]byte(request.User), &input); err != nil {
		t.Fatal(err)
	}
	if input.Related.Project == nil || input.Related.Project.Name != "API" || input.Related.Project.GitLabPath != "acme/api" {
		t.Fatalf("project=%#v", input.Related.Project)
	}
	if input.Related.Parent == nil || input.Related.Parent.Title != "Single sign-on" || !strings.Contains(input.Related.Parent.Description, "identity provider") {
		t.Fatalf("parent=%#v", input.Related.Parent)
	}
	if len(input.Context) != 0 || strings.Contains(request.System, "AGENTS.md") {
		t.Fatal("the prompt must not mention AGENTS.md context that was not sent")
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), `milestone "missing" not found`) {
		t.Fatalf("warnings=%v", result.Warnings)
	}
}

func TestClipKeepsRunesWhole(t *testing.T) {
	if got := clip("ééé", 3); got != "é\n…" {
		t.Fatalf("clip=%q", got)
	}
	if got := clip(" short ", 10); got != "short" {
		t.Fatalf("clip=%q", got)
	}
}
