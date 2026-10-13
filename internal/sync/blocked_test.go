package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestMilestoneBlockReasonUnknownLocalMilestone(t *testing.T) {
	item := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Milestone: "mil_missing"}
	if got := milestoneBlockReason(item, nil, "gitlab-main"); got == "" {
		t.Fatal("expected missing milestone to block item")
	}
}

func TestMilestoneBlockReasonEmptyMilestone(t *testing.T) {
	item := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue}
	if got := milestoneBlockReason(item, nil, "gitlab-main"); got != "" {
		t.Fatalf("expected no block, got %q", got)
	}
}

func TestResolveMilestoneRef(t *testing.T) {
	m := &domain.Milestone{ID: "mil_1", Slug: "q3"}
	refs := map[string]*domain.Milestone{"mil_1": m, "q3": m}
	if got := resolveMilestoneRef(refs, "mil_1"); got != m {
		t.Fatal("expected milestone by id")
	}
}

func TestParentBlockReasonUnknownLocalParent(t *testing.T) {
	item := &domain.WorkItem{ID: "iss_1", Kind: domain.KindIssue, Parent: "epc_deleted"}
	index := NewPortfolioIndex([]*domain.WorkItem{item}, nil, nil, "gitlab-main")
	if got := parentBlockReason(item, index, "gitlab-main"); got == "" {
		t.Fatal("expected missing parent to block only the affected item")
	}
}
