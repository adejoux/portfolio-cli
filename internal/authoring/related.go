package authoring

import (
	"strings"
	"unicode/utf8"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

// Related is what the portfolio knows about the items a work item refers to.
// The request itself only carries their IDs, which tell the model nothing.
type Related struct {
	Project   *RelatedProject   `json:"project,omitempty"`
	Parent    *RelatedEpic      `json:"parentEpic,omitempty"`
	Milestone *RelatedMilestone `json:"milestone,omitempty"`
}

type RelatedProject struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	GitLabPath  string `json:"gitlabPath,omitempty"`
}

type RelatedEpic struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	State       string   `json:"state,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Description string   `json:"description,omitempty"`
}

type RelatedMilestone struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	State       string `json:"state,omitempty"`
	StartDate   string `json:"startDate,omitempty"`
	DueDate     string `json:"dueDate,omitempty"`
	Description string `json:"description,omitempty"`
}

// Description budgets keep related items from crowding out the work item
// and the AGENTS.md context.
const (
	relatedEpicDescriptionBytes      = 6 * 1024
	relatedProjectDescriptionBytes   = 2 * 1024
	relatedMilestoneDescriptionBytes = 1024
)

type relatedResolver struct {
	items      *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
}

func newRelatedResolver(cfg config.Config) *relatedResolver {
	return &relatedResolver{
		items: markdown.New(cfg), projects: markdown.NewProjectRepository(cfg),
		milestones: markdown.NewMilestoneRepository(cfg),
	}
}

// resolve looks up the project, parent epic and milestone of req. A reference
// that cannot be found is reported as a warning and left out.
func (r *relatedResolver) resolve(req Request) (*Related, []string) {
	if r == nil {
		return nil, nil
	}
	var related Related
	var warnings []string
	if ref := strings.TrimSpace(req.Project); ref != "" {
		if project, err := r.projects.Find(ref); err == nil {
			related.Project = &RelatedProject{
				ID: project.ID, Name: project.Name, GitLabPath: project.GitLab.Path,
				Description: clip(project.Description, relatedProjectDescriptionBytes),
			}
		} else {
			warnings = append(warnings, "related project: "+err.Error())
		}
	}
	if ref := strings.TrimSpace(req.Parent); ref != "" {
		if epic, err := r.items.Find(domain.KindEpic, ref); err == nil {
			related.Parent = &RelatedEpic{
				ID: epic.ID, Title: epic.Title, State: epic.State, Labels: epic.Labels,
				Description: clip(epic.Description, relatedEpicDescriptionBytes),
			}
		} else {
			warnings = append(warnings, "related parent: "+err.Error())
		}
	}
	if ref := strings.TrimSpace(req.Milestone); ref != "" {
		if milestone, err := r.milestones.Find(ref); err == nil {
			related.Milestone = &RelatedMilestone{
				ID: milestone.ID, Title: milestone.Title, State: milestone.State,
				StartDate: milestone.StartDate, DueDate: milestone.DueDate,
				Description: clip(milestone.Description, relatedMilestoneDescriptionBytes),
			}
		} else {
			warnings = append(warnings, "related milestone: "+err.Error())
		}
	}
	if related.Project == nil && related.Parent == nil && related.Milestone == nil {
		return nil, warnings
	}
	return &related, warnings
}

// clip shortens text to at most limit bytes on a rune boundary.
func clip(text string, limit int) string {
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return strings.TrimSpace(text[:cut]) + "\n…"
}
