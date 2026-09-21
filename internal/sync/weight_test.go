package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestWeightParticipatesInDiffAndChecksums(t *testing.T) {
	localWeight, remoteWeight := 3, 5
	local := ItemState{Title: "Epic", State: "open", Weight: &localWeight}
	remote := ItemState{Title: "Epic", State: "open", Weight: &remoteWeight}
	diffs := DiffStates(local, remote, domain.KindEpic)
	if len(diffs) != 1 || diffs[0].Field != "weight" || diffs[0].Local != "3" || diffs[0].Remote != "5" {
		t.Fatalf("diffs=%#v", diffs)
	}

	a := &domain.WorkItem{Title: "Epic", State: "open", Weight: &localWeight}
	b := *a
	b.Weight = &remoteWeight
	if Checksum(a) == Checksum(&b) {
		t.Fatal("local checksum must include weight")
	}

	ra := gitlabremote.WorkItem{Title: "Epic", State: "open", Weight: &localWeight}
	rb := ra
	rb.Weight = &remoteWeight
	if RemoteWorkItemChecksum(ra) == RemoteWorkItemChecksum(rb) {
		t.Fatal("remote checksum must include weight")
	}
}
