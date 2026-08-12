package sync

import (
	"testing"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestReconcileActionPullWhenOnlyRemoteChanged(t *testing.T) {
	local := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Local", State: "open"}
	base := SnapshotItem{ID: local.ID, Checksum: Checksum(local), RemoteChecksum: RemoteWorkItemChecksum(gitlabremote.WorkItem{Title: "Local", State: "OPEN"})}
	remote := gitlabremote.WorkItem{Title: "Changed in GitLab", State: "OPEN", UpdatedAt: time.Now()}
	if got := reconcileAction(local, base, true, remote); got != ActionPull {
		t.Fatalf("expected pull, got %s", got)
	}
}

func TestReconcileActionConflictWhenBothChanged(t *testing.T) {
	baseLocal := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Base", State: "open"}
	local := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Title: "Local change", State: "open"}
	baseRemote := gitlabremote.WorkItem{Title: "Base", State: "OPEN"}
	remote := gitlabremote.WorkItem{Title: "Remote change", State: "OPEN"}
	base := SnapshotItem{ID: local.ID, Checksum: Checksum(baseLocal), RemoteChecksum: RemoteWorkItemChecksum(baseRemote)}
	if got := reconcileAction(local, base, true, remote); got != ActionConflict {
		t.Fatalf("expected conflict, got %s", got)
	}
}
