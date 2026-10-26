package tui

import (
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func (m Model) gitLabBaseURL(remoteName string) string {
	remoteName = strings.TrimSpace(remoteName)
	if remoteName == "" {
		remoteName = m.remote
	}
	rcfg, ok := m.cfg.Remotes[remoteName]
	if !ok {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(rcfg.URL), "/")
}

func (m Model) gitLabProjectURL(project *domain.Project) string {
	if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
		return ""
	}
	remoteName := project.GitLab.Remote
	if strings.TrimSpace(remoteName) == "" {
		remoteName = m.remote
	}
	base := m.gitLabBaseURL(remoteName)
	if base == "" {
		return ""
	}
	return base + "/" + strings.TrimLeft(strings.TrimSpace(project.GitLab.Path), "/")
}

func (m Model) gitLabWorkItemURL(item *domain.WorkItem, ref domain.RemoteRef) string {
	// Prefer an absolute web URL persisted from GitLab when one is available.
	if u := strings.TrimSpace(ref.URL); strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}

	iid := strings.TrimSpace(ref.IID)
	if iid == "" {
		iid = remoteIIDFromReference(ref.Reference)
	}
	if iid == "" {
		return ""
	}

	switch item.Kind {
	case domain.KindIssue:
		project := m.findProject(item.Project)
		projectURL := m.gitLabProjectURL(project)
		if projectURL == "" {
			return ""
		}
		return projectURL + "/-/issues/" + iid

	case domain.KindEpic:
		rcfg, ok := m.cfg.Remotes[m.remote]
		if !ok || strings.TrimSpace(rcfg.GroupPath) == "" {
			return ""
		}
		base := m.gitLabBaseURL(m.remote)
		if base == "" {
			return ""
		}
		return base + "/groups/" + strings.Trim(strings.TrimSpace(rcfg.GroupPath), "/") + "/-/epics/" + iid
	}

	return ""
}

func remoteIIDFromReference(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	// Supports common stored references such as "#123", "&42", "!7" and "123".
	ref = strings.TrimLeft(ref, "#&!")
	for i, r := range ref {
		if r < '0' || r > '9' {
			return ref[:i]
		}
	}
	return ref
}

func osc8(url, text string) string {
	if strings.TrimSpace(url) == "" {
		return text
	}
	return "\x1b]8;;" + url + "\x1b\\" + text + "\x1b]8;;\x1b\\"
}
