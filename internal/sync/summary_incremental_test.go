package sync

import (
	"testing"
	"time"

	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestRemoteSummaryUnchangedTimestampSkipsDetails(t *testing.T) {
	ts := time.Date(2026, 8, 13, 8, 0, 0, 0, time.UTC)
	prev := SnapshotItem{RemoteUpdatedAt: ts}
	summary := gitlabremote.WorkItem{UpdatedAt: ts}
	if remoteSummaryMayHaveChanged(prev, summary) {
		t.Fatal("same updatedAt should not require detail fetch")
	}
}

func TestRemoteSummaryNewerTimestampNeedsDetails(t *testing.T) {
	ts := time.Date(2026, 8, 13, 8, 0, 0, 0, time.UTC)
	prev := SnapshotItem{RemoteUpdatedAt: ts}
	summary := gitlabremote.WorkItem{UpdatedAt: ts.Add(time.Second)}
	if !remoteSummaryMayHaveChanged(prev, summary) {
		t.Fatal("newer updatedAt must require detail fetch")
	}
}
