package importer

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
	"github.com/example/portfolio-cli/internal/service"
)

type ProjectGitLabImporter struct {
	repo *markdown.ProjectRepository
}

func NewProjectGitLab(repo *markdown.ProjectRepository) *ProjectGitLabImporter {
	return &ProjectGitLabImporter{repo: repo}
}

func (i *ProjectGitLabImporter) ImportRemote(remoteName string, remote gitlabremote.Project, update bool) (*domain.Project, bool, error) {
	if i.repo == nil {
		return nil, false, fmt.Errorf("project repository is not configured")
	}
	path := strings.TrimSpace(remote.PathWithNamespace)
	if path == "" {
		return nil, false, fmt.Errorf("GitLab project has no path_with_namespace")
	}

	all, err := i.repo.List()
	if err != nil {
		return nil, false, err
	}

	var existing *domain.Project
	for _, project := range all {
		if strings.EqualFold(strings.TrimSpace(project.GitLab.Path), path) &&
			(strings.TrimSpace(project.GitLab.Remote) == "" || project.GitLab.Remote == remoteName) {
			existing = project
			break
		}
	}
	if existing != nil && !update {
		return existing, false, nil
	}

	created := existing == nil
	project := existing
	if project == nil {
		id := uniqueImportedProjectID(service.Slug(remote.Path), remote.ID, all)
		if id == "" {
			id = uniqueImportedProjectID(service.Slug(remote.Name), remote.ID, all)
		}
		if id == "" {
			return nil, false, fmt.Errorf("cannot derive local project ID for %q", path)
		}
		now := time.Now().UTC()
		project = &domain.Project{ID: id, CreatedAt: now}
	}

	project.Name = strings.TrimSpace(remote.Name)
	if project.Name == "" {
		project.Name = strings.TrimSpace(remote.Path)
	}
	if project.Name == "" {
		project.Name = path
	}
	project.Description = remote.Description
	project.GitLab = domain.ProjectGitLab{Remote: remoteName, Path: path}
	project.UpdatedAt = time.Now().UTC()

	if err := i.repo.Save(project); err != nil {
		return nil, false, err
	}
	return project, created, nil
}

func uniqueImportedProjectID(base string, remoteID int, existing []*domain.Project) string {
	base = strings.Trim(strings.TrimSpace(base), "-")
	if base == "" {
		return ""
	}
	used := map[string]bool{}
	for _, project := range existing {
		used[project.ID] = true
	}
	if !used[base] {
		return base
	}
	suffix := strconv.Itoa(remoteID)
	if suffix == "0" {
		suffix = "gitlab"
	}
	candidate := base + "-" + suffix
	if !used[candidate] {
		return candidate
	}
	for n := 2; ; n++ {
		candidate = fmt.Sprintf("%s-%s-%d", base, suffix, n)
		if !used[candidate] {
			return candidate
		}
	}
}
