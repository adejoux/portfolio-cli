package sync

import (
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// Dormancy decides which linked items a sync no longer verifies one by one.
//
// A work item is dormant when it is closed, was closed at the last sync, is
// unchanged locally since then, has no pending GitLab change, and GitLab has
// not changed it since the cutoff. A dormant item is left out of full
// verifications, but the incremental feed still lists it when someone
// changes it in GitLab: it is then read, pulled and active again. A local
// edit makes it active at once. The cost is that the deletion of a dormant
// item in GitLab is no longer detected.
type Dormancy struct {
	cutoff time.Time
}

// NewDormancy reads sync.dormant_after; the zero Dormancy keeps every item
// active.
func NewDormancy(cfg config.Config, now time.Time) (Dormancy, error) {
	after, err := cfg.Sync.DormantAfterDuration()
	if err != nil || after <= 0 {
		return Dormancy{}, err
	}
	return Dormancy{cutoff: now.Add(-after)}, nil
}

// Enabled reports whether any item can be dormant.
func (d Dormancy) Enabled() bool {
	return !d.cutoff.IsZero()
}

// WorkItem reports whether item is dormant for remoteName.
func (d Dormancy) WorkItem(item *domain.WorkItem, remoteName string, snapshot Snapshot) bool {
	if !d.Enabled() || item == nil {
		return false
	}
	ref, linked := item.Remotes[remoteName]
	if !linked || strings.TrimSpace(ref.ID) == "" {
		return false
	}
	prev, known := snapshot.Items[item.ID]
	if !known || !isClosed(item.State) || !isClosed(prev.State) || prev.Checksum != Checksum(item) {
		return false
	}
	if _, pending := snapshot.PendingRemoteChanges[ref.ID]; pending {
		return false
	}
	return !prev.RemoteUpdatedAt.IsZero() && prev.RemoteUpdatedAt.Before(d.cutoff)
}

// WorkItems returns the IDs of the dormant items.
func (d Dormancy) WorkItems(items []*domain.WorkItem, remoteName string, snapshot Snapshot) map[string]bool {
	dormant := map[string]bool{}
	if !d.Enabled() {
		return dormant
	}
	for _, item := range items {
		if d.WorkItem(item, remoteName, snapshot) {
			dormant[item.ID] = true
		}
	}
	return dormant
}

// Milestone reports whether a milestone is dormant: closed, with every work
// item that uses it dormant. Its tracked collection is then not read again.
func (d Dormancy) Milestone(milestone *domain.Milestone, items []*domain.WorkItem, dormantItems map[string]bool) bool {
	if !d.Enabled() || milestone == nil || !isClosed(milestone.State) {
		return false
	}
	for _, item := range items {
		if item == nil || !milestoneRefersTo(item.Milestone, milestone) {
			continue
		}
		if !dormantItems[item.ID] {
			return false
		}
	}
	return true
}

func isClosed(state string) bool {
	return strings.EqualFold(strings.TrimSpace(state), "closed")
}

func milestoneRefersTo(value string, milestone *domain.Milestone) bool {
	value = strings.TrimSpace(value)
	return value != "" && (value == milestone.ID || value == milestone.Slug || strings.EqualFold(value, milestone.Title))
}
