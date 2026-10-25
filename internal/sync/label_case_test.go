package sync

import (
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestCreateKeepsLabelCase(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.labels["Backend"] = 10
	f.gitlab.labels["Team::API"] = 11
	epic := f.issue(t, "epc_a", "Epic", "", func(i *domain.WorkItem) {
		i.Kind, i.Project = domain.KindEpic, ""
		i.Labels = []string{"Team::API"}
	})
	issue := f.issue(t, "iss_a", "Issue", "", func(i *domain.WorkItem) { i.Labels = []string{"Backend", "Team::API"} })

	result, err := f.apply(t, []*domain.WorkItem{epic, issue}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Created != 2 {
		t.Fatalf("result = %+v", result)
	}
	if got := strings.Join(f.gitlab.itemByTitle("Issue").Labels, ","); got != "Backend,Team::API" {
		t.Fatalf("issue labels in GitLab = %q", got)
	}
	if got := strings.Join(f.gitlab.itemByTitle("Epic").Labels, ","); got != "Team::API" {
		t.Fatalf("epic labels in GitLab = %q", got)
	}
	// The next run sees both sides as identical: nothing to do.
	result, err = f.apply(t, []*domain.WorkItem{epic, issue}, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 0 || result.Blocked != 0 {
		t.Fatalf("second run = %+v", result)
	}
}

func TestLabelsDifferingOnlyByCaseAreDistinct(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.labels["Backend"] = 10 // "backend" (ID 1) also exists
	upper := f.issue(t, "iss_upper", "Upper", "", func(i *domain.WorkItem) { i.Labels = []string{"Backend"} })
	lower := f.issue(t, "iss_lower", "Lower", "", func(i *domain.WorkItem) { i.Labels = []string{"backend"} })

	if _, err := f.apply(t, []*domain.WorkItem{upper, lower}, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.gitlab.itemByTitle("Upper").Labels, ","); got != "Backend" {
		t.Fatalf("Upper labels = %q", got)
	}
	if got := strings.Join(f.gitlab.itemByTitle("Lower").Labels, ","); got != "backend" {
		t.Fatalf("Lower labels = %q", got)
	}
}

func TestLabelWithOtherCaseIsBlockedWithTheGitLabSpelling(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.labels["Security"] = 12
	item := f.issue(t, "iss_a", "Issue", "", func(i *domain.WorkItem) { i.Labels = []string{"security"} })

	result, err := f.apply(t, []*domain.WorkItem{item}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	blocked := blockedItem(result, "iss_a")
	if blocked == nil || !strings.Contains(blocked.Reason, `"Security" exists`) || !strings.Contains(blocked.Hint, `to "Security"`) {
		t.Fatalf("expected a case hint, got %+v", result)
	}
}
