package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/example/portfolio-cli/internal/domain"
	portfolioimport "github.com/example/portfolio-cli/internal/importer"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func parseLimit(r *http.Request, fallback, max int) int {
	limit := fallback
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > max {
		limit = max
	}
	return limit
}

func (s *Server) handleRemoteIssues(w http.ResponseWriter, r *http.Request) {
	remoteName, err := s.requestedRemote(r.PathValue("remote"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	remoteCfg := s.cfg.Remotes[remoteName]
	if strings.TrimSpace(remoteCfg.GroupPath) == "" {
		writeProblem(w, http.StatusBadRequest, fmt.Sprintf("remote %q has no group_path", remoteName))
		return
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	page, err := client.RecentGroupIssuesPage(
		r.Context(),
		remoteCfg.GroupPath,
		parseLimit(r, 50, 100),
		strings.TrimSpace(r.URL.Query().Get("after")),
	)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	snapshot := s.readModel.Snapshot()
	items := make([]RemoteIssueDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteIssueDTO{
			ID: remote.ID, IID: remote.IID, Title: remote.Title, State: remote.State,
			CreatedAt: remote.CreatedAt, ProjectPath: remote.ProjectPath,
			ProjectName: remote.ProjectName,
		}
		if snapshot.Index != nil {
			if project := snapshot.Index.ProjectByGitLabPath(remote.ProjectPath); project != nil {
				dto.Mapped = true
				dto.ProjectID = project.ID
				if project.Name != "" {
					dto.ProjectName = project.Name
				}
				if local := snapshot.Index.ItemByRemoteIID(project.ID, remote.IID, domain.KindIssue); local != nil {
					dto.Imported = true
					dto.LocalID = local.ID
				}
			}
		}
		items = append(items, dto)
	}

	writeJSONRevision(w, http.StatusOK, snapshot.Revision, RemoteListResponse[RemoteIssueDTO]{
		Items: items, HasNextPage: page.HasNextPage, EndCursor: page.EndCursor,
	})
}

func (s *Server) handleRemoteEpics(w http.ResponseWriter, r *http.Request) {
	remoteName, err := s.requestedRemote(r.PathValue("remote"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	remoteCfg := s.cfg.Remotes[remoteName]
	if strings.TrimSpace(remoteCfg.GroupPath) == "" {
		writeProblem(w, http.StatusBadRequest, fmt.Sprintf("remote %q has no group_path", remoteName))
		return
	}
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	page, err := client.RecentGroupWorkItemsPage(
		r.Context(),
		remoteCfg.GroupPath,
		"EPIC",
		parseLimit(r, 30, 100),
		strings.TrimSpace(r.URL.Query().Get("after")),
	)
	if err != nil {
		writeProblem(w, http.StatusBadGateway, err.Error())
		return
	}

	snapshot := s.readModel.Snapshot()
	items := make([]RemoteEpicDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteEpicDTO{
			ID: remote.ID, IID: remote.IID, Title: remote.Title,
			State: remote.State, CreatedAt: remote.CreatedAt,
		}
		if snapshot.Index != nil {
			if local := snapshot.Index.ItemByRemoteIID("", remote.IID, domain.KindEpic); local != nil {
				dto.Imported = true
				dto.LocalID = local.ID
			}
		}
		items = append(items, dto)
	}

	writeJSONRevision(w, http.StatusOK, snapshot.Revision, RemoteListResponse[RemoteEpicDTO]{
		Items: items, HasNextPage: page.HasNextPage, EndCursor: page.EndCursor,
	})
}

func (s *Server) handleImportIssues(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input ImportIssuesRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(input.Items) == 0 {
		writeProblem(w, http.StatusBadRequest, "items must contain at least one issue")
		return
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, item := range input.Items {
		if strings.TrimSpace(item.Project) == "" || strings.TrimSpace(item.IID) == "" {
			writeProblem(w, http.StatusBadRequest, "each issue import requires project and iid")
			return
		}
	}

	snapshot := s.readModel.Snapshot()
	op := s.operations.create("import.issues", len(input.Items), map[string]any{
		"remote": remoteName, "revision": snapshot.Revision,
	})
	w.Header().Set("Location", "/api/v1/operations/"+op.ID)
	writeJSONRevision(w, http.StatusAccepted, snapshot.Revision, op)

	go s.runImportIssues(op.ID, snapshot.Revision, remoteName, input)
}

func (s *Server) runImportIssues(operationID string, acceptedRevision uint64, remoteName string, input ImportIssuesRequest) {
	s.operations.start(operationID, "Preparing issue import")
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	if !s.ensureOperationRevision(operationID, acceptedRevision) {
		return
	}

	remoteCfg := s.cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	importer := portfolioimport.NewGitLab(client, s.items, s.projects, s.milestones)
	update := true
	if input.Update != nil {
		update = *input.Update
	}

	result := ImportBatchResult{}
	for idx, ref := range input.Items {
		project, err := s.projects.Find(strings.TrimSpace(ref.Project))
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: ref.Project + "#" + ref.IID, Error: err.Error(),
			})
			s.operations.progress(operationID, idx+1, fmt.Sprintf("Failed %s#%s", ref.Project, ref.IID))
			continue
		}
		if strings.TrimSpace(project.GitLab.Path) == "" {
			err := fmt.Errorf("project %s has no gitlab.path", project.ID)
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: project.ID + "#" + ref.IID, Error: err.Error(),
			})
			s.operations.progress(operationID, idx+1, fmt.Sprintf("Failed %s#%s", project.ID, ref.IID))
			continue
		}

		results, err := importer.ImportIssue(context.Background(), ref.IID, portfolioimport.GitLabOptions{
			RemoteName: remoteName, GroupPath: remoteCfg.GroupPath,
			ProjectID: project.ID, ProjectPath: project.GitLab.Path,
			Update: update,
		})
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: project.GitLab.Path + "#" + ref.IID, Error: err.Error(),
			})
			s.operations.progress(operationID, idx+1, fmt.Sprintf("Failed %s#%s", project.ID, ref.IID))
			continue
		}
		appendImportResults(&result, results)
		s.operations.progress(operationID, idx+1, fmt.Sprintf("Imported %s#%s", project.ID, ref.IID))
	}

	s.finishImportOperation(operationID, remoteName, "issues", result)
}

