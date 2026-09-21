package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestMissingWeightKeepsLegacyChecksums(t *testing.T) {
	local := &domain.WorkItem{Title: "Epic", Description: "Description", State: "open", Status: "To do", Parent: "parent", Milestone: "milestone", Labels: []string{"label"}, Assignees: []string{"user"}, DependsOn: []string{"dependency"}}
	legacyLocal := struct {
		Title       string
		Description string
		State       string
		Status      string
		Parent      string
		Milestone   string
		Labels      []string
		Assignees   []string
		DependsOn   []string
	}{
		Title: local.Title, Description: local.Description, State: local.State, Status: local.Status,
		Parent: local.Parent, Milestone: local.Milestone, Labels: local.Labels, Assignees: local.Assignees,
		DependsOn: local.DependsOn,
	}
	legacyLocalChecksum := testChecksum(legacyLocal)
	if got, want := Checksum(local), legacyLocalChecksum; got != want {
		t.Fatalf("nil weight changed legacy local checksum: got %q want %q", got, want)
	}

	remote := gitlabremote.WorkItem{Title: "Epic", Description: "Description", State: "OPEN", Status: "To do", ParentID: "parent", MilestoneID: "milestone", Labels: []string{"label"}, Assignees: []string{"user"}}
	legacyRemote := struct {
		Title       string
		Description string
		State       string
		Status      string
		ParentID    string
		MilestoneID string
		Labels      []string
		Assignees   []string
	}{
		Title: remote.Title, Description: remote.Description, State: "open", Status: remote.Status,
		ParentID: remote.ParentID, MilestoneID: remote.MilestoneID, Labels: remote.Labels, Assignees: remote.Assignees,
	}
	legacyRemoteChecksum := testChecksum(legacyRemote)
	if got, want := RemoteWorkItemChecksum(remote), legacyRemoteChecksum; got != want {
		t.Fatalf("nil weight changed legacy remote checksum: got %q want %q", got, want)
	}

	baseline := SnapshotItem{Checksum: legacyLocalChecksum, RemoteChecksum: legacyRemoteChecksum}
	if got := reconcileAction(local, baseline, true, remote); got != ActionNoop {
		t.Fatalf("legacy baseline produced %q, want %q", got, ActionNoop)
	}
}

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

func testChecksum(value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
