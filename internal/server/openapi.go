package server

import "net/http"

func (s *Server) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "Portfolio Server API",
			"version": "0.2.0",
		},
		"servers": []map[string]any{{"url": "/"}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type": "http", "scheme": "bearer",
				},
			},
		},
		"paths": map[string]any{
			"/api/v1/health": map[string]any{
				"get": map[string]any{"summary": "Server health"},
			},
			"/api/v1/portfolio": map[string]any{
				"get": map[string]any{"summary": "Full local portfolio projection"},
			},
			"/api/v1/graph": map[string]any{
				"get": map[string]any{"summary": "Graph projection for Svelte Flow"},
			},
			"/api/v1/visualizations": map[string]any{
				"get": map[string]any{"summary": "Normalized items, relations and aggregates for portfolio visualizations"},
			},
			"/api/v1/issues": map[string]any{
				"get":  map[string]any{"summary": "List local issues"},
				"post": map[string]any{"summary": "Create a local issue"},
			},
			"/api/v1/issues/{id}": map[string]any{
				"get":    map[string]any{"summary": "Get one local issue"},
				"patch":  map[string]any{"summary": "Update one local issue"},
				"delete": map[string]any{"summary": "Move one local issue to the trash; GitLab is unchanged"},
			},
			"/api/v1/epics": map[string]any{
				"get":  map[string]any{"summary": "List local epics"},
				"post": map[string]any{"summary": "Create a local epic"},
			},
			"/api/v1/epics/{id}": map[string]any{
				"get":    map[string]any{"summary": "Get one local epic"},
				"patch":  map[string]any{"summary": "Update one local epic"},
				"delete": map[string]any{"summary": "Move one local epic to the trash; GitLab is unchanged"},
			},
			"/api/v1/projects": map[string]any{
				"get":  map[string]any{"summary": "List local projects"},
				"post": map[string]any{"summary": "Create a local project"},
			},
			"/api/v1/projects/{id}": map[string]any{
				"get":    map[string]any{"summary": "Get one local project"},
				"patch":  map[string]any{"summary": "Update one local project"},
				"delete": map[string]any{"summary": "Delete an unused local project"},
			},
			"/api/v1/milestones": map[string]any{
				"get":  map[string]any{"summary": "List local milestones"},
				"post": map[string]any{"summary": "Create a local milestone"},
			},
			"/api/v1/milestones/{id}": map[string]any{
				"get":    map[string]any{"summary": "Get one local milestone"},
				"patch":  map[string]any{"summary": "Update one local milestone"},
				"delete": map[string]any{"summary": "Delete an unused local milestone"},
			},
			"/api/v1/milestones-view": map[string]any{
				"get": map[string]any{"summary": "Milestone overview with progress and work-item counts"},
			},
			"/api/v1/milestones/{id}/view": map[string]any{
				"get": map[string]any{"summary": "Milestone detail with linked epics and issues"},
			},
			"/api/v1/milestones/{id}/release-notes": map[string]any{
				"get":  map[string]any{"summary": "Saved internal and customer release notes of a milestone"},
				"post": map[string]any{"summary": "Write a milestone's release notes with the LLM (409 when files exist without force)"},
			},
			"/api/v1/milestones/{id}/release-notes/publish": map[string]any{
				"post": map[string]any{"summary": "Copy the saved customer release notes into the milestone description"},
			},
			"/api/v1/search": map[string]any{
				"get": map[string]any{"summary": "Search the local FTS index"},
			},
			"/api/v1/events": map[string]any{
				"get": map[string]any{"summary": "Server-Sent Events stream"},
			},
			"/api/v1/sync/plan": map[string]any{
				"post": map[string]any{"summary": "Build a three-way GitLab sync plan"},
			},
			"/api/v1/sync/apply": map[string]any{
				"post": map[string]any{
					"summary":   "Start an asynchronous GitLab sync apply",
					"responses": map[string]any{"202": map[string]any{"description": "Operation queued"}},
				},
			},
			"/api/v1/operations": map[string]any{
				"get": map[string]any{"summary": "List recent asynchronous operations"},
			},
			"/api/v1/operations/{id}": map[string]any{
				"get": map[string]any{"summary": "Read asynchronous operation status"},
			},
			"/api/v1/remotes": map[string]any{
				"get": map[string]any{"summary": "List configured GitLab remotes"},
			},
			"/api/v1/completions": map[string]any{
				"get": map[string]any{"summary": "List canonical completion options for Portfolio forms"},
			},
			"/api/v1/llm/status": map[string]any{
				"get": map[string]any{"summary": "Inspect optional LLM authoring availability"},
			},
			"/api/v1/llm/draft": map[string]any{
				"post": map[string]any{"summary": "Generate a reviewable issue or epic proposal without saving it"},
			},
			"/api/v1/llm/context": map[string]any{
				"get": map[string]any{"summary": "Preview AGENTS.md context used for LLM authoring"},
			},
			"/api/v1/remotes/{remote}/issues": map[string]any{
				"get": map[string]any{"summary": "Browse recent GitLab group issues"},
			},
			"/api/v1/remotes/{remote}/statuses": map[string]any{
				"get": map[string]any{"summary": "List allowed work-item statuses for a GitLab remote"},
			},
			"/api/v1/remotes/{remote}/epics": map[string]any{
				"get": map[string]any{"summary": "Browse recent GitLab epics"},
			},
			"/api/v1/remotes/{remote}/projects": map[string]any{
				"get": map[string]any{"summary": "Browse GitLab projects below the configured group"},
			},
			"/api/v1/remotes/{remote}/milestones": map[string]any{
				"get": map[string]any{"summary": "Browse GitLab group milestones"},
			},
			"/api/v1/import/issues": map[string]any{
				"post": map[string]any{
					"summary":   "Start a multi-issue GitLab import",
					"responses": map[string]any{"202": map[string]any{"description": "Operation queued"}},
				},
			},
			"/api/v1/import/epics": map[string]any{
				"post": map[string]any{
					"summary":   "Start a GitLab epic import",
					"responses": map[string]any{"202": map[string]any{"description": "Operation queued"}},
				},
			},
			"/api/v1/import/projects": map[string]any{
				"post": map[string]any{
					"summary":   "Start a GitLab project import",
					"responses": map[string]any{"202": map[string]any{"description": "Operation queued"}},
				},
			},
			"/api/v1/import/milestones": map[string]any{
				"post": map[string]any{
					"summary":   "Start a GitLab milestone import",
					"responses": map[string]any{"202": map[string]any{"description": "Operation queued"}},
				},
			},
		},
	}
	if s.token != "" {
		doc["security"] = []map[string]any{{"bearerAuth": []string{}}}
	}
	writeJSON(w, http.StatusOK, doc)
}
