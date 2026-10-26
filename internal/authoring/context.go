package authoring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/fsutil"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type ContextMetadata struct {
	Source    string    `json:"source"`
	Scope     string    `json:"scope"`
	Project   string    `json:"project,omitempty"`
	Path      string    `json:"path"`
	Revision  string    `json:"revision,omitempty"`
	Bytes     int       `json:"bytes"`
	Truncated bool      `json:"truncated,omitempty"`
	CachedAt  time.Time `json:"cachedAt,omitempty"`
}

type ContextDocument struct {
	ContextMetadata
	Content string `json:"content"`
}

type ContextResult struct {
	Documents []ContextDocument `json:"documents"`
	Warnings  []string          `json:"warnings,omitempty"`
	// Disabled reports that the configuration turns AGENTS.md context off.
	Disabled bool `json:"disabled,omitempty"`
}

// DisabledWarning explains why no AGENTS.md context is sent.
const DisabledWarning = "AGENTS.md context is turned off in the configuration (authoring.agents_context.enabled: false)"

type repositoryFileReader interface {
	RepositoryFile(context.Context, string, string, string, int64) ([]byte, string, error)
	RepositoryTree(context.Context, string, string, string) ([]gitlabremote.RepositoryEntry, error)
}

type ContextResolver struct {
	cfg      config.Config
	projects *markdown.ProjectRepository
	client   func(config.Remote) (repositoryFileReader, error)
}

func NewContextResolver(cfg config.Config) *ContextResolver {
	return &ContextResolver{
		cfg: cfg, projects: markdown.NewProjectRepository(cfg),
		client: func(remote config.Remote) (repositoryFileReader, error) { return gitlabremote.New(remote) },
	}
}

func (r *ContextResolver) Resolve(ctx context.Context, projectRef string) ContextResult {
	opts := r.cfg.Authoring.AgentsContext
	if !opts.Enabled {
		return ContextResult{Disabled: true, Warnings: []string{DisabledWarning}}
	}
	maxFile, maxTotal := opts.MaxFileBytes, opts.MaxTotalBytes
	if maxFile <= 0 {
		maxFile = 32 * 1024
	}
	if maxTotal <= 0 {
		maxTotal = 48 * 1024
	}
	result := ContextResult{}
	remaining := maxTotal
	add := func(doc ContextDocument) {
		if remaining <= 0 {
			return
		}
		content := []byte(doc.Content)
		if len(content) > maxFile {
			content, doc.Truncated = content[:maxFile], true
		}
		if len(content) > remaining {
			content, doc.Truncated = content[:remaining], true
		}
		doc.Content = string(content)
		doc.Bytes = len(content)
		remaining -= len(content)
		result.Documents = append(result.Documents, doc)
	}

	globalFile := strings.TrimSpace(opts.GlobalFile)
	if globalFile == "" {
		globalFile = "AGENTS.md"
	}
	if path, err := safeJoin(r.cfg.Storage.Root, globalFile); err != nil {
		result.Warnings = append(result.Warnings, "global AGENTS context: "+err.Error())
	} else if doc, err := readContextFile(path, globalFile, "global", ""); err == nil {
		add(doc)
	} else if !errors.Is(err, os.ErrNotExist) {
		result.Warnings = append(result.Warnings, "global AGENTS context: "+err.Error())
	}

	projectRef = strings.TrimSpace(projectRef)
	if projectRef == "" || remaining <= 0 {
		return result
	}
	project, err := r.projects.Find(projectRef)
	if err != nil {
		result.Warnings = append(result.Warnings, err.Error())
		return result
	}
	agentsFile := strings.TrimSpace(project.Authoring.AgentsFile)
	if agentsFile == "" {
		agentsFile = "AGENTS.md"
	}
	if !safeRepositoryPath(agentsFile) || !isMarkdownPath(agentsFile) {
		result.Warnings = append(result.Warnings, fmt.Sprintf("project %s agents_file must be a relative Markdown (.md) path without ..", project.ID))
		return result
	}

	workspace := strings.TrimSpace(project.Authoring.Workspace)
	if workspace == "" && strings.TrimSpace(project.GitLab.Path) == "" {
		result.Warnings = append(result.Warnings, fmt.Sprintf("project %s has neither an authoring workspace nor a GitLab path; no project AGENTS.md can be read", project.ID))
	}
	if workspace != "" {
		if !filepath.IsAbs(workspace) {
			workspace = filepath.Join(r.cfg.Storage.Root, workspace)
		}
		if doc, err := readContextFile(filepath.Join(filepath.Clean(workspace), filepath.FromSlash(agentsFile)), agentsFile, "local", project.ID); err == nil {
			add(doc)
			return result
		} else if !errors.Is(err, os.ErrNotExist) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("project %s local AGENTS context: %v", project.ID, err))
		}
	}

	if opts.RemoteFallback {
		if doc, err := r.readRemote(ctx, project, agentsFile, maxFile); err == nil {
			add(doc)
			if opts.Cache {
				_ = r.saveCache(project.ID, doc)
			}
			return result
		} else {
			result.Warnings = append(result.Warnings, fmt.Sprintf("project %s GitLab AGENTS context: %v", project.ID, err))
		}
	}
	if opts.Cache {
		if doc, err := r.loadCache(project.ID); err == nil {
			add(doc)
		} else if !errors.Is(err, os.ErrNotExist) {
			result.Warnings = append(result.Warnings, fmt.Sprintf("project %s cached AGENTS context: %v", project.ID, err))
		}
	}
	return result
}

