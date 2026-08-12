package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestStatusParticipatesInWorkItemDiff(t *testing.T) {
	local := ItemState{Title: "Issue", State: "open", Status: "In progress"}
	remote := ItemState{Title: "Issue", State: "open", Status: "Done"}
	diffs := DiffStates(local, remote, domain.KindIssue)
	found := false
	for _, d := range diffs {
		if d.Field == "status" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected status diff")
	}
}

func TestRemoteWorkItemChecksumIncludesStatus(t *testing.T) {
	a := gitlabremote.WorkItem{ID: "1", Title: "Issue", State: "open", Status: "To do"}
	b := a
	b.Status = "In progress"
	if RemoteWorkItemChecksum(a) == RemoteWorkItemChecksum(b) {
		t.Fatal("status must affect remote checksum")
	}
}
