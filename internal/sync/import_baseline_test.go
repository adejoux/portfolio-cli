package sync

import (
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestRecordImportedWorkItemMakesLaterLocalEditAnUpdate(t *testing.T) {
	store := NewStore(t.TempDir())
	remoteName := "gitlab-main"

	remote := gitlabremote.WorkItem{
		ID:          "gid://gitlab/WorkItem/42",
		IID:         "42",
		Kind:        domain.KindIssue,
		Title:       "OAuth callback",
		Description: "Initial description",
		State:       "OPEN",
		Status:      "To do",
		UpdatedAt:   time.Date(2026, 8, 24, 7, 0, 0, 0, time.UTC),
		Labels:      []string{"backend"},
		Assignees:   []string{"alice"},
	}

	local := &domain.WorkItem{
		ID:          "iss_42",
		Slug:        "oauth-callback",
		Kind:        domain.KindIssue,
		Title:       remote.Title,
		Description: remote.Description,
		State:       "open",
		Status:      remote.Status,
		Project:     "api",
		Labels:      append([]string(nil), remote.Labels...),
		Assignees:   append([]string(nil), remote.Assignees...),
		Remotes: map[string]domain.RemoteRef{
			remoteName: {
				ID:        remote.ID,
				IID:       remote.IID,
				Reference: "#42",
			},
		},
	}

	if err := store.RecordImportedWorkItem(remoteName, local, remote); err != nil {
		t.Fatal(err)
	}

	snapshot, err := store.Load(remoteName)
	if err != nil {
		t.Fatal(err)
	}
	baseline, ok := snapshot.Items[local.ID]
	if !ok {
		t.Fatalf("missing baseline for %s: %#v", local.ID, snapshot.Items)
	}
	if baseline.Checksum != Checksum(local) {
		t.Fatalf("local checksum mismatch: %q != %q", baseline.Checksum, Checksum(local))
	}
	if baseline.RemoteChecksum != RemoteWorkItemChecksum(remote) {
		t.Fatalf("remote checksum mismatch")
	}
	if !baseline.RemoteUpdatedAt.Equal(remote.UpdatedAt) {
		t.Fatalf("remote updated at=%s want=%s", baseline.RemoteUpdatedAt, remote.UpdatedAt)
	}

	local.Title = "OAuth callback - local edit"
	if got := reconcileAction(local, baseline, true, remote); got != ActionUpdate {
		t.Fatalf("expected local-only edit after import baseline to be UPDATE, got %s", got)
	}
}

func TestRecordImportedWorkItemPreservesOtherSnapshotEntries(t *testing.T) {
	store := NewStore(t.TempDir())
	remoteName := "gitlab-main"

	if err := store.Save(Snapshot{
		Remote: remoteName,
		Items: map[string]SnapshotItem{
			"iss_existing": {
				ID: "iss_existing", Kind: domain.KindIssue, Title: "Existing",
				Checksum: "local", RemoteChecksum: "remote",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	remote := gitlabremote.WorkItem{
		ID: "gid://gitlab/WorkItem/2", IID: "2", Kind: domain.KindIssue,
		Title: "Imported", State: "OPEN",
	}
	item := &domain.WorkItem{
		ID: "iss_new", Kind: domain.KindIssue, Title: "Imported", State: "open",
		Remotes: map[string]domain.RemoteRef{
			remoteName: {ID: remote.ID, IID: remote.IID, Reference: "#2"},
		},
	}
	if err := store.RecordImportedWorkItem(remoteName, item, remote); err != nil {
		t.Fatal(err)
	}

	snapshot, err := store.Load(remoteName)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snapshot.Items["iss_existing"]; !ok {
		t.Fatalf("existing baseline was lost: %#v", snapshot.Items)
	}
	if _, ok := snapshot.Items["iss_new"]; !ok {
		t.Fatalf("new baseline was not added: %#v", snapshot.Items)
	}
}

func TestRecordImportedWorkItemDoesNotMaskRemoteChange(t *testing.T) {
	store := NewStore(t.TempDir())
	remoteName := "gitlab-main"

	remote := gitlabremote.WorkItem{
		ID: "gid://gitlab/WorkItem/3", IID: "3", Kind: domain.KindIssue,
		Title: "Base", State: "OPEN",
	}
	item := &domain.WorkItem{
		ID: "iss_3", Kind: domain.KindIssue, Title: "Base", State: "open",
		Remotes: map[string]domain.RemoteRef{
			remoteName: {ID: remote.ID, IID: remote.IID, Reference: "#3"},
		},
	}
	if err := store.RecordImportedWorkItem(remoteName, item, remote); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load(remoteName)
	if err != nil {
		t.Fatal(err)
	}
	baseline := snapshot.Items[item.ID]

	changedRemote := remote
	changedRemote.Title = "Changed remotely"
	if got := reconcileAction(item, baseline, true, changedRemote); got != ActionPull {
		t.Fatalf("expected remote-only edit to be PULL, got %s", got)
	}
}
