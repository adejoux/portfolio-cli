package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/authoring"
)

func (s *Server) handleLLMStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.llmStatus)
}

func (s *Server) handleLLMContext(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.authoring.Context(r.Context(), strings.TrimSpace(r.URL.Query().Get("project"))))
}

func (s *Server) handleLLMDraft(w http.ResponseWriter, r *http.Request) {
	if !s.llmStatus.Available {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"type": "about:blank", "title": "LLM assistance unavailable",
			"status": http.StatusServiceUnavailable, "detail": s.llmStatus.Reason,
		})
		return
	}
	var input LLMDraftRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := s.authoring.DraftResult(r.Context(), authoring.Request{
		Mode: input.Mode, Kind: input.Kind, Instruction: input.Instruction,
		Title: input.Title, Description: input.Description, Project: input.Project,
		Parent: input.Parent, Milestone: input.Milestone, Template: input.Template,
		Labels: input.Labels, AllowedLabels: s.authoringLabels(),
		UseAgentsContext: input.UseAgentsContext, ContextProject: input.ContextProject,
	})
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"proposal": result.Proposal, "context": result.Context, "warnings": result.Warnings,
		"provider": s.llmStatus.Provider, "model": s.llmStatus.Model,
	})
}

func (s *Server) authoringLabels() []string {
	snapshot := s.readModel.Snapshot()
	seen := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				seen[strings.ToLower(value)] = value
			}
		}
	}
	for _, item := range snapshot.Epics {
		add(item.Labels)
	}
	for _, item := range snapshot.Issues {
		add(item.Labels)
	}
	for _, project := range snapshot.Projects {
		add(project.Defaults.Labels)
	}
	out := make([]string, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}
