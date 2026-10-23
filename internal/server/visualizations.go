package server

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
)

type VisualizationsResponse struct {
	Revision   uint64                        `json:"revision"`
	Generated  time.Time                     `json:"generatedAt"`
	Items      []VisualizationItemDTO        `json:"items"`
	Relations  []VisualizationRelationDTO    `json:"relations"`
	Projects   []VisualizationGroupDTO       `json:"projects"`
	Milestones []VisualizationGroupDTO       `json:"milestones"`
	Dimensions map[string][]VisualizationBin `json:"dimensions"`
}

type VisualizationItemDTO struct {
	ID            string        `json:"id"`
	Kind          domain.Kind   `json:"kind"`
	Title         string        `json:"title"`
	State         string        `json:"state"`
	Status        string        `json:"status,omitempty"`
	Weight        *int          `json:"weight,omitempty"`
	ProjectID     string        `json:"projectId,omitempty"`
	ProjectName   string        `json:"projectName,omitempty"`
	ParentID      string        `json:"parentId,omitempty"`
	MilestoneID   string        `json:"milestoneId,omitempty"`
	MilestoneName string        `json:"milestoneName,omitempty"`
	Labels        []string      `json:"labels,omitempty"`
	Assignees     []AssigneeDTO `json:"assignees,omitempty"`
	CreatedAt     time.Time     `json:"createdAt"`
	UpdatedAt     time.Time     `json:"updatedAt"`
	URL           string        `json:"url,omitempty"`
	Closed        bool          `json:"closed"`
}

type VisualizationRelationDTO struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
}

type VisualizationGroupDTO struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	State     string `json:"state,omitempty"`
	StartDate string `json:"startDate,omitempty"`
	DueDate   string `json:"dueDate,omitempty"`
	Total     int    `json:"total"`
	Open      int    `json:"open"`
	Closed    int    `json:"closed"`
	Weight    int    `json:"weight"`
	Progress  int    `json:"progress"`
}

type VisualizationBin struct {
	Value    string `json:"value"`
	Label    string `json:"label"`
	Total    int    `json:"total"`
	Open     int    `json:"open"`
	Closed   int    `json:"closed"`
	Weight   int    `json:"weight"`
	Progress int    `json:"progress"`
}

type visualizationAccumulator struct {
	label  string
	total  int
	open   int
	closed int
	weight int
}

func visualizationClosed(item *domain.WorkItem) bool {
	return strings.EqualFold(strings.TrimSpace(item.State), "closed")
}

func visualizationWeight(item *domain.WorkItem) int {
	if item.Weight == nil {
		return 0
	}
	return *item.Weight
}

func visualizationProgress(closed, total int) int {
	if total == 0 {
		return 0
	}
	return closed * 100 / total
}

func resolveVisualizationItem(snap service.Snapshot, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || snap.Index == nil {
		return ref
	}
	if item := snap.Index.Item(ref); item != nil {
		return item.ID
	}
	return ref
}

func resolveVisualizationMilestone(snap service.Snapshot, ref string) (string, string) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", ""
	}
	if snap.Index != nil {
		if milestone := snap.Index.Milestone(ref); milestone != nil {
			return milestone.ID, milestone.Title
		}
	}
	return ref, ref
}

