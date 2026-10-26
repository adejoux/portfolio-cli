package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

type importItemState string

const (
	importItemNew             importItemState = "new"
	importItemUpdateAvailable importItemState = "update_available"
	importItemUpToDate        importItemState = "up_to_date"
	importItemBlocked         importItemState = "blocked"
)

type importFieldDiff struct {
	Field  string
	Local  string
	Remote string
}

func comparableTUIImportState(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "opened" {
		return "open"
	}
	return value
}

func workItemTUIImportState(local *domain.WorkItem, baseline portfoliosync.SnapshotItem, remoteTitle, remoteState string, remoteUpdatedAt time.Time) (importItemState, []importFieldDiff) {
	if local == nil {
		return importItemNew, nil
	}
	diffs := make([]importFieldDiff, 0, 3)
	if strings.TrimSpace(local.Title) != strings.TrimSpace(remoteTitle) {
		diffs = append(diffs, importFieldDiff{Field: "title", Local: local.Title, Remote: remoteTitle})
	}
	if comparableTUIImportState(local.State) != comparableTUIImportState(remoteState) {
		diffs = append(diffs, importFieldDiff{Field: "state", Local: local.State, Remote: remoteState})
	}
	if !baseline.RemoteUpdatedAt.IsZero() && !remoteUpdatedAt.IsZero() && portfoliosync.RemoteUpdatedAfter(remoteUpdatedAt, baseline.RemoteUpdatedAt) {
		diffs = append(diffs, importFieldDiff{
			Field: "updatedAt", Local: baseline.RemoteUpdatedAt.Format(time.RFC3339), Remote: remoteUpdatedAt.Format(time.RFC3339),
		})
	}
	if len(diffs) > 0 {
		return importItemUpdateAvailable, diffs
	}
	return importItemUpToDate, nil
}

func projectTUIImportState(local *domain.Project, remoteName, remoteDescription string) (importItemState, []importFieldDiff) {
	if local == nil {
		return importItemNew, nil
	}
	diffs := make([]importFieldDiff, 0, 2)
	if strings.TrimSpace(local.Name) != strings.TrimSpace(remoteName) {
		diffs = append(diffs, importFieldDiff{Field: "name", Local: local.Name, Remote: remoteName})
	}
	if strings.TrimSpace(local.Description) != strings.TrimSpace(remoteDescription) {
		diffs = append(diffs, importFieldDiff{Field: "description", Local: local.Description, Remote: remoteDescription})
	}
	if len(diffs) > 0 {
		return importItemUpdateAvailable, diffs
	}
	return importItemUpToDate, nil
}

func milestoneTUIImportState(local *domain.Milestone, remoteTitle, remoteState, remoteDescription, startDate, dueDate string) (importItemState, []importFieldDiff) {
	if local == nil {
		return importItemNew, nil
	}
	values := []struct{ field, local, remote string }{
		{"title", local.Title, remoteTitle},
		{"state", comparableTUIImportState(local.State), comparableTUIImportState(remoteState)},
		{"description", local.Description, remoteDescription},
		{"startDate", local.StartDate, startDate},
		{"dueDate", local.DueDate, dueDate},
	}
	diffs := make([]importFieldDiff, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value.local) != strings.TrimSpace(value.remote) {
			diffs = append(diffs, importFieldDiff{Field: value.field, Local: value.local, Remote: value.remote})
		}
	}
	if len(diffs) > 0 {
		return importItemUpdateAvailable, diffs
	}
	return importItemUpToDate, nil
}

func importItemStateLabel(state importItemState) string {
	switch state {
	case importItemUpdateAvailable:
		return "update available"
	case importItemUpToDate:
		return "up to date"
	case importItemBlocked:
		return "blocked"
	default:
		return "new"
	}
}

func effectiveImportState(state importItemState, imported bool) importItemState {
	if state != "" {
		return state
	}
	if imported {
		return importItemUpToDate
	}
	return importItemNew
}

type importGroupMode string

const (
	importGroupNone    importGroupMode = "none"
	importGroupProject importGroupMode = "project"
	importGroupSquad   importGroupMode = "squad"
	importGroupQAP     importGroupMode = "qap"
	importGroupState   importGroupMode = "state"
)

func (m *workItemImportModel) cycleGroup() {
	if m == nil {
		return
	}
	if m.Kind == domain.KindEpic {
		if m.GroupBy == importGroupState {
			m.GroupBy = importGroupNone
		} else {
			m.GroupBy = importGroupState
		}
		return
	}
	switch m.GroupBy {
	case "", importGroupNone:
		m.GroupBy = importGroupProject
	case importGroupProject:
		m.GroupBy = importGroupSquad
	case importGroupSquad:
		m.GroupBy = importGroupQAP
	case importGroupQAP:
		m.GroupBy = importGroupState
	default:
		m.GroupBy = importGroupNone
	}
}

func workItemImportGroup(entry workItemImportEntry, mode importGroupMode) string {
	switch mode {
	case importGroupProject:
		if value := strings.TrimSpace(entry.ProjectPath); value != "" {
			return value
		}
		if value := strings.TrimSpace(entry.Project); value != "" {
			return value
		}
		return "Unmapped project"
	case importGroupSquad:
		for _, label := range entry.Labels {
			lower := strings.ToLower(strings.TrimSpace(label))
			for _, prefix := range []string{"squad::", "squad:", "team::", "team:"} {
				if strings.HasPrefix(lower, prefix) {
					return strings.TrimSpace(label[len(prefix):])
				}
			}
		}
		return "No squad"
	case importGroupQAP:
		for _, label := range entry.Labels {
			parts := strings.SplitN(strings.TrimSpace(label), "::", 2)
			base := strings.ToLower(parts[0])
			if len(base) >= 9 && len(base) <= 12 && base[4:8] == "-qap" {
				return parts[0]
			}
		}
		return "No QAP"
	case importGroupState:
		return strings.ToUpper(importItemStateLabel(entry.ImportState))
	default:
		return ""
	}
}

func importGroupHeading(group string, count int) string {
	if count <= 1 {
		return group
	}
	return fmt.Sprintf("%s  (%d)", group, count)
}
