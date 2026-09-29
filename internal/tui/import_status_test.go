package tui

import (
	"errors"
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

func TestWorkItemTUIImportStateDetectsChanges(t *testing.T) {
	baselineTime := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)
	local := &domain.WorkItem{Title: "Old title", State: "open"}
	state, diffs := workItemTUIImportState(
		local,
		portfoliosync.SnapshotItem{RemoteUpdatedAt: baselineTime},
		"New title",
		"opened",
		baselineTime.Add(time.Hour),
	)
	if state != importItemUpdateAvailable {
		t.Fatalf("state=%q, want update_available", state)
	}
	if len(diffs) != 2 || diffs[0].Field != "title" || diffs[1].Field != "updatedAt" {
		t.Fatalf("diffs=%#v", diffs)
	}
}

func TestWorkItemImportGroupingUsesSquadAndQAPLabels(t *testing.T) {
	entry := workItemImportEntry{Labels: []string{"squad::Payments", "2026-qap4::committed"}}
	if got := workItemImportGroup(entry, importGroupSquad); got != "Payments" {
		t.Fatalf("squad group=%q", got)
	}
	if got := workItemImportGroup(entry, importGroupQAP); got != "2026-qap4" {
		t.Fatalf("QAP group=%q", got)
	}
}

func TestImportBatchReportRetriesOnlyFailures(t *testing.T) {
	succeeded := workItemImportEntry{Kind: domain.KindIssue, ProjectID: "api", IID: "1"}
	failed := workItemImportEntry{Kind: domain.KindIssue, ProjectID: "api", IID: "2"}
	report := importBatchReport{Items: []importBatchItemResult{
		{Entry: succeeded},
		{Entry: failed, Err: errors.New("boom")},
	}}
	entries := report.failedEntries()
	if len(entries) != 1 || entries[0].IID != "2" {
		t.Fatalf("failed entries=%#v", entries)
	}
}

func TestBlockedImportsCannotBeSelected(t *testing.T) {
	model := &workItemImportModel{
		Kind: domain.KindIssue,
		Items: []workItemImportEntry{{
			Kind: domain.KindIssue, ProjectPath: "group/missing", IID: "7", ImportState: importItemBlocked,
		}},
		Visible: []int{0}, Selected: map[string]bool{},
	}
	model.toggleCurrentSelection()
	if model.selectedCount() != 0 {
		t.Fatalf("blocked item was selected: %#v", model.Selected)
	}
}