func (r *ContextResolver) readRemote(ctx context.Context, project *domain.Project, file string, max int) (ContextDocument, error) {
	remoteName := strings.TrimSpace(project.GitLab.Remote)
	if remoteName == "" && len(r.cfg.Remotes) == 1 {
		for name := range r.cfg.Remotes {
			remoteName = name
		}
	}
	remote, ok := r.cfg.Remotes[remoteName]
	if !ok {
		return ContextDocument{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	if strings.TrimSpace(project.GitLab.Path) == "" {
		return ContextDocument{}, fmt.Errorf("GitLab path is not configured")
	}
	client, err := r.client(remote)
	if err != nil {
		return ContextDocument{}, err
	}
	raw, revision, err := client.RepositoryFile(ctx, project.GitLab.Path, file, project.Authoring.Ref, int64(max))
	if isNotFound(err) {
		// Repository paths are case-sensitive: find Agents.md or agents.md
		// when AGENTS.md is configured.
		if actual, ok := remoteCaseInsensitiveMatch(ctx, client, project, file); ok {
			file = actual
			raw, revision, err = client.RepositoryFile(ctx, project.GitLab.Path, file, project.Authoring.Ref, int64(max))
		}
	}
	if err != nil {
		if isNotFound(err) {
			return ContextDocument{}, fmt.Errorf("%s not found in %s", file, project.GitLab.Path)
		}
		return ContextDocument{}, err
	}
	doc := documentFromBytes(raw, file, "gitlab", project.ID)
	doc.Revision = strings.Trim(revision, `"`)
	if doc.Revision == "" {
		doc.Revision = contentRevision(raw)
	}
	if len(raw) > max {
		doc.Truncated = true
	}
	return doc, nil
}

func isNotFound(err error) bool {
	var apiErr *gitlabremote.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}

func remoteCaseInsensitiveMatch(ctx context.Context, client repositoryFileReader, project *domain.Project, file string) (string, bool) {
	dir, name := path.Split(file)
	entries, err := client.RepositoryTree(ctx, project.GitLab.Path, dir, project.Authoring.Ref)
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if entry.Type == "blob" && entry.Name != name && strings.EqualFold(entry.Name, name) {
			return entry.Path, true
		}
	}
	return "", false
}

// readContextFile reads a context file. When the exact name does not exist
// it accepts a file whose name differs only by case, so AGENTS.md also finds
// Agents.md on case-sensitive file systems.
func readContextFile(filePath, displayPath, source, project string) (ContextDocument, error) {
	raw, err := os.ReadFile(filePath)
	if errors.Is(err, os.ErrNotExist) {
		if actual, ok := localCaseInsensitiveMatch(filePath); ok {
			filePath = actual
			displayPath = path.Join(path.Dir(filepath.ToSlash(displayPath)), filepath.Base(actual))
			raw, err = os.ReadFile(filePath)
		}
	}
	if err != nil {
		return ContextDocument{}, err
	}
	doc := documentFromBytes(raw, filepath.ToSlash(displayPath), source, project)
	doc.Revision = contentRevision(raw)
	return doc, nil
}

func localCaseInsensitiveMatch(filePath string) (string, bool) {
	dir, name := filepath.Split(filePath)
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		if !entry.IsDir() && entry.Name() != name && strings.EqualFold(entry.Name(), name) {
			return filepath.Join(dir, entry.Name()), true
		}
	}
	return "", false
}

func documentFromBytes(raw []byte, path, source, project string) ContextDocument {
	scope := "project"
	if project == "" {
		scope = "global"
	}
	return ContextDocument{ContextMetadata: ContextMetadata{Source: source, Scope: scope, Project: project, Path: path, Bytes: len(raw)}, Content: string(raw)}
}

type cachedContext struct {
	Version  int             `json:"version"`
	SavedAt  time.Time       `json:"savedAt"`
	Document ContextDocument `json:"document"`
}

func (r *ContextResolver) cachePath(project string) string {
	sum := sha256.Sum256([]byte(project))
	return filepath.Join(r.cfg.Storage.Root, ".portfolio", "authoring", hex.EncodeToString(sum[:8])+".json")
}

func (r *ContextResolver) saveCache(project string, doc ContextDocument) error {
	path := r.cachePath(project)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	record := cachedContext{Version: 1, SavedAt: time.Now().UTC(), Document: doc}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

func (r *ContextResolver) loadCache(project string) (ContextDocument, error) {
	data, err := os.ReadFile(r.cachePath(project))
	if err != nil {
		return ContextDocument{}, err
	}
	var record cachedContext
	if err := json.Unmarshal(data, &record); err != nil {
		return ContextDocument{}, err
	}
	if record.Version != 1 || record.Document.Project != project {
		return ContextDocument{}, fmt.Errorf("invalid authoring context cache")
	}
	record.Document.Source = "cache"
	record.Document.CachedAt = record.SavedAt
	return record.Document, nil
}

func safeJoin(root, relative string) (string, error) {
	if !safeRepositoryPath(relative) {
		return "", errors.New("path must be relative and must not contain .. components")
	}
	return filepath.Join(root, filepath.FromSlash(relative)), nil
}

func safeRepositoryPath(path string) bool {
	if path == "" || filepath.IsAbs(path) {
		return false
	}
	clean := filepath.ToSlash(filepath.Clean(path))
	return clean != ".." && !strings.HasPrefix(clean, "../")
}

// isMarkdownPath limits project context files to Markdown documents. The
// workspace may point anywhere on disk (for example ../sources/api), so the
// file name is what keeps a project definition from exposing arbitrary local
// files such as keys or .env files through the LLM context.
func isMarkdownPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".md")
}

func contentRevision(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}
