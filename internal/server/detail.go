package server

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

// workItemDetailDTO deliberately re-reads the Markdown body from disk instead of
// trusting the graph/read-model copy. A node click therefore sees the current
// file content even when an editor write happened before the filesystem watcher
// has advanced the portfolio revision.
func (s *Server) workItemDetailDTO(ctx context.Context, snap service.Snapshot, item *domain.WorkItem) WorkItemDTO {
	dto := workItemDTO(s.cfg, snap, item)

	if body, err := readMarkdownBody(item.Path); err == nil {
		dto.Content = body
		dto.Description = body // backward-compatible alias for older frontends.
		dto.ContentSource = "markdown"
		if strings.TrimSpace(body) != "" {
			return dto
		}
	} else if strings.TrimSpace(item.Path) != "" {
		dto.ContentError = fmt.Sprintf("read markdown: %v", err)
	}

	// The read model may contain content even if the path is unavailable.
	if strings.TrimSpace(item.Description) != "" {
		dto.Content = item.Description
		dto.Description = item.Description
		dto.ContentSource = "read-model"
		return dto
	}

	// Old imports can legitimately have an empty local body. In that case,
	// fetch the linked GitLab work item as a display-only fallback. This does
	// not mutate Markdown or the sync baseline.
	remoteName, ref, ok := detailRemoteRef(snap, item)
	if !ok {
		if dto.ContentSource == "" {
			dto.ContentSource = "empty"
		}
		return dto
	}
	remoteCfg, ok := s.cfg.Remotes[remoteName]
	if !ok {
		dto.ContentSource = "empty"
		return dto
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		dto.ContentSource = "empty"
		dto.ContentError = appendContentError(dto.ContentError, "GitLab fallback: "+err.Error())
		return dto
	}
	remoteItem, err := s.fetchRemoteDetail(ctx, snap, item, remoteName, ref, client)
	if err != nil {
		dto.ContentSource = "empty"
		dto.ContentError = appendContentError(dto.ContentError, "GitLab fallback: "+err.Error())
		return dto
	}
	if len(remoteItem.AssigneeDetails) > 0 {
		users := make([]usercache.User, 0, len(remoteItem.AssigneeDetails))
		for _, assignee := range remoteItem.AssigneeDetails {
			users = append(users, usercache.User{Username: assignee.Username, Name: assignee.Name})
		}
		if s.userCache != nil {
			_ = s.userCache.Upsert(remoteName, users)
		}
		dto.Assignees = make([]AssigneeDTO, 0, len(remoteItem.AssigneeDetails))
		for _, assignee := range remoteItem.AssigneeDetails {
			dto.Assignees = append(dto.Assignees, AssigneeDTO{Username: assignee.Username, Name: assignee.Name})
		}
	}
	dto.Content = remoteItem.Description
	dto.Description = remoteItem.Description
	if strings.TrimSpace(remoteItem.Description) != "" {
		dto.ContentSource = "gitlab"
	} else {
		dto.ContentSource = "empty"
	}
	return dto
}

func (s *Server) fetchRemoteDetail(
	ctx context.Context,
	snap service.Snapshot,
	item *domain.WorkItem,
	remoteName string,
	ref domain.RemoteRef,
	client *gitlabremote.Client,
) (gitlabremote.WorkItem, error) {
	var firstErr error
	if strings.TrimSpace(ref.ID) != "" {
		remoteItem, err := client.Get(ctx, ref.ID)
		if err == nil {
			return remoteItem, nil
		}
		firstErr = err
	}

	iid := strings.TrimSpace(ref.IID)
	if iid == "" {
		iid = remoteIIDFromReference(ref.Reference)
	}
	if iid == "" {
		if firstErr != nil {
			return gitlabremote.WorkItem{}, firstErr
		}
		return gitlabremote.WorkItem{}, fmt.Errorf("remote mapping has no IID")
	}

	namespace := ""
	switch item.Kind {
	case domain.KindIssue:
		if snap.Index != nil {
			if project := snap.Index.Project(item.Project); project != nil {
				namespace = strings.TrimSpace(project.GitLab.Path)
			}
		}
	case domain.KindEpic:
		if cfg, ok := s.cfg.Remotes[remoteName]; ok {
			namespace = strings.TrimSpace(cfg.GroupPath)
		}
	}
	if namespace == "" {
		if firstErr != nil {
			return gitlabremote.WorkItem{}, firstErr
		}
		return gitlabremote.WorkItem{}, fmt.Errorf("cannot resolve GitLab namespace for %s %s", item.Kind, item.ID)
	}

	remoteItem, err := client.GetByIID(ctx, namespace, iid)
	if err != nil && firstErr != nil {
		return gitlabremote.WorkItem{}, fmt.Errorf("by ID: %v; by IID: %w", firstErr, err)
	}
	return remoteItem, err
}

func detailRemoteRef(snap service.Snapshot, item *domain.WorkItem) (string, domain.RemoteRef, bool) {
	if item == nil || len(item.Remotes) == 0 {
		return "", domain.RemoteRef{}, false
	}
	if remoteName := strings.TrimSpace(snap.Remote); remoteName != "" {
		if ref, ok := item.Remotes[remoteName]; ok && strings.TrimSpace(ref.ID) != "" {
			return remoteName, ref, true
		}
	}
	names := make([]string, 0, len(item.Remotes))
	for name, ref := range item.Remotes {
		if strings.TrimSpace(ref.ID) != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		return name, item.Remotes[name], true
	}
	return "", domain.RemoteRef{}, false
}

// readMarkdownBody parses the body after YAML front matter using delimiter
// lines, not a substring split. This allows Markdown content itself to contain
// horizontal rules (`---`) without truncating the displayed body.
func readMarkdownBody(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", fmt.Errorf("work item has no Markdown path")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	text = strings.TrimPrefix(text, "\uFEFF")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		// Be permissive for hand-authored legacy files without front matter.
		return strings.TrimSpace(text), nil
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) != "---" {
			continue
		}
		body := strings.Join(lines[i+1:], "\n")
		return strings.TrimSpace(body), nil
	}
	return "", fmt.Errorf("missing closing YAML front matter delimiter")
}

func appendContentError(existing, next string) string {
	existing = strings.TrimSpace(existing)
	next = strings.TrimSpace(next)
	switch {
	case existing == "":
		return next
	case next == "":
		return existing
	default:
		return existing + "; " + next
	}
}
