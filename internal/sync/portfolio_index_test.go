package sync

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestPortfolioIndexResolvesItemReferences(t *testing.T) {
	item := &domain.WorkItem{
		ID:    "iss_1",
		Slug:  "authentication",
		Title: "Authentication",
		Remotes: map[string]domain.RemoteRef{
			"gitlab-main": {ID: "gid://gitlab/WorkItem/42"},
		},
	}
	idx := NewPortfolioIndex([]*domain.WorkItem{item}, nil, nil, "gitlab-main")

	for _, ref := range []string{"iss_1", "authentication", "Authentication", "authentication"} {
		if got := idx.Item(ref); got != item {
			t.Fatalf("Item(%q) = %#v, want item", ref, got)
		}
	}
	if got := idx.ItemByRemoteID("gid://gitlab/WorkItem/42"); got != item {
		t.Fatalf("remote lookup = %#v, want item", got)
	}
}

func TestPortfolioIndexResolvesMilestoneAndProject(t *testing.T) {
	milestone := &domain.Milestone{ID: "mil_1", Slug: "q3", Title: "2026 Q3"}
	project := &domain.Project{ID: "platform-api", Name: "Platform API"}
	idx := NewPortfolioIndex(nil, []*domain.Milestone{milestone}, []*domain.Project{project}, "")

	if got := idx.Milestone("2026 q3"); got != milestone {
		t.Fatalf("milestone title lookup = %#v", got)
	}
	if got := idx.Project("platform-api"); got != project {
		t.Fatalf("project lookup = %#v", got)
	}
}

func TestPortfolioIndexKeepsFirstDuplicateTitleLikePreviousLinearLookup(t *testing.T) {
	first := &domain.WorkItem{ID: "iss_1", Title: "Same"}
	second := &domain.WorkItem{ID: "iss_2", Title: "Same"}
	idx := NewPortfolioIndex([]*domain.WorkItem{first, second}, nil, nil, "")

	if got := idx.Item("Same"); got != first {
		t.Fatalf("duplicate title lookup = %#v, want first item", got)
	}
}

func BenchmarkPortfolioIndexLookup(b *testing.B) {
	items := make([]*domain.WorkItem, 10000)
	for i := range items {
		items[i] = &domain.WorkItem{ID: "item-" + string(rune(i+1000)), Slug: "slug-" + string(rune(i+1000))}
	}
	target := items[len(items)-1]
	idx := NewPortfolioIndex(items, nil, nil, "")

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if idx.Item(target.ID) == nil {
			b.Fatal("missing item")
		}
	}
}
