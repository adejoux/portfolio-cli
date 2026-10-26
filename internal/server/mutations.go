package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/service"
)

func decodeJSONBody(r *http.Request, out any) error {
	if r.Body == nil {
		return nil
	}
	const maxBody = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return err
	}
	if len(raw) > maxBody {
		return errors.New("request body is too large")
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	// Requiring a JSON media type keeps cross-site "simple" requests
	// (text/plain, form posts) from ever reaching a mutation handler.
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("Content-Type must be application/json")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("request body must contain one JSON document")
		}
		return err
	}
	return nil
}

func (s *Server) checkIfMatch(w http.ResponseWriter, r *http.Request) bool {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" || raw == "*" {
		return true
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	expected, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "If-Match must contain a portfolio revision")
		return false
	}
	current := s.readModel.Snapshot().Revision
	if expected != current {
		w.Header().Set("ETag", fmt.Sprintf(`"%d"`, current))
		writeJSON(w, http.StatusConflict, map[string]any{
			"type":            "about:blank",
			"title":           "Portfolio revision conflict",
			"status":          http.StatusConflict,
			"detail":          fmt.Sprintf("portfolio revision is %d, request was based on %d", current, expected),
			"currentRevision": current,
		})
		return false
	}
	return true
}

func writeJSONRevision(w http.ResponseWriter, status int, revision uint64, value any) {
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, revision))
	w.Header().Set("X-Portfolio-Revision", strconv.FormatUint(revision, 10))
	writeJSON(w, status, value)
}

func (s *Server) reloadAndPublish(r *http.Request, eventType string, data map[string]any) (service.Snapshot, error) {
	snapshot, err := s.readModel.Load(r.Context())
	if err != nil {
		s.events.publish(Event{
			Type: "portfolio.reload_failed",
			Data: map[string]any{"error": err.Error(), "source": "api"},
		})
		return service.Snapshot{}, err
	}
	if s.watcher != nil {
		if err := s.watcher.markCurrent(); err != nil {
			s.opts.Logger.Printf("advance watcher fingerprint: %v", err)
		}
	}
	if data == nil {
		data = map[string]any{}
	}
	data["source"] = "api"
	s.events.publish(Event{Type: eventType, Revision: snapshot.Revision, Data: data})
	s.events.publish(Event{
		Type: "portfolio.changed", Revision: snapshot.Revision,
		Data: map[string]any{
			"source": "api",
			"event":  eventType,
			"epics":  len(snapshot.Epics), "issues": len(snapshot.Issues),
			"projects": len(snapshot.Projects), "milestones": len(snapshot.Milestones),
		},
	})
	return snapshot, nil
}

func writeMutationError(w http.ResponseWriter, err error) {
	if err == nil {
		return
	}
	status := http.StatusBadRequest
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "not found") {
		status = http.StatusNotFound
	}
	if strings.Contains(msg, "already exists") || strings.Contains(msg, "is in use") {
		status = http.StatusConflict
	}
	writeProblem(w, status, err.Error())
}

func (s *Server) handleCreateIssue(w http.ResponseWriter, r *http.Request) {
	s.handleCreateWorkItem(w, r, domain.KindIssue)
}

func (s *Server) handleCreateEpic(w http.ResponseWriter, r *http.Request) {
	s.handleCreateWorkItem(w, r, domain.KindEpic)
}

