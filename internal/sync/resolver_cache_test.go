package sync

import (
	"context"
	"fmt"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

type countingResolver struct {
	labelCalls  int
	userCalls   int
	statusCalls int
	typeCalls   int
}

func (f *countingResolver) ResolveLabels(_ context.Context, scope, path string, names []string) ([]string, error) {
	f.labelCalls++
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = "label:" + scope + ":" + path + ":" + name
	}
	return out, nil
}

func (f *countingResolver) ResolveUsers(_ context.Context, names []string) ([]string, error) {
	f.userCalls++
	if len(names) != 1 {
		return nil, fmt.Errorf("test resolver expects one user at a time")
	}
	return []string{"user:" + names[0]}, nil
}

func (f *countingResolver) ResolveStatus(_ context.Context, name string) (string, error) {
	f.statusCalls++
	return "status:" + name, nil
}

func (f *countingResolver) WorkItemTypeID(_ context.Context, path string, kind domain.Kind) (string, error) {
	f.typeCalls++
	return "type:" + path + ":" + string(kind), nil
}

func TestResolverCacheReusesLabelsWithinSameScope(t *testing.T) {
	fake := &countingResolver{}
	cache := newResolverCache(fake)
	ctx := context.Background()

	first, err := cache.ResolveLabels(ctx, "project", "acme/api", []string{"backend", "platform"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := cache.ResolveLabels(ctx, "project", "acme/api", []string{"platform", "backend"})
	if err != nil {
		t.Fatal(err)
	}

	if fake.labelCalls != 1 {
		t.Fatalf("label resolver calls = %d, want 1", fake.labelCalls)
	}
	if len(first) != 2 || len(second) != 2 {
		t.Fatal("unexpected resolved labels")
	}
}

func TestResolverCacheSeparatesLabelsByProject(t *testing.T) {
	fake := &countingResolver{}
	cache := newResolverCache(fake)
	ctx := context.Background()

	_, _ = cache.ResolveLabels(ctx, "project", "acme/api", []string{"backend"})
	_, _ = cache.ResolveLabels(ctx, "project", "acme/worker", []string{"backend"})

	if fake.labelCalls != 2 {
		t.Fatalf("label resolver calls = %d, want 2", fake.labelCalls)
	}
}

func TestResolverCacheReusesUsersAcrossCombinations(t *testing.T) {
	fake := &countingResolver{}
	cache := newResolverCache(fake)
	ctx := context.Background()

	_, err := cache.ResolveUsers(ctx, []string{"alain", "alice"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = cache.ResolveUsers(ctx, []string{"alice", "alain"})
	if err != nil {
		t.Fatal(err)
	}

	if fake.userCalls != 2 {
		t.Fatalf("user resolver calls = %d, want 2 total unique users", fake.userCalls)
	}
}

func TestResolverCacheReusesStatusAndWorkItemType(t *testing.T) {
	fake := &countingResolver{}
	cache := newResolverCache(fake)
	ctx := context.Background()

	for range 100 {
		if _, err := cache.ResolveStatus(ctx, "In progress"); err != nil {
			t.Fatal(err)
		}
		if _, err := cache.WorkItemTypeID(ctx, "acme/api", domain.KindIssue); err != nil {
			t.Fatal(err)
		}
	}

	if fake.statusCalls != 1 {
		t.Fatalf("status resolver calls = %d, want 1", fake.statusCalls)
	}
	if fake.typeCalls != 1 {
		t.Fatalf("work item type resolver calls = %d, want 1", fake.typeCalls)
	}
}
