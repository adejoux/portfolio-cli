package gitlab

import (
	"strings"
	"testing"
)

func TestSummaryBatchOmitsExpensiveWidgets(t *testing.T) {
	query, _ := buildWorkItemBatchQuery([]string{"gid://gitlab/WorkItem/1"}, workItemSummaryGraphQLFields)
	for _, expensive := range []string{
		"WorkItemWidgetDescription",
		"WorkItemWidgetLabels",
		"WorkItemWidgetAssignees",
		"WorkItemWidgetHierarchy",
		"WorkItemWidgetMilestone",
	} {
		if strings.Contains(query, expensive) {
			t.Fatalf("summary query unexpectedly contains %s", expensive)
		}
	}
	if !strings.Contains(query, "WorkItemWidgetStatus") {
		t.Fatal("summary query should retain lightweight status")
	}
}

func TestDetailBatchUsesSmallProactiveChunk(t *testing.T) {
	if !strings.Contains(workItemGraphQLFields, "WorkItemWidgetWeight") {
		t.Fatal("detail query should include weight")
	}
	if workItemDetailBatchMaxItems > 4 {
		t.Fatalf("detail batch max = %d, want <= 4 for low GraphQL complexity", workItemDetailBatchMaxItems)
	}
}

func TestComplexityErrorIsBatchLimit(t *testing.T) {
	err := fakeError("query has complexity of 260, which exceeds max complexity of 250")
	if !isBatchLimitError(err) {
		t.Fatal("complexity error should trigger adaptive split")
	}
}

type fakeError string

func (e fakeError) Error() string { return string(e) }