func (s *Server) handleCreateWorkItem(w http.ResponseWriter, r *http.Request, kind domain.Kind) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input CreateWorkItemRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	item, err := s.service.Create(service.CreateInput{
		Kind: kind, Title: input.Title, Project: input.Project,
		Parent: input.Parent, Milestone: input.Milestone, Template: input.Template,
		Description: input.Description, Status: input.Status, Weight: input.Weight, Labels: input.Labels,
		Assignees: input.Assignees, DependsOn: input.DependsOn,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	eventType := string(kind) + ".created"
	snapshot, err := s.reloadAndPublish(r, eventType, map[string]any{"id": item.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snapshot.Index != nil {
		if current := snapshot.Index.Item(item.ID); current != nil {
			item = current
		}
	}
	writeJSONRevision(w, http.StatusCreated, snapshot.Revision, workItemDTO(s.cfg, snapshot, item))
}

func (s *Server) handlePatchIssue(w http.ResponseWriter, r *http.Request) {
	s.handlePatchWorkItem(w, r, domain.KindIssue)
}

func (s *Server) handlePatchEpic(w http.ResponseWriter, r *http.Request) {
	s.handlePatchWorkItem(w, r, domain.KindEpic)
}

func (s *Server) handlePatchWorkItem(w http.ResponseWriter, r *http.Request, kind domain.Kind) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input PatchWorkItemRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	item, err := s.service.UpdateWorkItem(kind, r.PathValue("id"), service.UpdateWorkItemInput{
		Title: input.Title, Project: input.Project, Parent: input.Parent,
		Milestone: input.Milestone, Description: input.Description,
		State: input.State, Status: input.Status, Weight: input.Weight.Value, WeightSet: input.Weight.Set, Labels: input.Labels,
		Assignees: input.Assignees, DependsOn: input.DependsOn,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}

	fields := patchedWorkItemFields(input)
	snapshot, err := s.reloadAndPublish(r, string(kind)+".updated", map[string]any{
		"id": item.ID, "fields": fields,
	})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	if snapshot.Index != nil {
		if current := snapshot.Index.Item(item.ID); current != nil {
			item = current
		}
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, workItemDTO(s.cfg, snapshot, item))
}

func patchedWorkItemFields(input PatchWorkItemRequest) []string {
	var fields []string
	if input.Title != nil {
		fields = append(fields, "title")
	}
	if input.Project != nil {
		fields = append(fields, "project")
	}
	if input.Parent != nil {
		fields = append(fields, "parent")
	}
	if input.Milestone != nil {
		fields = append(fields, "milestone")
	}
	if input.Description != nil {
		fields = append(fields, "description")
	}
	if input.State != nil {
		fields = append(fields, "state")
	}
	if input.Status != nil {
		fields = append(fields, "status")
	}
	if input.Weight.Set {
		fields = append(fields, "weight")
	}
	if input.Labels != nil {
		fields = append(fields, "labels")
	}
	if input.Assignees != nil {
		fields = append(fields, "assignees")
	}
	if input.DependsOn != nil {
		fields = append(fields, "dependsOn")
	}
	return fields
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input CreateProjectRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	project, err := s.service.CreateProject(service.CreateProjectInput{
		ID: input.ID, Name: input.Name, Description: input.Description,
		Remote: input.Remote, GitLabPath: input.GitLabPath,
		IssueTemplate: input.IssueTemplate, Labels: input.Labels,
		Owners: input.Owners, Assignees: input.Assignees,
		Workspace: input.Workspace, AgentsFile: input.AgentsFile, AuthoringRef: input.AuthoringRef,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "project.created", map[string]any{"id": project.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusCreated, snapshot.Revision, projectDTO(s.cfg, snapshot.Remote, project))
}

func (s *Server) handlePatchProject(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input PatchProjectRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	project, err := s.service.UpdateProject(r.PathValue("id"), service.UpdateProjectInput{
		Name: input.Name, Description: input.Description, Remote: input.Remote,
		GitLabPath: input.GitLabPath, IssueTemplate: input.IssueTemplate,
		Labels: input.Labels, Owners: input.Owners, Assignees: input.Assignees,
		Workspace: input.Workspace, AgentsFile: input.AgentsFile, AuthoringRef: input.AuthoringRef,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "project.updated", map[string]any{"id": project.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, projectDTO(s.cfg, snapshot.Remote, project))
}

func (s *Server) handleDeleteIssue(w http.ResponseWriter, r *http.Request) {
	s.handleDeleteWorkItem(w, r, domain.KindIssue)
}

func (s *Server) handleDeleteEpic(w http.ResponseWriter, r *http.Request) {
	s.handleDeleteWorkItem(w, r, domain.KindEpic)
}

// handleDeleteWorkItem moves a work item to the trash. GitLab is unchanged.
func (s *Server) handleDeleteWorkItem(w http.ResponseWriter, r *http.Request, kind domain.Kind) {
	if !s.checkIfMatch(w, r) {
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}
	result, err := s.service.DeleteWorkItem(kind, r.PathValue("id"))
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, string(kind)+".deleted", map[string]any{"id": result.Item.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, map[string]any{
		"deleted":             true,
		"id":                  result.Item.ID,
		"detachedChildren":    len(result.Children),
		"removedDependencies": len(result.Dependents),
	})
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	project, err := s.service.DeleteProject(r.PathValue("id"))
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "project.deleted", map[string]any{"id": project.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, map[string]any{
		"deleted": true,
		"id":      project.ID,
		"kind":    "project",
	})
}

func (s *Server) handleCreateMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input CreateMilestoneRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	milestone, err := s.service.CreateMilestone(service.CreateMilestoneInput{
		ID: input.ID, Slug: input.Slug, Title: input.Title, State: input.State,
		StartDate: input.StartDate, DueDate: input.DueDate, Description: input.Description,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "milestone.created", map[string]any{"id": milestone.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusCreated, snapshot.Revision, milestoneDTO(s.cfg, snapshot.Remote, milestone))
}

func (s *Server) handlePatchMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input PatchMilestoneRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	milestone, err := s.service.UpdateMilestone(r.PathValue("id"), service.UpdateMilestoneInput{
		Slug: input.Slug, Title: input.Title, State: input.State,
		StartDate: input.StartDate, DueDate: input.DueDate, Description: input.Description,
	})
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "milestone.updated", map[string]any{"id": milestone.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, milestoneDTO(s.cfg, snapshot.Remote, milestone))
}

func (s *Server) handleDeleteMilestone(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}

	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}

	milestone, err := s.service.DeleteMilestone(r.PathValue("id"))
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "milestone.deleted", map[string]any{"id": milestone.ID})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, map[string]any{
		"deleted": true,
		"id":      milestone.ID,
		"kind":    "milestone",
	})
}
