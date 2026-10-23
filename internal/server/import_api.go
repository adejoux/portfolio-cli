package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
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

func boolOption(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func (s *Server) ensureLocalProjectForRemotePath(
	ctx context.Context,
	client *gitlabremote.Client,
	remoteName string,
	groupPath string,
	projectPath string,
) (*domain.Project, bool, error) {
	projectPath = strings.Trim(strings.TrimSpace(projectPath), "/")
	if projectPath == "" {
		return nil, false, fmt.Errorf("GitLab issue has no project path")
	}
	projects, err := s.projects.List()
	if err != nil {
		return nil, false, err
	}
	for _, project := range projects {
		if strings.EqualFold(strings.Trim(project.GitLab.Path, "/"), projectPath) &&
			(strings.TrimSpace(project.GitLab.Remote) == "" || project.GitLab.Remote == remoteName) {
			return project, false, nil
		}
	}

	remote, err := client.GetProject(ctx, projectPath)
	if err != nil {
		return nil, false, err
	}
	if !projectPathWithinGroup(remote.PathWithNamespace, groupPath) {
		return nil, false, fmt.Errorf("GitLab project %q is outside configured group %q", remote.PathWithNamespace, groupPath)
	}
	project, created, err := portfolioimport.NewProjectGitLab(s.projects).ImportRemote(remoteName, remote, false)
	if err != nil {
		return nil, false, err
	}
	return project, created, nil
}

func localIssueForSummary(
	issues []*domain.WorkItem,
	projects []*domain.Project,
	remoteName string,
	summary gitlabremote.RecentIssueSummary,
) *domain.WorkItem {
	projectPath := strings.Trim(strings.TrimSpace(summary.ProjectPath), "/")
	for _, issue := range issues {
		if issue == nil || issue.Kind != domain.KindIssue {
			continue
		}
		ref, linked := issue.Remotes[remoteName]
		if !linked || strings.TrimSpace(ref.IID) != strings.TrimSpace(summary.IID) {
			continue
		}
		for _, project := range projects {
			if project != nil && project.ID == issue.Project &&
				strings.EqualFold(strings.Trim(project.GitLab.Path, "/"), projectPath) {
				return issue
			}
		}
	}
	return nil
}

func milestoneReferenceMatches(item *domain.WorkItem, milestone *domain.Milestone) bool {
	if item == nil || milestone == nil {
		return false
	}
	ref := strings.TrimSpace(item.Milestone)
	return ref == milestone.ID || ref == milestone.Slug || strings.EqualFold(ref, milestone.Title)
}

func (s *Server) importIssueSummaries(
	ctx context.Context,
	client *gitlabremote.Client,
	remoteName string,
	groupPath string,
	summaries []gitlabremote.RecentIssueSummary,
	refresh bool,
	batch *ImportBatchResult,
) {
	importer := portfolioimport.NewGitLab(client, s.items, s.projects, s.milestones)
	for _, summary := range summaries {
		project, createdProject, err := s.ensureLocalProjectForRemotePath(
			ctx, client, remoteName, groupPath, summary.ProjectPath,
		)
		if err != nil {
			batch.Failed++
			batch.Errors = append(batch.Errors, ImportErrorDTO{
				Reference: summary.ProjectPath + "#" + summary.IID,
				Error:     "resolve project: " + err.Error(),
			})
			continue
		}
		if createdProject {
			batch.Imported++
			batch.Items = append(batch.Items, ImportResultDTO{
				Kind: domain.Kind("project"), Action: string(portfolioimport.ActionCreate),
				LocalID: project.ID, Title: project.Name, Path: project.Path,
			})
		}

		results, err := importer.ImportIssue(ctx, summary.IID, portfolioimport.GitLabOptions{
			RemoteName:  remoteName,
			GroupPath:   groupPath,
			ProjectID:   project.ID,
			ProjectPath: project.GitLab.Path,
			Update:      refresh,
		})
		if err != nil {
			batch.Failed++
			batch.Errors = append(batch.Errors, ImportErrorDTO{
				Reference: summary.ProjectPath + "#" + summary.IID,
				Error:     err.Error(),
			})
			continue
		}
		appendImportResults(batch, results)
	}
}

func (s *Server) commonCollectionMembers(
	remoteName string,
	kind portfoliosync.CollectionKind,
	collectionID string,
	summaries []gitlabremote.RecentIssueSummary,
) ([]portfoliosync.CollectionMember, error) {
	issues, err := s.items.List(domain.KindIssue)
	if err != nil {
		return nil, err
	}
	projects, err := s.projects.List()
	if err != nil {
		return nil, err
	}
	var milestone *domain.Milestone
	if kind == portfoliosync.CollectionMilestone {
		milestone, err = s.milestones.Find(collectionID)
		if err != nil {
			return nil, err
		}
	}

	members := make([]portfoliosync.CollectionMember, 0, len(summaries))
	for _, summary := range summaries {
		local := localIssueForSummary(issues, projects, remoteName, summary)
		if local == nil {
			continue
		}
		if kind == portfoliosync.CollectionProject && local.Project != collectionID {
			continue
		}
		if kind == portfoliosync.CollectionMilestone && !milestoneReferenceMatches(local, milestone) {
			continue
		}
		member := portfoliosync.MembersFromIssueSummaries([]gitlabremote.RecentIssueSummary{summary})[0]
		member.LocalID = local.ID
		members = append(members, member)
	}
	return members, nil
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
	syncSnapshot, _ := s.syncStore.Load(remoteName)
	items := make([]RemoteIssueDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteIssueDTO{
			ID: remote.ID, IID: remote.IID, Title: remote.Title, State: remote.State,
			CreatedAt: remote.CreatedAt, UpdatedAt: remote.UpdatedAt,
			WebURL: remote.WebURL, Labels: append([]string(nil), remote.Labels...),
			ProjectPath: remote.ProjectPath,
			ProjectName: remote.ProjectName,
		}
		var local *domain.WorkItem
		if snapshot.Index != nil {
			if project := snapshot.Index.ProjectByGitLabPath(remote.ProjectPath); project != nil {
				dto.Mapped = true
				dto.ProjectID = project.ID
				if project.Name != "" {
					dto.ProjectName = project.Name
				}
				if local = snapshot.Index.ItemByRemoteIID(project.ID, remote.IID, domain.KindIssue); local != nil {
					dto.Imported = true
					dto.LocalID = local.ID
				}
			}
		}
		if !dto.Mapped {
			dto.ImportStatus, dto.BlockedReason = blockedImportState(
				fmt.Sprintf("Import project %s before importing this issue.", remote.ProjectPath),
			)
		} else {
			dto.ImportStatus, dto.Diffs = workItemImportState(
				local, syncSnapshot.Items[dto.LocalID], remote.Title, remote.State, remote.UpdatedAt,
			)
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
	syncSnapshot, _ := s.syncStore.Load(remoteName)
	items := make([]RemoteEpicDTO, 0, len(page.Items))
	for _, remote := range page.Items {
		dto := RemoteEpicDTO{
			ID: remote.ID, IID: remote.IID, Title: remote.Title,
			State: remote.State, CreatedAt: remote.CreatedAt,
			UpdatedAt: remote.UpdatedAt, WebURL: remote.WebURL,
		}
		var local *domain.WorkItem
		if snapshot.Index != nil {
			if local = snapshot.Index.ItemByRemoteIID("", remote.IID, domain.KindEpic); local != nil {
				dto.Imported = true
				dto.LocalID = local.ID
			}
		}
		dto.ImportStatus, dto.Diffs = workItemImportState(
			local, syncSnapshot.Items[dto.LocalID], remote.Title, remote.State, remote.UpdatedAt,
		)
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
			LastActivityAt: remote.LastActivityAt,
		}
		var local *domain.Project
		for _, candidate := range snapshot.Projects {
			if strings.EqualFold(strings.TrimSpace(candidate.GitLab.Path), strings.TrimSpace(remote.PathWithNamespace)) &&
				(strings.TrimSpace(candidate.GitLab.Remote) == "" || candidate.GitLab.Remote == remoteName) {
				local = candidate
				dto.Imported = true
				dto.LocalID = candidate.ID
				break
			}
		}
		dto.ImportStatus, dto.Diffs = projectImportState(local, remote.Name, remote.Description)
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
			UpdatedAt: remote.UpdatedAt,
		}
		var local *domain.Milestone
		for _, candidate := range snapshot.Milestones {
			if ref, ok := candidate.Remotes[remoteName]; ok &&
				(ref.ID == strconv.Itoa(remote.ID) || ref.IID == strconv.Itoa(remote.IID)) {
				local = candidate
				dto.Imported = true
				dto.LocalID = candidate.ID
				break
			}
		}
		dto.ImportStatus, dto.Diffs = milestoneImportState(
			local, remote.Title, remote.State, remote.Description, remote.StartDate, remote.DueDate,
		)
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

	s.goBackground(func() { s.runImportIssues(op.ID, snapshot.Revision, remoteName, input) })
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

		results, err := importer.ImportIssue(s.bgCtx, ref.IID, portfolioimport.GitLabOptions{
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

	s.goBackground(func() { s.runImportEpics(op.ID, snapshot.Revision, remoteName, input) })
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
		results, err := importer.ImportEpic(s.bgCtx, ref.IID, portfolioimport.GitLabOptions{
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
	s.goBackground(func() { s.runImportProjects(op.ID, snapshot.Revision, remoteName, input) })
}

func (s *Server) runImportProjects(operationID string, acceptedRevision uint64, remoteName string, input ImportProjectsRequest) {
	s.operations.start(operationID, "Preparing project import")
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	if !s.ensureOperationRevision(operationID, acceptedRevision) {
		return
	}
	ctx := s.bgCtx
	remoteCfg := s.cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	importer := portfolioimport.NewProjectGitLab(s.projects)
	updateProject := boolOption(input.Update, false)
	importIssues := boolOption(input.ImportIssues, true)
	refreshIssues := boolOption(input.RefreshIssues, true)
	includeClosed := boolOption(input.IncludeClosedIssues, false)

	result := ImportBatchResult{}
	for idx, ref := range input.Items {
		remote, err := client.GetProject(ctx, strings.TrimSpace(ref.Path))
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

		local, created, err := importer.ImportRemote(remoteName, remote, updateProject)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: ref.Path, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Failed project "+ref.Path)
			continue
		}
		action := portfolioimport.ActionUpdate
		if created {
			action = portfolioimport.ActionCreate
		} else if !updateProject {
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

		var summaries []gitlabremote.RecentIssueSummary
		if importIssues {
			summaries, err = client.ListProjectIssues(ctx, remote.PathWithNamespace, includeClosed)
			if err != nil {
				result.Failed++
				result.Errors = append(result.Errors, ImportErrorDTO{
					Reference: remote.PathWithNamespace,
					Error:     "list project issues: " + err.Error(),
				})
				s.operations.progress(operationID, idx+1, "Project imported, issue discovery failed "+remote.PathWithNamespace)
				continue
			}
			s.importIssueSummaries(
				ctx, client, remoteName, remoteCfg.GroupPath,
				summaries, refreshIssues, &result,
			)
		}

		commonMembers, err := s.commonCollectionMembers(
			remoteName, portfoliosync.CollectionProject, local.ID, summaries,
		)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: remote.PathWithNamespace,
				Error:     "record project collection baseline: " + err.Error(),
			})
			continue
		}
		if err := s.syncStore.RecordCollectionBaseline(remoteName, portfoliosync.CollectionSnapshot{
			Key:           portfoliosync.CollectionKey(portfoliosync.CollectionProject, local.ID),
			Kind:          portfoliosync.CollectionProject,
			LocalID:       local.ID,
			Title:         local.Name,
			RemoteID:      strconv.Itoa(remote.ID),
			RemotePath:    remote.PathWithNamespace,
			IncludeClosed: includeClosed,
			Members:       commonMembers,
		}); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: remote.PathWithNamespace,
				Error:     "record project collection baseline: " + err.Error(),
			})
			continue
		}
		s.operations.progress(operationID, idx+1, fmt.Sprintf(
			"%s project %s with %d tracked issue(s)",
			action, remote.PathWithNamespace, len(commonMembers),
		))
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
	s.goBackground(func() { s.runImportMilestones(op.ID, snapshot.Revision, remoteName, input) })
}

func (s *Server) runImportMilestones(operationID string, acceptedRevision uint64, remoteName string, input ImportMilestonesRequest) {
	s.operations.start(operationID, "Preparing milestone import")
	s.mutationMu.Lock()
	defer s.mutationMu.Unlock()

	if !s.ensureOperationRevision(operationID, acceptedRevision) {
		return
	}
	ctx := s.bgCtx
	remoteCfg := s.cfg.Remotes[remoteName]
	client, err := gitlabremote.New(remoteCfg)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	remoteMilestones, err := client.ListGroupMilestones(ctx, remoteCfg.GroupPath)
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	byIID := make(map[string]gitlabremote.Milestone, len(remoteMilestones))
	for _, remote := range remoteMilestones {
		byIID[strconv.Itoa(remote.IID)] = remote
	}
	importer := portfolioimport.NewMilestoneGitLab(client, s.milestones)
	updateMilestone := boolOption(input.Update, false)
	importIssues := boolOption(input.ImportIssues, true)
	refreshIssues := boolOption(input.RefreshIssues, true)
	includeClosed := boolOption(input.IncludeClosedIssues, false)

	localMilestones, err := s.milestones.List()
	if err != nil {
		s.operations.fail(operationID, err)
		return
	}
	importedByIID := map[string]bool{}
	for _, local := range localMilestones {
		if mapping, linked := local.Remotes[remoteName]; linked && strings.TrimSpace(mapping.IID) != "" {
			importedByIID[strings.TrimSpace(mapping.IID)] = true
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

		wasImported := importedByIID[iid]
		local, created, err := importer.ImportRemote(remoteName, remote, updateMilestone, false)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{Reference: "%" + iid, Error: err.Error()})
			s.operations.progress(operationID, idx+1, "Failed milestone %"+iid)
			continue
		}

		action := portfolioimport.ActionUpdate
		switch {
		case created:
			action = portfolioimport.ActionCreate
		case wasImported && !updateMilestone:
			action = portfolioimport.ActionSkip
		}
		if action != portfolioimport.ActionSkip {
			if err := s.syncStore.RecordImportedMilestone(remoteName, local, remote); err != nil {
				result.Failed++
				result.Errors = append(result.Errors, ImportErrorDTO{
					Reference: "%" + iid,
					Error:     "record sync baseline: " + err.Error(),
				})
				s.operations.progress(operationID, idx+1, "Imported milestone but baseline failed %"+iid)
				continue
			}
		}
		switch action {
		case portfolioimport.ActionCreate:
			result.Imported++
		case portfolioimport.ActionUpdate:
			result.Updated++
		case portfolioimport.ActionSkip:
			result.Skipped++
		}
		importedByIID[iid] = true
		result.Items = append(result.Items, ImportResultDTO{
			Kind: domain.KindMilestone, Action: string(action),
			RemoteID: strconv.Itoa(remote.ID), LocalID: local.ID,
			Title: local.Title, Path: local.Path,
		})

		var summaries []gitlabremote.RecentIssueSummary
		if importIssues {
			summaries, err = client.ListGroupMilestoneIssues(
				ctx, remoteCfg.GroupPath, remote.Title, includeClosed,
			)
			if err != nil {
				result.Failed++
				result.Errors = append(result.Errors, ImportErrorDTO{
					Reference: "%" + iid,
					Error:     "list milestone issues: " + err.Error(),
				})
				s.operations.progress(operationID, idx+1, "Milestone imported, issue discovery failed %"+iid)
				continue
			}
			s.importIssueSummaries(
				ctx, client, remoteName, remoteCfg.GroupPath,
				summaries, refreshIssues, &result,
			)
		}

		commonMembers, err := s.commonCollectionMembers(
			remoteName, portfoliosync.CollectionMilestone, local.ID, summaries,
		)
		if err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: "%" + iid,
				Error:     "record milestone collection baseline: " + err.Error(),
			})
			continue
		}
		if err := s.syncStore.RecordCollectionBaseline(remoteName, portfoliosync.CollectionSnapshot{
			Key:           portfoliosync.CollectionKey(portfoliosync.CollectionMilestone, local.ID),
			Kind:          portfoliosync.CollectionMilestone,
			LocalID:       local.ID,
			Title:         local.Title,
			RemoteID:      strconv.Itoa(remote.ID),
			IncludeClosed: includeClosed,
			Members:       commonMembers,
		}); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportErrorDTO{
				Reference: "%" + iid,
				Error:     "record milestone collection baseline: " + err.Error(),
			})
			continue
		}
		s.operations.progress(operationID, idx+1, fmt.Sprintf(
			"%s milestone %%%s with %d tracked issue(s)",
			action, iid, len(commonMembers),
		))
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
			if _, err := s.readModel.Load(s.bgCtx); err != nil {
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
	reloaded, err := s.readModel.Load(s.bgCtx)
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
