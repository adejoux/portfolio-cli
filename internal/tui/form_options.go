package tui

import (
	"context"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/completion"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/portfolio-cli/internal/usercache"
)

type assigneeNamesRefreshedMsg struct {
	count int
	err   error
}

func (m Model) projectPathCandidates() []string {
	seen := map[string]string{}
	add := func(path string, includePrefixes bool) {
		path = strings.TrimSpace(strings.Trim(path, "/"))
		if path == "" {
			return
		}
		seen[strings.ToLower(path)] = path
		if !includePrefixes {
			return
		}
		parts := strings.Split(path, "/")
		for i := 1; i < len(parts); i++ {
			prefix := strings.Join(parts[:i], "/") + "/"
			key := strings.ToLower(prefix)
			if _, ok := seen[key]; !ok {
				seen[key] = prefix
			}
		}
	}
	for _, project := range m.gitlabProjects {
		add(project.PathWithNamespace, true)
	}
	for _, project := range m.projects {
		add(project.GitLab.Path, true)
	}
	if remoteCfg, ok := m.cfg.Remotes[m.remote]; ok {
		group := strings.TrimSpace(strings.Trim(remoteCfg.GroupPath, "/"))
		if group != "" {
			seen[strings.ToLower(group+"/")] = group + "/"
		}
	}
	out := sortedCandidateValues(seen)
	sort.SliceStable(out, func(i, j int) bool {
		// Prefixes first when one is the parent of another, then lexical.
		li, lj := strings.ToLower(out[i]), strings.ToLower(out[j])
		if strings.HasPrefix(lj, li) != strings.HasPrefix(li, lj) {
			return strings.HasPrefix(lj, li)
		}
		return li < lj
	})
	return out
}

func (m Model) localLabelCandidates() []string {
	snap := service.Snapshot{
		Epics: m.epics, Issues: m.issues, Projects: m.projects, Milestones: m.milestones, Index: m.portfolioIndex,
	}
	options := completion.LabelOptions(snap)
	out := make([]string, 0, len(options))
	for _, option := range options {
		out = append(out, option.Value)
	}
	return out
}

func (m Model) refreshAssigneeNamesCmd() tea.Cmd {
	cfg := m.cfg
	remoteName := strings.TrimSpace(m.remote)
	usernames := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			username := strings.TrimSpace(strings.TrimPrefix(value, "@"))
			if username == "" {
				continue
			}
			key := strings.ToLower(username)
			if _, ok := usernames[key]; !ok {
				usernames[key] = username
			}
		}
	}
	for _, item := range m.epics {
		add(item.Assignees)
	}
	for _, item := range m.issues {
		add(item.Assignees)
	}
	for _, project := range m.projects {
		add(project.Defaults.Assignees)
		add(project.Owners)
	}

	return func() tea.Msg {
		if remoteName == "" || len(usernames) == 0 {
			return assigneeNamesRefreshedMsg{}
		}
		remoteCfg, ok := cfg.Remotes[remoteName]
		if !ok || !strings.EqualFold(remoteCfg.Type, "gitlab") {
			return assigneeNamesRefreshedMsg{}
		}

		cache := usercache.NewStore(cfg.Storage.Root)
		directory, err := cache.Load(remoteName)
		if err != nil {
			directory = usercache.Directory{Version: usercache.Version, Users: map[string]usercache.User{}}
		}
		cutoff := time.Now().UTC().Add(-24 * time.Hour)
		list := make([]string, 0, len(usernames))
		for key, username := range usernames {
			if cached, ok := directory.Users[key]; ok && strings.TrimSpace(cached.Name) != "" && cached.FetchedAt.After(cutoff) {
				continue
			}
			list = append(list, username)
		}
		if len(list) == 0 {
			return assigneeNamesRefreshedMsg{}
		}

		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		sort.SliceStable(list, func(i, j int) bool {
			return strings.ToLower(list[i]) < strings.ToLower(list[j])
		})

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		resolved, err := client.LookupUsers(ctx, list)
		if err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		cached := make([]usercache.User, 0, len(resolved))
		now := time.Now().UTC()
		for _, user := range resolved {
			cached = append(cached, usercache.User{Username: user.Username, Name: user.Name, FetchedAt: now})
		}
		if err := cache.Upsert(remoteName, cached); err != nil {
			return assigneeNamesRefreshedMsg{err: err}
		}
		return assigneeNamesRefreshedMsg{count: len(cached)}
	}
}

