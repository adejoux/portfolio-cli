package gitlab

import (
	"strings"
	"testing"
)

func TestGraphQLOperationRegistryCoversRuntimeOperations(t *testing.T) {
	registry := GraphQLOperationRegistry()
	got := map[OperationName]bool{}
	for _, op := range registry {
		got[op.Name] = true
		if strings.TrimSpace(op.Document) == "" {
			t.Fatalf("operation %s has no document", op.Name)
		}
	}
	for _, want := range []OperationName{
		OpWorkItemTypes,
		OpWorkItem,
		OpWorkItemByIID,
		OpWorkItemChildren,
		OpCreateWorkItem,
		OpUpdateWorkItem,
		OpAllowedStatuses,
		OpRecentGroupWorkItems,
		OpUpdatedGroupWorkItems,
		OpStatusInputSchema,
		OpWorkItemsBatchSummary,
		OpWorkItemsBatchDetails,
		OpWorkItemsBatchMembers,
	} {
		if !got[want] {
			t.Fatalf("operation %s missing from registry", want)
		}
	}
}

func TestBatchQueryUsesRegisteredOperationNames(t *testing.T) {
	q, _ := buildWorkItemBatchQuery([]string{"gid://gitlab/WorkItem/1"}, workItemSummaryGraphQLFields)
	if !strings.HasPrefix(q, "query "+string(OpWorkItemsBatchSummary)+"(") {
		t.Fatalf("summary batch operation name not registered: %s", q)
	}
	q, _ = buildWorkItemBatchQuery([]string{"gid://gitlab/WorkItem/1"}, workItemMemberGraphQLFields)
	if !strings.HasPrefix(q, "query "+string(OpWorkItemsBatchMembers)+"(") {
		t.Fatalf("member batch operation name not registered: %s", q)
	}
	q, _ = buildWorkItemBatchQuery([]string{"gid://gitlab/WorkItem/1"}, workItemGraphQLFields)
	if !strings.HasPrefix(q, "query "+string(OpWorkItemsBatchDetails)+"(") {
		t.Fatalf("detail batch operation name not registered: %s", q)
	}
}