func projectVisualizations(cfg config.Config, snap service.Snapshot) VisualizationsResponse {
	response := VisualizationsResponse{
		Revision: snap.Revision, Generated: snap.LoadedAt,
		Dimensions: map[string][]VisualizationBin{},
	}
	projects := make(map[string]*VisualizationGroupDTO, len(snap.Projects))
	projectNames := make(map[string]string, len(snap.Projects))
	for _, project := range snap.Projects {
		group := &VisualizationGroupDTO{ID: project.ID, Label: project.Name}
		projects[project.ID] = group
		projectNames[project.ID] = project.Name
	}
	milestones := make(map[string]*VisualizationGroupDTO, len(snap.Milestones))
	for _, milestone := range snap.Milestones {
		group := &VisualizationGroupDTO{
			ID: milestone.ID, Label: milestone.Title, State: milestone.State,
			StartDate: milestone.StartDate, DueDate: milestone.DueDate,
		}
		milestones[milestone.ID] = group
	}
	dimensions := map[string]map[string]*visualizationAccumulator{}
	for _, name := range []string{"kind", "project", "milestone", "status", "state", "assignee", "label"} {
		dimensions[name] = map[string]*visualizationAccumulator{}
	}
	addDimension := func(name, value, label string, item *domain.WorkItem) {
		value = strings.TrimSpace(value)
		label = strings.TrimSpace(label)
		if value == "" {
			value = "__none__"
		}
		if label == "" {
			label = value
		}
		bin := dimensions[name][value]
		if bin == nil {
			bin = &visualizationAccumulator{label: label}
			dimensions[name][value] = bin
		}
		bin.total++
		bin.weight += visualizationWeight(item)
		if visualizationClosed(item) {
			bin.closed++
		} else {
			bin.open++
		}
	}

	all := make([]*domain.WorkItem, 0, len(snap.Epics)+len(snap.Issues))
	all = append(all, snap.Epics...)
	all = append(all, snap.Issues...)
	for _, item := range all {
		projectName := projectNames[item.Project]
		milestoneID, milestoneName := resolveVisualizationMilestone(snap, item.Milestone)
		dto := workItemDTO(cfg, snap, item)
		visual := VisualizationItemDTO{
			ID: item.ID, Kind: item.Kind, Title: item.Title,
			State: item.State, Status: item.Status, Weight: item.Weight,
			ProjectID: item.Project, ProjectName: projectName,
			ParentID:    resolveVisualizationItem(snap, item.Parent),
			MilestoneID: milestoneID, MilestoneName: milestoneName,
			Labels: append([]string(nil), item.Labels...), Assignees: dto.Assignees,
			CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt, Closed: visualizationClosed(item),
		}
		if dto.Remote != nil {
			visual.URL = dto.Remote.URL
		}
		response.Items = append(response.Items, visual)
		if visual.ParentID != "" {
			response.Relations = append(response.Relations, VisualizationRelationDTO{
				Source: visual.ParentID, Target: item.ID, Kind: "hierarchy",
			})
		}
		for _, dependency := range item.DependsOn {
			dependency = resolveVisualizationItem(snap, dependency)
			if dependency != "" {
				response.Relations = append(response.Relations, VisualizationRelationDTO{
					Source: dependency, Target: item.ID, Kind: "dependency",
				})
			}
		}
		if group := projects[item.Project]; group != nil {
			updateVisualizationGroup(group, item)
		}
		if group := milestones[milestoneID]; group != nil {
			updateVisualizationGroup(group, item)
		}
		addDimension("kind", string(item.Kind), strings.Title(string(item.Kind)), item)
		addDimension("project", item.Project, firstNonEmpty(projectName, "No project"), item)
		addDimension("milestone", milestoneID, firstNonEmpty(milestoneName, "No milestone"), item)
		addDimension("status", item.Status, firstNonEmpty(item.Status, "No status"), item)
		addDimension("state", item.State, firstNonEmpty(item.State, "No state"), item)
		if len(item.Assignees) == 0 {
			addDimension("assignee", "", "Unassigned", item)
		} else {
			for _, assignee := range item.Assignees {
				label := assignee
				for _, candidate := range dto.Assignees {
					if candidate.Username == assignee && candidate.Name != "" {
						label = candidate.Name
						break
					}
				}
				addDimension("assignee", assignee, label, item)
			}
		}
		for _, label := range item.Labels {
			addDimension("label", label, label, item)
		}
	}

	sort.SliceStable(response.Items, func(i, j int) bool {
		if response.Items[i].Kind != response.Items[j].Kind {
			return response.Items[i].Kind == domain.KindEpic
		}
		return strings.ToLower(response.Items[i].Title) < strings.ToLower(response.Items[j].Title)
	})
	response.Projects = visualizationGroups(projects)
	response.Milestones = visualizationGroups(milestones)
	for name, values := range dimensions {
		response.Dimensions[name] = visualizationBins(values)
	}
	return response
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func updateVisualizationGroup(group *VisualizationGroupDTO, item *domain.WorkItem) {
	group.Total++
	group.Weight += visualizationWeight(item)
	if visualizationClosed(item) {
		group.Closed++
	} else {
		group.Open++
	}
	group.Progress = visualizationProgress(group.Closed, group.Total)
}

func visualizationGroups(values map[string]*VisualizationGroupDTO) []VisualizationGroupDTO {
	result := make([]VisualizationGroupDTO, 0, len(values))
	for _, value := range values {
		result = append(result, *value)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return strings.ToLower(result[i].Label) < strings.ToLower(result[j].Label)
	})
	return result
}

func visualizationBins(values map[string]*visualizationAccumulator) []VisualizationBin {
	result := make([]VisualizationBin, 0, len(values))
	for value, aggregate := range values {
		result = append(result, VisualizationBin{
			Value: value, Label: aggregate.label,
			Total: aggregate.total, Open: aggregate.open, Closed: aggregate.closed,
			Weight: aggregate.weight, Progress: visualizationProgress(aggregate.closed, aggregate.total),
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Total != result[j].Total {
			return result[i].Total > result[j].Total
		}
		return strings.ToLower(result[i].Label) < strings.ToLower(result[j].Label)
	})
	return result
}

func (s *Server) handleVisualizations(w http.ResponseWriter, _ *http.Request) {
	snapshot := s.readModel.Snapshot()
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, projectVisualizations(s.cfg, snapshot))
}