func (m *Model) refreshAssigneeCompletionFields() {
	if m == nil || m.createForm == nil {
		return
	}
	candidates := m.localAssigneeCandidates()
	for i := range m.createForm.Fields {
		field := &m.createForm.Fields[i]
		if field.Kind != createCompletion || (field.Key != "assignees" && field.Key != "owners") {
			continue
		}
		field.Candidates = append([]createOption(nil), candidates...)
		refreshCompletion(field)
	}
}

func (m Model) localAssigneeCandidates() []createOption {
	users := map[string]usercache.User{}
	if directory, err := usercache.NewStore(m.cfg.Storage.Root).Load(m.remote); err == nil {
		users = directory.Users
	}
	snap := service.Snapshot{
		Epics: m.epics, Issues: m.issues, Projects: m.projects, Milestones: m.milestones, Users: users, Index: m.portfolioIndex,
	}
	return completionCreateOptions(completion.UserOptions(snap))
}

func (m *Model) reloadCachedAssigneeNames() {
	m.assigneeNames = map[string]string{}
	directory, err := usercache.NewStore(m.cfg.Storage.Root).Load(m.remote)
	if err != nil {
		return
	}
	for key, user := range directory.Users {
		username := strings.TrimSpace(user.Username)
		if username == "" {
			username = strings.TrimSpace(key)
		}
		if username == "" {
			continue
		}
		m.assigneeNames[strings.ToLower(username)] = strings.TrimSpace(user.Name)
	}
}

func projectOptions(items []*domain.Project, remote string, mappedOnly bool) []createOption {
	filtered := items
	if mappedOnly {
		filtered = make([]*domain.Project, 0, len(items))
		for _, project := range items {
			if project == nil || strings.TrimSpace(project.GitLab.Path) == "" {
				continue
			}
			if project.GitLab.Remote != "" && project.GitLab.Remote != remote {
				continue
			}
			filtered = append(filtered, project)
		}
	}
	options := completionCreateOptions(completion.ProjectOptions(filtered))
	// Preserve the TUI's compact ID hint while sharing canonical search/value metadata.
	for i := range options {
		if options[i].Value != "" && !strings.Contains(options[i].Label, "("+options[i].Value+")") {
			options[i].Label += "  (" + options[i].Value + ")"
		}
	}
	return options
}

func epicOptions(items []*domain.WorkItem) []createOption {
	return completionCreateOptions(completion.EpicOptions(items))
}

func milestoneOptions(items []*domain.Milestone) []createOption {
	return completionCreateOptions(completion.MilestoneOptions(items))
}

func (m Model) issueStatusOptions() []createOption {
	names := []string{"To do", "In progress", "Done", "Won't do", "Duplicate"}
	seen := map[string]bool{}
	var out []createOption
	for _, status := range m.boardStatuses {
		name := strings.TrimSpace(status.Name)
		if name == "" || seen[strings.ToLower(name)] {
			continue
		}
		seen[strings.ToLower(name)] = true
		out = append(out, createOption{Label: name, Value: name})
	}
	for _, name := range names {
		if seen[strings.ToLower(name)] {
			continue
		}
		out = append(out, createOption{Label: name, Value: name})
	}
	return out
}

func templateOptions(root, dir string) []createOption {
	return completionCreateOptions(completion.TemplateOptions(root, dir))
}

func epicIDForRef(epics []*domain.WorkItem, ref string) string {
	if ref == "" {
		return ""
	}
	for _, e := range epics {
		if e.ID == ref || e.Slug == ref || strings.EqualFold(e.Title, ref) {
			return e.ID
		}
	}
	return ""
}

func milestoneIDForRef(items []*domain.Milestone, ref string) string {
	if ref == "" {
		return ""
	}
	for _, milestone := range items {
		if milestone.ID == ref || milestone.Slug == ref || strings.EqualFold(milestone.Title, ref) {
			return milestone.ID
		}
	}
	return ""
}
