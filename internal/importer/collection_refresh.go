package importer

import (
	"context"
	"fmt"
	"strings"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

type CollectionApplyResult struct {
	ImportedMembers      int
	MissingRemoteMembers int
	LocalIDs             []string
}

func ApplyCollectionImports(
	ctx context.Context,
	cfg config.Config,
	remoteName string,
	items *markdown.Repository,
	projects *markdown.ProjectRepository,
	milestones *markdown.MilestoneRepository,
	plan portfoliosync.CollectionPlan,
	changeIDs []string,
) (CollectionApplyResult, error) {
	remoteCfg, ok := cfg.Remotes[remoteName]
	if !ok {
		return CollectionApplyResult{}, fmt.Errorf("remote %q is not configured", remoteName)
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		return CollectionApplyResult{}, err
	}
	imp := NewGitLab(client, items, projects, milestones)
	selected := make(map[string]bool, len(changeIDs))
	for _, id := range changeIDs {
		selected[id] = true
	}
	shouldApply := func(id string) bool { return len(selected) == 0 || selected[id] }

	result := CollectionApplyResult{}
	seenLocal := map[string]bool{}
	appendLocal := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seenLocal[id] {
			return
		}
		seenLocal[id] = true
		result.LocalIDs = append(result.LocalIDs, id)
	}

	for _, change := range plan.Changes {
		if !shouldApply(change.ID) {
			continue
		}
		switch change.Action {
		case portfoliosync.CollectionImport:
			var imports []Result
			var err error
			switch change.Member.Kind {
			case domain.KindEpic:
				imports, err = imp.ImportEpic(ctx, change.Member.IID, GitLabOptions{
					RemoteName: remoteName, GroupPath: remoteCfg.GroupPath, Update: true,
				})
				if err != nil {
					return result, fmt.Errorf("import collection epic &%s: %w", change.Member.IID, err)
				}
			case domain.KindIssue:
				project, _, resolveErr := ensureCollectionProject(ctx, client, projects, remoteName, remoteCfg.GroupPath, change.Member.ProjectPath)
				if resolveErr != nil {
					return result, fmt.Errorf("resolve project for %s#%s: %w", change.Member.ProjectPath, change.Member.IID, resolveErr)
				}
				imports, err = imp.ImportIssue(ctx, change.Member.IID, GitLabOptions{
					RemoteName: remoteName, GroupPath: remoteCfg.GroupPath,
					ProjectID: project.ID, ProjectPath: project.GitLab.Path, Update: true,
				})
				if err != nil {
					return result, fmt.Errorf("import collection issue %s#%s: %w", change.Member.ProjectPath, change.Member.IID, err)
				}
			default:
				return result, fmt.Errorf("unsupported collection member kind %q", change.Member.Kind)
			}
			result.ImportedMembers++
			for _, imported := range imports {
				if imported.Kind == domain.KindIssue || imported.Kind == domain.KindEpic {
					appendLocal(imported.LocalID)
				}
			}
		case portfoliosync.CollectionRemoteChange:
			appendLocal(change.Member.LocalID)
		case portfoliosync.CollectionMissingRemote:
			result.MissingRemoteMembers++
			appendLocal(change.Member.LocalID)
		case portfoliosync.CollectionBlocked:
			// A blocked member remains out of the accepted collection baseline so
			// it is proposed again after its GitLab project is mapped locally.
		}
	}
	return result, nil
}

func ensureCollectionProject(
	ctx context.Context,
	client *gitlabremote.Client,
	projects *markdown.ProjectRepository,
	remoteName string,
	groupPath string,
	projectPath string,
) (*domain.Project, bool, error) {
	projectPath = strings.Trim(strings.TrimSpace(projectPath), "/")
	if projectPath == "" {
		return nil, false, fmt.Errorf("GitLab issue has no project path")
	}
	all, err := projects.List()
	if err != nil {
		return nil, false, err
	}
	for _, project := range all {
		if strings.EqualFold(strings.Trim(project.GitLab.Path, "/"), projectPath) &&
			(strings.TrimSpace(project.GitLab.Remote) == "" || project.GitLab.Remote == remoteName) {
			return project, false, nil
		}
	}
	remote, err := client.GetProject(ctx, projectPath)
	if err != nil {
		return nil, false, err
	}
	if !projectWithinGroup(remote.PathWithNamespace, groupPath) {
		return nil, false, fmt.Errorf("GitLab project %q is outside configured group %q", remote.PathWithNamespace, groupPath)
	}
	return NewProjectGitLab(projects).ImportRemote(remoteName, remote, false)
}

func projectWithinGroup(projectPath, groupPath string) bool {
	projectPath = strings.Trim(strings.TrimSpace(projectPath), "/")
	groupPath = strings.Trim(strings.TrimSpace(groupPath), "/")
	if projectPath == "" || groupPath == "" {
		return false
	}
	return strings.EqualFold(projectPath, groupPath) || strings.HasPrefix(strings.ToLower(projectPath), strings.ToLower(groupPath)+"/")
}
