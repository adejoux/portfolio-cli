package sync

import (
	"testing"
	"time"

	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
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

func TestRemotePlanUsesIncrementalFeedBetweenFullVerifications(t *testing.T) {
	now := time.Date(2026, time.September, 30, 8, 0, 0, 0, time.UTC)
	snapshot := Snapshot{
		RemoteScanAt:     now.Add(-time.Hour),
		RemoteFullScanAt: now.Add(-time.Hour),
	}
	if remoteFullVerificationDue(snapshot, now, false) {
		t.Fatal("recent full verification should keep the next plan incremental")
	}
	if !remoteFullVerificationDue(snapshot, now.Add(24*time.Hour), false) {
		t.Fatal("a daily safety verification should become due")
	}
	if !remoteFullVerificationDue(snapshot, now, true) {
		t.Fatal("explicit full verification must override the interval")
	}
}
