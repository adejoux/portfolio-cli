package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/fsutil"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

// The list of the group's GitLab projects feeds the project import browser
// and the GitLab path completion. It is kept on disk so that a new session
// does not have to read the whole group before a project can be imported,
// and refreshed in the background once it is older than projectCacheTTL.
const projectCacheTTL = 24 * time.Hour

// projectSearchDelay is how long typing must pause before the GitLab path
// field asks GitLab for projects that the list does not hold yet.
const projectSearchDelay = 300 * time.Millisecond

// projectSearchMinLength is the shortest last path segment searched.
const projectSearchMinLength = 3

type projectCacheFile struct {
	Version   int                    `json:"version"`
	Remote    string                 `json:"remote"`
	GroupPath string                 `json:"groupPath"`
	SavedAt   time.Time              `json:"savedAt"`
	Projects  []gitlabremote.Project `json:"projects"`
}

func projectCachePath(root, remote string) string {
	return filepath.Join(root, ".portfolio", "cache", "gitlab-projects", remote+".json")
}

func loadProjectCache(root, remote, groupPath string) (projectCacheFile, bool) {
	data, err := os.ReadFile(projectCachePath(root, remote))
	if err != nil {
		return projectCacheFile{}, false
	}
	var cache projectCacheFile
	if json.Unmarshal(data, &cache) != nil || cache.Version != 1 || cache.Remote != remote || cache.GroupPath != groupPath {
		return projectCacheFile{}, false
	}
	return cache, true
}

func saveProjectCache(root, remote, groupPath string, projects []gitlabremote.Project, now time.Time) error {
	path := projectCachePath(root, remote)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(projectCacheFile{Version: 1, Remote: remote, GroupPath: groupPath, SavedAt: now.UTC(), Projects: projects})
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, data, 0o600)
}

// loadProjectCacheFromDisk restores the project list saved by an earlier
// session.
func (m *Model) loadProjectCacheFromDisk() {
	remoteCfg, ok := m.cfg.Remotes[m.remote]
	if !ok {
		return
	}
	if cache, ok := loadProjectCache(m.cfg.Storage.Root, m.remote, remoteCfg.GroupPath); ok {
		m.gitlabProjects = cache.Projects
		m.projectCacheSavedAt = cache.SavedAt
	}
}

func (m Model) projectListFresh(now time.Time) bool {
	return !m.projectCacheSavedAt.IsZero() && now.Sub(m.projectCacheSavedAt) < projectCacheTTL
}

// refreshProjectListCmd reloads the group's project list in the background
// unless it is fresh or already loading. force ignores the age of the list.
func (m *Model) refreshProjectListCmd(force bool) tea.Cmd {
	if m.remote == "" || m.projectListLoading || (!force && m.projectListFresh(time.Now())) {
		return nil
	}
	m.projectListLoading = true
	return m.loadGitLabProjectsCmd()
}

// applyProjectList installs a new project list: the path completion of an
// open project form and an open import browser are updated in place.
func (m *Model) applyProjectList(projects []gitlabremote.Project, savedAt time.Time) {
	m.gitlabProjects = projects
	m.projectCacheSavedAt = savedAt
	m.refreshProjectPathCompletion()
	if im := m.projectImport; im != nil {
		query, cursor, searching, facets := im.Query, im.Cursor, im.Searching, im.Facets
		m.openProjectImportBrowser()
		m.projectImport.Query, m.projectImport.Searching, m.projectImport.Facets = query, searching, facets
		m.projectImport.rebuild()
		m.projectImport.Cursor = min(cursor, max(0, len(m.projectImport.Visible)-1))
	}
}

// mergeProjects adds search results to the project list without saving them:
// the list on disk stays a complete snapshot of the group.
func (m *Model) mergeProjects(found []gitlabremote.Project) {
	known := make(map[string]bool, len(m.gitlabProjects))
	for _, project := range m.gitlabProjects {
		known[strings.ToLower(project.PathWithNamespace)] = true
	}
	for _, project := range found {
		if !known[strings.ToLower(project.PathWithNamespace)] {
			m.gitlabProjects = append(m.gitlabProjects, project)
		}
	}
	m.refreshProjectPathCompletion()
}

// projectPathField returns the GitLab path field of an open project form.
func (m Model) projectPathField() *createField {
	f := m.createForm
	if f == nil || !f.Project {
		return nil
	}
	for i := range f.Fields {
		if key := f.Fields[i].Key; key == "path" || key == "gitlab_path" {
			return &f.Fields[i]
		}
	}
	return nil
}

func (m *Model) refreshProjectPathCompletion() {
	field := m.projectPathField()
	if field == nil {
		return
	}
	field.Candidates = pathCompletionField(field.Key, field.Label, field.Hint, m.projectPathCandidates()).Candidates
	refreshCompletion(field)
}

type projectSearchTickMsg struct {
	seq   int
	query string
}

type projectSearchMsg struct {
	query    string
	projects []gitlabremote.Project
	err      error
}

// scheduleProjectSearch asks GitLab for projects matching the path being
// typed when the list holds none, once typing pauses.
func (m *Model) scheduleProjectSearch() tea.Cmd {
	field := m.projectPathField()
	if field == nil || m.remote == "" {
		return nil
	}
	value := strings.Trim(strings.TrimSpace(field.Input.Value()), "/")
	segments := strings.Split(value, "/")
	query := segments[len(segments)-1]
	if len([]rune(query)) < projectSearchMinLength || len(field.Suggestions) > 0 || m.projectSearched[strings.ToLower(query)] {
		return nil
	}
	m.projectSearchSeq++
	seq := m.projectSearchSeq
	return tea.Tick(projectSearchDelay, func(time.Time) tea.Msg { return projectSearchTickMsg{seq: seq, query: query} })
}

func (m Model) searchProjectsCmd(query string) tea.Cmd {
	remoteCfg, ok := m.cfg.Remotes[m.remote]
	if !ok {
		return nil
	}
	return func() tea.Msg {
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			return projectSearchMsg{query: query, err: err}
		}
		projects, err := client.SearchGroupProjects(context.Background(), remoteCfg.GroupPath, query, 20)
		return projectSearchMsg{query: query, projects: projects, err: err}
	}
}

func (m Model) handleProjectSearchTick(msg projectSearchTickMsg) (tea.Model, tea.Cmd) {
	if msg.seq != m.projectSearchSeq || m.projectPathField() == nil {
		return m, nil
	}
	if m.projectSearched == nil {
		m.projectSearched = map[string]bool{}
	}
	m.projectSearched[strings.ToLower(msg.query)] = true
	m.status = "Searching GitLab projects for " + msg.query + "…"
	return m, m.searchProjectsCmd(msg.query)
}

func (m Model) handleProjectSearch(msg projectSearchMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.logError("GitLab project search failed", msg.err, "query", msg.query)
		m.status = "GitLab project search failed; type the full path"
		return m, nil
	}
	m.mergeProjects(msg.projects)
	if m.createForm != nil {
		m.status = m.createForm.Title
	}
	return m, nil
}

func formatProjectListAge(savedAt time.Time) string {
	if savedAt.IsZero() {
		return "never"
	}
	age := time.Since(savedAt)
	switch {
	case age < time.Minute:
		return "just now"
	case age < time.Hour:
		return fmt.Sprintf("%d min ago", int(age.Minutes()))
	case age < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(age.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(age.Hours()/24))
}
