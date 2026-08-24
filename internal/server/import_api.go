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

func projectPathWithinGroup(projectPath, groupPath string) bool {
	projectPath = strings.Trim(strings.TrimSpace(projectPath), "/")
	groupPath = strings.Trim(strings.TrimSpace(groupPath), "/")
	if projectPath == "" || groupPath == "" {
		return false
	}
	return strings.EqualFold(projectPath, groupPath) ||
		strings.HasPrefix(strings.ToLower(projectPath), strings.ToLower(groupPath)+"/")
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

func (s *Server) handleRemoteProjects(w http.ResponseWriter, r *http.Request) {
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
	page, err := client.ListGroupProjectsPage(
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
	items := make([]RemoteProjectDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteProjectDTO{
			ID: remote.ID, Name: remote.Name, Path: remote.Path,
			PathWithNamespace: remote.PathWithNamespace,
			Description:       remote.Description, WebURL: remote.WebURL,
		}
		for _, local := range snapshot.Projects {
			if strings.EqualFold(strings.TrimSpace(local.GitLab.Path), strings.TrimSpace(remote.PathWithNamespace)) &&
				(strings.TrimSpace(local.GitLab.Remote) == "" || local.GitLab.Remote == remoteName) {
				dto.Imported = true
				dto.LocalID = local.ID
				break
			}
		}
		items = append(items, dto)
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, RemoteListResponse[RemoteProjectDTO]{
		Items: items, HasNextPage: page.HasNextPage, EndCursor: page.EndCursor,
	})
}

func (s *Server) handleRemoteMilestones(w http.ResponseWriter, r *http.Request) {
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
	page, err := client.ListGroupMilestonesPage(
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
	items := make([]RemoteMilestoneDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteMilestoneDTO{
			ID: remote.ID, IID: remote.IID, Title: remote.Title,
			Description: remote.Description, State: remote.State,
			StartDate: remote.StartDate, DueDate: remote.DueDate, WebURL: remote.WebURL,
		}
		for _, local := range snapshot.Milestones {
			if ref, ok := local.Remotes[remoteName]; ok &&
				(ref.ID == strconv.Itoa(remote.ID) || ref.IID == strconv.Itoa(remote.IID)) {
				dto.Imported = true
				dto.LocalID = local.ID
				break
			}
		}
		items = append(items, dto)
	}
	writeJSONRevision(w, http.StatusOK, snapshot.Revision, RemoteListResponse[RemoteMilestoneDTO]{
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

func (s *Server) handleImportProjects(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input ImportProjectsRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(input.Items) == 0 {
		writeProblem(w, http.StatusBadRequest, "items must contain at least one project")
		return
	}
	for _, item := range input.Items {
		if strings.TrimSpace(item.Path) == "" {
			writeProblem(w, http.StatusBadRequest, "each project import requires path")
			return
		}
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(s.cfg.Remotes[remoteName].GroupPath) == "" {
		writeProblem(w, http.StatusBadRequest, fmt.Sprintf("remote %q has no group_path", remoteName))
		return
	}
	snapshot := s.readModel.Snapshot()
	op := s.operations.create("import.projects", len(input.Items), map[string]any{
		"remote": remoteName, "revision": snapshot.Revision,
	})
	w.Header().Set("Location", "/api/v1/operations/"+op.ID)
	writeJSONRevision(w, http.StatusAccepted, snapshot.Revision, op)
	go s.runImportProjects(op.ID, snapshot.Revision, remoteName, input)
}

func (s *Server) runImportProjects(operationID string, acceptedRevision uint64, remoteName string, input ImportProjectsRequest) {
	s.operations.start(operationID, "Preparing project import")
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
	importer := portfolioimport.NewProjectGitLab(s.projects)
	update := false
	if input.Update != nil {
		update = *input.Update
	}

	result := ImportBatchResult{}
	for idx, ref := range input.Items {
		remote, err := client.GetProject(context.Background(), strings.TrimSpace(ref.Path))
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: ref.Path, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Failed project "+ref.Path)
			continue
		}
		if !projectPathWithinGroup(remote.PathWithNamespace, remoteCfg.GroupPath) {
			err := fmt.Errorf("GitLab project %q is outside configured group %q", remote.PathWithNamespace, remoteCfg.GroupPath)
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: ref.Path, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Rejected project "+ref.Path)
			continue
		}
		local, created, err := importer.ImportRemote(remoteName, remote, update)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: ref.Path, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Failed project "+ref.Path)
			continue
		}
		action := portfolioimport.ActionUpdate
		if created {
			action = portfolioimport.ActionCreate
		} else if !update {
			action = portfolioimport.ActionSkip
		}
		switch action {
		case portfolioimport.ActionCreate:
			result.Imported++
		case portfolioimport.ActionUpdate:
			result.Updated++
		case portfolioimport.ActionSkip:
			result.Skipped++
		}
		result.Items = append(result.Items, ImportResultDTO{
			Kind: domain.Kind("project"), Action: string(action),
			RemoteID: strconv.Itoa(remote.ID), LocalID: local.ID,
			Title: local.Name, Path: local.Path,
		})
		s.operations.progress(operationID, idx+1, fmt.Sprintf("%s project %s", action, remote.PathWithNamespace))
	}
	s.finishImportOperation(operationID, remoteName, "projects", result)
}

func (s *Server) handleImportMilestones(w http.ResponseWriter, r *http.Request) {
	if !s.checkIfMatch(w, r) {
		return
	}
	var input ImportMilestonesRequest
	if err := decodeJSONBody(r, &input); err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(input.Items) == 0 {
		writeProblem(w, http.StatusBadRequest, "items must contain at least one milestone")
		return
	}
	for _, item := range input.Items {
		if strings.TrimSpace(item.IID) == "" {
			writeProblem(w, http.StatusBadRequest, "each milestone import requires iid")
			return
		}
	}
	remoteName, err := s.requestedRemote(input.Remote)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(s.cfg.Remotes[remoteName].GroupPath) == "" {
		writeProblem(w, http.StatusBadRequest, fmt.Sprintf("remote %q has no group_path", remoteName))
		return
	}
	snapshot := s.readModel.Snapshot()
	op := s.operations.create("import.milestones", len(input.Items), map[string]any{
		"remote": remoteName, "revision": snapshot.Revision,
	})
	w.Header().Set("Location", "/api/v1/operations/"+op.ID)
	writeJSONRevision(w, http.StatusAccepted, snapshot.Revision, op)
	go s.runImportMilestones(op.ID, snapshot.Revision, remoteName, input)
}

func (s *Server) runImportMilestones(operationID string, acceptedRevision uint64, remoteName string, input ImportMilestonesRequest) {
	s.operations.start(operationID, "Preparing milestone import")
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
	remoteMilestones, err := client.ListGroupMilestones(context.Background(), remoteCfg.GroupPath)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	byIID := make(map[string]gitlabremote.Milestone, len(remoteMilestones))
	for _, remote := range remoteMilestones {
		byIID[strconv.Itoa(remote.IID)] = remote
	}
	importer := portfolioimport.NewMilestoneGitLab(client, s.milestones)
	update := false
	if input.Update != nil {
		update = *input.Update
	}

	localMilestones, err := s.milestones.List()
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	importedByIID := map[string]bool{}
	for _, local := range localMilestones {
		if mapping, linked := local.Remotes[remoteName]; linked {
			if strings.TrimSpace(mapping.IID) != "" {
				importedByIID[strings.TrimSpace(mapping.IID)] = true
			}
		}
	}

	result := ImportBatchResult{}
	for idx, ref := range input.Items {
		iid := strings.TrimSpace(ref.IID)
		remote, ok := byIID[iid]
		if !ok {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: "%" + iid, Error: "GitLab milestone not found"})
			s.operations.progress(operationID, idx+1, "Failed milestone %"+iid)
			continue
		}

		if importedByIID[iid] && !update {
			result.Skipped++
			s.operations.progress(operationID, idx+1, "Skipped milestone %"+iid)
			continue
		}

		local, created, err := importer.ImportRemote(remoteName, remote, update, false)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: "%" + iid, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Failed milestone %"+iid)
			continue
		}
		if err := s.syncStore.RecordImportedMilestone(remoteName, local, remote); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: "%" + iid, Error: "record sync baseline: " + err.Error()})
			s.operations.progress(operationID, idx+1, "Imported milestone but baseline failed %"+iid)
			continue
		}
		action := portfolioimport.ActionUpdate
		if created {
			action = portfolioimport.ActionCreate
		}
		if action == portfolioimport.ActionCreate {
			result.Imported++
		} else {
			result.Updated++
		}
		importedByIID[iid] = true
		result.Items = append(result.Items, ImportResultDTO{
			Kind: domain.KindMilestone, Action: string(action),
			RemoteID: strconv.Itoa(remote.ID), LocalID: local.ID,
			Title: local.Title, Path: local.Path,
		})
		s.operations.progress(operationID, idx+1, fmt.Sprintf("%s milestone %%%s", action, iid))
	}
	s.finishImportOperation(operationID, remoteName, "milestones", result)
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
