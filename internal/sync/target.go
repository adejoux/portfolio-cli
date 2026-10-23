package sync

import (
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

type TargetScope string

const (
	TargetScopeGroup   TargetScope = "group"
	TargetScopeProject TargetScope = "project"
)

type Target struct {
	Remote string
	Scope  TargetScope
	Path   string
}

// ResolveTarget maps a local work item to its GitLab namespace.
// Epics are always group-scoped. Issues are always project-scoped.
func ResolveTarget(cfg config.Config, remoteName string, item *domain.WorkItem, project *domain.Project) (Target, error) {
	remote, ok := cfg.Remotes[remoteName]
	if !ok {
		return Target{}, fmt.Errorf("remote %q is not configured", remoteName)
	}

	switch item.Kind {
	case domain.KindEpic:
		if strings.TrimSpace(item.Project) != "" {
			return Target{}, fmt.Errorf("epic %s is global and must not reference project %q", item.ID, item.Project)
		}
		if strings.TrimSpace(remote.GroupPath) == "" {
			return Target{}, fmt.Errorf("remote %q has no group_path configured for epics", remoteName)
		}
		return Target{Remote: remoteName, Scope: TargetScopeGroup, Path: remote.GroupPath}, nil

	case domain.KindIssue:
		if strings.TrimSpace(item.Project) == "" {
			return Target{}, fmt.Errorf("issue %s has no project", item.ID)
		}
		if project == nil || project.ID != item.Project {
			return Target{}, fmt.Errorf("issue %s project %q is not resolved", item.ID, item.Project)
		}
		if project.GitLab.Remote != "" && project.GitLab.Remote != remoteName {
			return Target{}, fmt.Errorf("project %q uses remote %q, not %q", project.ID, project.GitLab.Remote, remoteName)
		}
		if strings.TrimSpace(project.GitLab.Path) == "" {
			return Target{}, fmt.Errorf("project %q has no gitlab.path", project.ID)
		}
		return Target{Remote: remoteName, Scope: TargetScopeProject, Path: project.GitLab.Path}, nil
	default:
		return Target{}, fmt.Errorf("unsupported work item kind %q", item.Kind)
	}
}