func (s *Server) handleImportEpics(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input ImportEpicsRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(input.Items) == 0 {
		writeProblem(w, http.StatusBadRequest, "items must contain at least one epic")
		return
	}
	for _, item := range input.Items {
		if strings.TrimSpace(item.IID) == "" {
			writeProblem(w, http.StatusBadRequest, "each epic import requires iid")
			return
		}
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}

	snapshot := s.readModel.Snapshot()
	op := s.operations.create("import.epics", len(input.Items), map[string]any{
		"remote": remoteName, "revision": snapshot.Revision,
	})
	w.Header().Set("Location", "/api/v1/operations/"+op.ID)
	writeJSONRevision(w, http.StatusAccepted, snapshot.Revision, op)

	go s.runImportEpics(op.ID, snapshot.Revision, remoteName, input)
}

func (s *Server) runImportEpics(operationID string, acceptedRevision uint64, remoteName string, input ImportEpicsRequest) {
	s.operations.start(operationID, "Preparing epic import")
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	if !s.ensureOperationRevision(operationID, acceptedRevision) {
		return
	}

	remoteCfg := s.cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	importer := portfolioimport.NewGitLab(client, s.items, s.projects, s.milestones)
	update := true
	if input.Update != nil {
		update = *input.Update
	}

	result := ImportBatchResult{}
	for idx, ref := range input.Items {
		results, err := importer.ImportEpic(context.Background(), ref.IID, portfolioimport.GitLabOptions{
			RemoteName: remoteName, GroupPath: remoteCfg.GroupPath,
			Update: update, WithChildren: input.WithChildren,
		})
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: "&" + ref.IID, Error: err.Error(),
			})
			s.operations.progress(operationID, idx+1, fmt.Sprintf("Failed epic &%s", ref.IID))
			continue
		}
		appendImportResults(&result, results)
		s.operations.progress(operationID, idx+1, fmt.Sprintf("Imported epic &%s", ref.IID))
	}

	s.finishImportOperation(operationID, remoteName, "epics", result)
}

func appendImportResults(batch *ImportBatchResult, results []portfolioimport.Result) {
	for _, item := range results {
		switch item.Action {
		case portfolioimport.ActionCreate:
			batch.Imported++
		case portfolioimport.ActionUpdate:
			batch.Updated++
		case portfolioimport.ActionSkip:
			batch.Skipped++
		}
		batch.Items = append(batch.Items, ImportResultDTO{
			Kind: item.Kind, Action: string(item.Action), RemoteID: item.RemoteID,
			LocalID: item.LocalID, Title: item.Title, Path: item.Path,
		})
	}
}

func (s *Server) ensureOperationRevision(operationID string, acceptedRevision uint64) bool {
	if s.watcher != nil {
		if changed, err := s.watcher.changed(); err == nil && changed {
			if _, err := s.readModel.Load(context.Background()); err != nil {
				s.operations.fail(operationID, fmt.Errorf("reload before operation: %w", err))
				return false
			}
		}
	}
	current := s.readModel.Snapshot().Revision
	if current != acceptedRevision {
		s.operations.fail(operationID, fmt.Errorf(
			"portfolio revision changed from %d to %d before operation started",
			acceptedRevision, current,
		))
		return false
	}
	return true
}

func (s *Server) finishImportOperation(operationID, remoteName, kind string, result ImportBatchResult) {
	reloaded, err := s.readModel.Load(context.Background())
	if err != nil {
		s.operations.fail(operationID, fmt.Errorf("import finished but portfolio reload failed: %w", err))
		return
	}
	if s.watcher != nil {
		_ = s.watcher.markCurrent()
	}

	s.events.publish(Event{
		Type: "import.completed", Revision: reloaded.Revision,
		Data: map[string]any{
			"operationId": operationID, "remote": remoteName,
			"kind": kind, "result": result,
		},
	})
	s.events.publish(Event{
		Type: "portfolio.changed", Revision: reloaded.Revision,
		Data: map[string]any{"source": "import", "event": "import.completed"},
	})
	s.operations.complete(operationID, result, fmt.Sprintf(
		"Import completed: %d imported, %d updated, %d skipped, %d failed",
		result.Imported, result.Updated, result.Skipped, result.Failed,
	))
}
