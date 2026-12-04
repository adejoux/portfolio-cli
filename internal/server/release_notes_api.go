package server

import (
	"errors"
	"net/http"
	"os"

	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
)

// ReleaseNotesRequest asks for a milestone's release notes.
type ReleaseNotesRequest struct {
	// Audience is internal, customers or all (default).
	Audience string `json:"audience,omitempty"`
	// Force replaces existing files.
	Force bool `json:"force,omitempty"`
	// NoRemote leaves GitLab merge requests out.
	NoRemote bool `json:"noRemote,omitempty"`
	// DryRun returns the Markdown without saving it.
	DryRun bool `json:"dryRun,omitempty"`
	// Remote names the GitLab remote; empty means the server's default.
	Remote string `json:"remote,omitempty"`
}

type releaseNotesFileDTO struct {
	Audience releasenotes.Audience `json:"audience"`
	Path     string                `json:"path"`
	Exists   bool                  `json:"exists"`
	Markdown string                `json:"markdown,omitempty"`
}

// handleGetReleaseNotes returns the saved release notes of a milestone.
func (s *Server) handleGetReleaseNotes(w http.ResponseWriter, r *http.Request) {
	milestone, err := markdown.NewMilestoneRepository(s.cfg).Find(r.PathValue("id"))
	if err != nil {
		writeMutationError(w, err)
		return
	}
	files := make([]releaseNotesFileDTO, 0, len(releasenotes.Audiences))
	for _, audience := range releasenotes.Audiences {
		path := releasenotes.Path(s.cfg, milestone, audience)
		file := releaseNotesFileDTO{Audience: audience, Path: path}
		if raw, err := os.ReadFile(path); err == nil {
			file.Exists, file.Markdown = true, string(raw)
		} else if !errors.Is(err, os.ErrNotExist) {
			writeProblem(w, http.StatusInternalServerError, err.Error())
			return
		}
		files = append(files, file)
	}
	writeJSON(w, http.StatusOK, map[string]any{"milestone": milestone.ID, "files": files})
}

// handleWriteReleaseNotes writes a milestone's release notes with the LLM.
func (s *Server) handleWriteReleaseNotes(w http.ResponseWriter, r *http.Request) {
	if !s.llmStatus.Available || s.llm == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"type": "about:blank", "title": "LLM assistance unavailable",
			"status": http.StatusServiceUnavailable, "detail": s.llmStatus.Reason,
		})
		return
	}
	var input ReleaseNotesRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	audiences, err := releasenotes.ParseAudience(input.Audience)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	remote := ""
	if len(s.cfg.Remotes) > 0 {
		if remote, err = s.requestedRemote(input.Remote); err != nil {
			writeProblem(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	outcome, err := releasenotes.Run(r.Context(), s.llm, releasenotes.Options{
		Config: s.cfg, Milestone: r.PathValue("id"), Remote: remote, NoRemote: input.NoRemote,
		Audiences: audiences, Force: input.Force, Save: !input.DryRun,
	})
	if err != nil {
		switch {
		case errors.Is(err, releasenotes.ErrExists):
			writeProblem(w, http.StatusConflict, err.Error())
		case outcome.Milestone == nil:
			writeMutationError(w, err)
		default:
			writeProblem(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	files := make([]releaseNotesFileDTO, 0, len(outcome.Results))
	for _, result := range outcome.Results {
		path, saved := outcome.Paths[result.Audience]
		files = append(files, releaseNotesFileDTO{Audience: result.Audience, Path: path, Exists: saved, Markdown: result.Markdown})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"milestone": outcome.Milestone.ID, "files": files, "warnings": outcome.Warnings,
		"provider": s.llmStatus.Provider, "model": s.llmStatus.Model,
	})
}

// handlePublishReleaseNotes copies the saved customer notes into the
// milestone description.
func (s *Server) handlePublishReleaseNotes(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()
	if !s.checkIfMatch(w, r) {
		return
	}
	path, err := releasenotes.Publish(s.cfg, r.PathValue("id"))
	if err != nil {
		writeMutationError(w, err)
		return
	}
	snapshot, err := s.reloadAndPublish(r, "milestone.updated", map[string]any{"id": r.PathValue("id")})
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, map[string]any{"published": true, "path": path})
}
