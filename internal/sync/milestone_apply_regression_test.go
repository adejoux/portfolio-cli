package sync

import (
	"github.com/adejoux/portfolio-cli/internal/domain"
	"testing"
)

func TestResolveMilestoneRefUnknownReturnsNil(t *testing.T) {
	m := &domain.Milestone{ID: "milestone-1", Slug: "release-1", Title: "Release 1"}
	refs := map[string]*domain.Milestone{m.ID: m}
	if got := resolveMilestoneRef(refs, "unknown"); got != nil {
		t.Fatalf("got %#v, want nil", got)
	}
}
func TestResolveMilestoneRefKnownForms(t *testing.T) {
	m := &domain.Milestone{ID: "milestone-1", Slug: "release-1", Title: "Release 1"}
	refs := map[string]*domain.Milestone{m.ID: m}
	for _, ref := range []string{"milestone-1", "release-1", "Release 1"} {
		if got := resolveMilestoneRef(refs, ref); got != m {
			t.Fatalf("%q not resolved", ref)
		}
	}
}
