package completion

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/service"
)

// Option separates presentation/search metadata from the canonical value that
// Portfolio persists. This is the same contract used by completion UIs: labels
// may change, Value must remain stable.
type Option struct {
	Label       string `json:"label"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
	SearchText  string `json:"searchText,omitempty"`
}

type Catalog struct {
	Projects       []Option `json:"projects"`
	Epics          []Option `json:"epics"`
	Milestones     []Option `json:"milestones"`
	Labels         []Option `json:"labels"`
	Users          []Option `json:"users"`
	WorkItems      []Option `json:"workItems"`
	ProjectPaths   []Option `json:"projectPaths"`
	Statuses       []Option `json:"statuses"`
	IssueTemplates []Option `json:"issueTemplates"`
	EpicTemplates  []Option `json:"epicTemplates"`
}

func Build(snap service.Snapshot, groupPaths ...string) Catalog {
	return Catalog{
		Projects:     projectOptions(snap.Projects),
		Epics:        epicOptions(snap.Epics),
		Milestones:   milestoneOptions(snap.Milestones),
		Labels:       labelOptions(snap),
		Users:        userOptions(snap),
		WorkItems:    workItemOptions(snap),
		ProjectPaths: projectPathOptions(snap.Projects, groupPaths...),
		Statuses:     statusOptions(snap),
	}
}

// ProjectOptions exposes the canonical project completion contract to other UIs.
func ProjectOptions(items []*domain.Project) []Option { return projectOptions(items) }

// EpicOptions exposes canonical epic IDs with title/slug search metadata.
func EpicOptions(items []*domain.WorkItem) []Option { return epicOptions(items) }

// MilestoneOptions exposes canonical milestone IDs with title/slug/state search metadata.
func MilestoneOptions(items []*domain.Milestone) []Option { return milestoneOptions(items) }

// LabelOptions returns the merged label vocabulary for a snapshot.
func LabelOptions(snap service.Snapshot) []Option { return labelOptions(snap) }

// UserOptions returns canonical usernames enriched with cached GitLab display names.
func UserOptions(snap service.Snapshot) []Option { return userOptions(snap) }

// WorkItemOptions returns issue/epic IDs suitable for dependency completion.
func WorkItemOptions(snap service.Snapshot) []Option { return workItemOptions(snap) }

// ProjectPathOptions returns known GitLab paths and useful prefixes.
func ProjectPathOptions(projects []*domain.Project, groupPaths ...string) []Option {
	return projectPathOptions(projects, groupPaths...)
}

// StatusOptions returns observed and default issue statuses.
func StatusOptions(snap service.Snapshot) []Option { return statusOptions(snap) }

func projectOptions(items []*domain.Project) []Option {
	out := make([]Option, 0, len(items))
	for _, p := range items {
		if p == nil || strings.TrimSpace(p.ID) == "" {
			continue
		}
		label := strings.TrimSpace(p.Name)
		if label == "" {
			label = p.ID
		}
		out = append(out, Option{
			Label:       label,
			Value:       p.ID,
			Description: strings.TrimSpace(p.GitLab.Path),
			SearchText:  joinSearch(p.Name, p.ID, p.GitLab.Path),
		})
	}
	sortOptions(out)
	return out
}

func epicOptions(items []*domain.WorkItem) []Option {
	out := make([]Option, 0, len(items))
	for _, item := range items {
		if item == nil || strings.TrimSpace(item.ID) == "" {
			continue
		}
		out = append(out, Option{
			Label:       fallback(item.Title, item.ID),
			Value:       item.ID,
			Description: item.Slug,
			SearchText:  joinSearch(item.ID, item.Slug, item.Title),
		})
	}
	sortOptions(out)
	return out
}

func milestoneOptions(items []*domain.Milestone) []Option {
	out := make([]Option, 0, len(items))
	for _, milestone := range items {
		if milestone == nil || strings.TrimSpace(milestone.ID) == "" {
			continue
		}
		out = append(out, Option{
			Label:       fallback(milestone.Title, milestone.ID),
			Value:       milestone.ID,
			Description: strings.TrimSpace(milestone.State),
			SearchText:  joinSearch(milestone.ID, milestone.Slug, milestone.Title, milestone.State),
		})
	}
	sortOptions(out)
	return out
}

func labelOptions(snap service.Snapshot) []Option {
	seen := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			key := strings.ToLower(value)
			if _, exists := seen[key]; !exists {
				seen[key] = value
			}
		}
	}
	if snap.Index != nil {
		add(snap.Index.Labels())
	}
	for _, item := range snap.Epics {
		if item != nil {
			add(item.Labels)
		}
	}
	for _, item := range snap.Issues {
		if item != nil {
			add(item.Labels)
		}
	}
	for _, project := range snap.Projects {
		if project != nil {
			add(project.Defaults.Labels)
		}
	}
	out := make([]Option, 0, len(seen))
	for _, value := range seen {
		out = append(out, Option{Label: value, Value: value, SearchText: value})
	}
	sortOptions(out)
	return out
}

func userOptions(snap service.Snapshot) []Option {
	usernames := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			username := strings.TrimSpace(strings.TrimPrefix(value, "@"))
			if username == "" {
				continue
			}
			key := strings.ToLower(username)
			if _, exists := usernames[key]; !exists {
				usernames[key] = username
			}
		}
	}
	if snap.Index != nil {
		add(snap.Index.Assignees())
	}
	for _, item := range snap.Epics {
		if item != nil {
			add(item.Assignees)
		}
	}
	for _, item := range snap.Issues {
		if item != nil {
			add(item.Assignees)
		}
	}
	for _, project := range snap.Projects {
		if project == nil {
			continue
		}
		add(project.Defaults.Assignees)
		add(project.Owners)
	}
	for key, user := range snap.Users {
		username := strings.TrimSpace(user.Username)
		if username == "" {
			continue
		}
		normalized := strings.ToLower(key)
		if normalized == "" {
			normalized = strings.ToLower(username)
		}
		if _, exists := usernames[normalized]; !exists {
			usernames[normalized] = username
		}
	}

	out := make([]Option, 0, len(usernames))
	for key, username := range usernames {
		name := ""
		if user, ok := snap.Users[key]; ok {
			name = strings.TrimSpace(user.Name)
		}
		label := "@" + username
		description := ""
		searchText := username
		if name != "" && !strings.EqualFold(name, username) {
			label = name
			description = "@" + username
			searchText = joinSearch(name, username)
		}
		out = append(out, Option{Label: label, Value: username, Description: description, SearchText: searchText})
	}
	sortOptions(out)
	return out
}

func workItemOptions(snap service.Snapshot) []Option {
	items := make([]*domain.WorkItem, 0, len(snap.Epics)+len(snap.Issues))
	items = append(items, snap.Epics...)
	items = append(items, snap.Issues...)
	out := make([]Option, 0, len(items))
	for _, item := range items {
		if item == nil || strings.TrimSpace(item.ID) == "" {
			continue
		}
		description := string(item.Kind)
		if item.Project != "" {
			description += " · " + item.Project
		}
		out = append(out, Option{
			Label:       fallback(item.Title, item.ID),
			Value:       item.ID,
			Description: description,
			SearchText:  joinSearch(item.ID, item.Slug, item.Title, item.Project, string(item.Kind)),
		})
	}
	sortOptions(out)
	return out
}

func projectPathOptions(projects []*domain.Project, groupPaths ...string) []Option {
	seen := map[string]string{}
	for _, project := range projects {
		if project == nil {
			continue
		}
		path := strings.Trim(strings.TrimSpace(project.GitLab.Path), "/")
		if path == "" {
			continue
		}
		parts := strings.Split(path, "/")
		for i := 1; i <= len(parts); i++ {
			value := strings.Join(parts[:i], "/")
			if i < len(parts) {
				value += "/"
			}
			key := strings.ToLower(value)
			if _, exists := seen[key]; !exists {
				seen[key] = value
			}
		}
	}
	for _, groupPath := range groupPaths {
		groupPath = strings.Trim(strings.TrimSpace(groupPath), "/")
		if groupPath == "" {
			continue
		}
		value := groupPath + "/"
		key := strings.ToLower(value)
		if _, exists := seen[key]; !exists {
			seen[key] = value
		}
	}
	out := make([]Option, 0, len(seen))
	for _, value := range seen {
		out = append(out, Option{Label: value, Value: value, SearchText: value})
	}
	sortOptions(out)
	return out
}

func statusOptions(snap service.Snapshot) []Option {
	seen := map[string]string{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; !exists {
			seen[key] = value
		}
	}
	for _, item := range snap.Issues {
		if item != nil {
			add(item.Status)
		}
	}
	for _, value := range []string{"To do", "In progress", "Done", "Won't do", "Duplicate"} {
		add(value)
	}
	out := make([]Option, 0, len(seen))
	for _, value := range seen {
		out = append(out, Option{Label: value, Value: value, SearchText: value})
	}
	sortOptions(out)
	return out
}

// TemplateOptions mirrors the TUI template picker and returns template names
// without the .md extension.
func TemplateOptions(root, dir string) []Option {
	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		return []Option{}
	}
	out := make([]Option, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".md" {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		out = append(out, Option{Label: name, Value: name, SearchText: name})
	}
	sortOptions(out)
	return out
}

func fallback(primary, secondary string) string {
	if value := strings.TrimSpace(primary); value != "" {
		return value
	}
	return strings.TrimSpace(secondary)
}

func joinSearch(values ...string) string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return strings.Join(out, " ")
}

func sortOptions(options []Option) {
	sort.SliceStable(options, func(i, j int) bool {
		li, lj := strings.ToLower(options[i].Label), strings.ToLower(options[j].Label)
		if li == lj {
			return strings.ToLower(options[i].Value) < strings.ToLower(options[j].Value)
		}
		return li < lj
	})
}
