package server

import (
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

const (
	importStatusNew             = "new"
	importStatusUpdateAvailable = "update_available"
	importStatusUpToDate        = "up_to_date"
	importStatusBlocked         = "blocked"
)

func importFieldDiff(field, local, remote string) ImportFieldDiffDTO {
	return ImportFieldDiffDTO{Field: field, Local: local, Remote: remote}
}

func comparableImportState(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "opened" {
		return "open"
	}
	return value
}

func workItemImportState(
	local *domain.WorkItem,
	baseline portfoliosync.SnapshotItem,
	remoteTitle string,
	remoteState string,
	remoteUpdatedAt time.Time,
) (string, []ImportFieldDiffDTO) {
	if local == nil {
		return importStatusNew, nil
	}

	diffs := make([]ImportFieldDiffDTO, 0, 3)
	if strings.TrimSpace(local.Title) != strings.TrimSpace(remoteTitle) {
		diffs = append(diffs, importFieldDiff("title", local.Title, remoteTitle))
	}
	if comparableImportState(local.State) != comparableImportState(remoteState) {
		diffs = append(diffs, importFieldDiff("state", local.State, remoteState))
	}
	if !baseline.RemoteUpdatedAt.IsZero() && !remoteUpdatedAt.IsZero() && portfoliosync.RemoteUpdatedAfter(remoteUpdatedAt, baseline.RemoteUpdatedAt) {
		diffs = append(diffs, importFieldDiff(
			"updatedAt",
			baseline.RemoteUpdatedAt.Format(time.RFC3339),
			remoteUpdatedAt.Format(time.RFC3339),
		))
	}
	if len(diffs) > 0 {
		return importStatusUpdateAvailable, diffs
	}
	return importStatusUpToDate, nil
}

func projectImportState(local *domain.Project, remoteName, remoteDescription string) (string, []ImportFieldDiffDTO) {
	if local == nil {
		return importStatusNew, nil
	}
	diffs := make([]ImportFieldDiffDTO, 0, 2)
	if strings.TrimSpace(local.Name) != strings.TrimSpace(remoteName) {
		diffs = append(diffs, importFieldDiff("name", local.Name, remoteName))
	}
	if strings.TrimSpace(local.Description) != strings.TrimSpace(remoteDescription) {
		diffs = append(diffs, importFieldDiff("description", local.Description, remoteDescription))
	}
	if len(diffs) > 0 {
		return importStatusUpdateAvailable, diffs
	}
	return importStatusUpToDate, nil
}

func milestoneImportState(local *domain.Milestone, remoteTitle, remoteState, remoteDescription, startDate, dueDate string) (string, []ImportFieldDiffDTO) {
	if local == nil {
		return importStatusNew, nil
	}
	values := []struct {
		field  string
		local  string
		remote string
	}{
		{field: "title", local: local.Title, remote: remoteTitle},
		{field: "state", local: comparableImportState(local.State), remote: comparableImportState(remoteState)},
		{field: "description", local: local.Description, remote: remoteDescription},
		{field: "startDate", local: local.StartDate, remote: startDate},
		{field: "dueDate", local: local.DueDate, remote: dueDate},
	}
	diffs := make([]ImportFieldDiffDTO, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value.local) != strings.TrimSpace(value.remote) {
			diffs = append(diffs, importFieldDiff(value.field, value.local, value.remote))
		}
	}
	if len(diffs) > 0 {
		return importStatusUpdateAvailable, diffs
	}
	return importStatusUpToDate, nil
}

func blockedImportState(reason string) (string, string) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "This item cannot be imported yet."
	}
	return importStatusBlocked, reason
}
