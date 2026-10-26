package server

import (
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

func TestWorkItemImportState(t *testing.T) {
	local := &domain.WorkItem{Title: "OAuth", State: "open"}
	baselineTime := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name       string
		local      *domain.WorkItem
		baseline   portfoliosync.SnapshotItem
		title      string
		state      string
		updatedAt  time.Time
		wantStatus string
		wantDiffs  int
	}{
		{name: "new", title: "OAuth", state: "opened", wantStatus: importStatusNew},
		{name: "up to date", local: local, title: "OAuth", state: "opened", wantStatus: importStatusUpToDate},
		{name: "visible difference", local: local, title: "OAuth v2", state: "opened", wantStatus: importStatusUpdateAvailable, wantDiffs: 1},
		{
			name: "newer remote baseline", local: local,
			baseline: portfoliosync.SnapshotItem{RemoteUpdatedAt: baselineTime},
			title:    "OAuth", state: "opened", updatedAt: baselineTime.Add(time.Minute),
			wantStatus: importStatusUpdateAvailable, wantDiffs: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, diffs := workItemImportState(tt.local, tt.baseline, tt.title, tt.state, tt.updatedAt)
			if status != tt.wantStatus || len(diffs) != tt.wantDiffs {
				t.Fatalf("status=%q diffs=%v, want %q and %d diff(s)", status, diffs, tt.wantStatus, tt.wantDiffs)
			}
		})
	}
}

func TestProjectAndMilestoneImportStates(t *testing.T) {
	projectStatus, projectDiffs := projectImportState(
		&domain.Project{Name: "API", Description: "old"}, "API", "new",
	)
	if projectStatus != importStatusUpdateAvailable || len(projectDiffs) != 1 || projectDiffs[0].Field != "description" {
		t.Fatalf("project status=%q diffs=%v", projectStatus, projectDiffs)
	}

	milestoneStatus, milestoneDiffs := milestoneImportState(
		&domain.Milestone{Title: "Q4", State: "active", DueDate: "2026-12-01"},
		"Q4", "active", "", "", "2026-12-15",
	)
	if milestoneStatus != importStatusUpdateAvailable || len(milestoneDiffs) != 1 || milestoneDiffs[0].Field != "dueDate" {
		t.Fatalf("milestone status=%q diffs=%v", milestoneStatus, milestoneDiffs)
	}
}

func TestWorkItemImportStateIgnoresSubSecondTimestamps(t *testing.T) {
	graphQL := time.Date(2026, 10, 26, 10, 15, 42, 0, time.UTC)
	local := &domain.WorkItem{Title: "OAuth", State: "open"}
	state, diffs := workItemImportState(local, portfoliosync.SnapshotItem{RemoteUpdatedAt: graphQL}, "OAuth", "opened", graphQL.Add(517*time.Millisecond))
	if state != importStatusUpToDate {
		t.Fatalf("state=%s diffs=%v", state, diffs)
	}
}
