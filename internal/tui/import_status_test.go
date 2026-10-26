package tui

import (
	"errors"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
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

// The issue import list reads GitLab REST, whose timestamps have
// milliseconds; the baseline recorded by an import comes from GraphQL, in
// whole seconds. A freshly imported issue must not look updated.
func TestImportStateIgnoresSubSecondTimestampDifferences(t *testing.T) {
	graphQL := time.Date(2026, 10, 26, 10, 15, 42, 0, time.UTC)
	rest := graphQL.Add(517 * time.Millisecond)
	local := &domain.WorkItem{Title: "Payment retries", State: "open"}
	baseline := portfoliosync.SnapshotItem{RemoteUpdatedAt: graphQL}

	if state, diffs := workItemTUIImportState(local, baseline, "Payment retries", "opened", rest); state != importItemUpToDate {
		t.Fatalf("state=%s diffs=%v", state, diffs)
	}
	if state, _ := workItemTUIImportState(local, baseline, "Payment retries", "opened", graphQL.Add(time.Second)); state != importItemUpdateAvailable {
		t.Fatalf("a later update must still be reported, got %s", state)
	}
}
