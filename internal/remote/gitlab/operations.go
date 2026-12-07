package gitlab

// OperationName identifies a GraphQL operation used by Portfolio.
type OperationName string

const (
	OpWorkItemTypes         OperationName = "WorkItemTypes"
	OpWorkItem              OperationName = "WorkItem"
	OpWorkItemByIID         OperationName = "WorkItemByIID"
	OpWorkItemChildren      OperationName = "WorkItemChildren"
	OpCreateWorkItem        OperationName = "CreateWorkItem"
	OpUpdateWorkItem        OperationName = "UpdateWorkItem"
	OpAllowedStatuses       OperationName = "AllowedStatuses"
	OpRecentGroupWorkItems  OperationName = "RecentGroupWorkItems"
	OpUpdatedGroupWorkItems OperationName = "UpdatedGroupWorkItems"
	OpStatusInputSchema     OperationName = "WorkItemStatusInputSchema"
	OpWorkItemsBatchSummary OperationName = "WorkItemsBatchSummary"
	OpWorkItemsBatchDetails OperationName = "WorkItemsBatchDetails"
	OpWorkItemsBatchMembers OperationName = "WorkItemsBatchMembers"
	// OpWorkItemsBatchClosingMRs reads the merge requests that close work
	// items, for release notes.
	OpWorkItemsBatchClosingMRs OperationName = "WorkItemsBatchClosingMergeRequests"
)

// SchemaRequirement is also consumed by Doctor. Runtime and diagnostics
// therefore share one operation registry rather than maintaining parallel lists.
type SchemaRequirement struct {
	Type        string
	Field       string
	Arguments   []string
	InputType   string
	InputFields []string
}

type GraphQLOperation struct {
	Name         OperationName
	Document     string
	Requirements []SchemaRequirement
	ReadOnly     bool
}

func graphQLOperations() map[OperationName]GraphQLOperation {
	return map[OperationName]GraphQLOperation{
		OpWorkItemTypes: {
			Name: OpWorkItemTypes, ReadOnly: true,
			Document: `query WorkItemTypes($path: ID!) {
			  namespace(fullPath: $path) { workItemTypes { nodes { id name } } }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Namespace", Field: "workItemTypes"},
			},
		},
		OpWorkItem: {
			Name: OpWorkItem, ReadOnly: true,
			Document: `query WorkItem($id: WorkItemID!) {
			  workItem(id: $id) {
			    ` + workItemGraphQLFields + `
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpWorkItemByIID: {
			Name: OpWorkItemByIID, ReadOnly: true,
			Document: `query WorkItemByIID($path: ID!, $iid: String!) {
			  namespace(fullPath: $path) {
			    workItem(iid: $iid) {
			      ` + workItemGraphQLFields + `
			    }
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Namespace", Field: "workItem", Arguments: []string{"iid"}},
			},
		},
		OpWorkItemChildren: {
			Name: OpWorkItemChildren, ReadOnly: true,
			Document: `query WorkItemChildren($id: WorkItemID!, $after: String) {
			  workItem(id: $id) {
			    widgets {
			      ... on WorkItemWidgetHierarchy {
			        children(first: 100, after: $after) {
			          nodes { id }
			          pageInfo { hasNextPage endCursor }
			        }
			      }
			    }
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpCreateWorkItem: {
			Name: OpCreateWorkItem,
			Document: `mutation CreateWorkItem($input: WorkItemCreateInput!) {
			  workItemCreate(input: $input) {
			    workItem { ` + workItemGraphQLFields + ` }
			    errors
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Mutation", Field: "workItemCreate", Arguments: []string{"input"}},
				{InputType: "WorkItemCreateInput", InputFields: []string{
					"namespacePath", "workItemTypeId", "title", "descriptionWidget",
					"hierarchyWidget", "labelsWidget", "assigneesWidget", "milestoneWidget", "weightWidget",
				}},
			},
		},
		OpUpdateWorkItem: {
			Name: OpUpdateWorkItem,
			Document: `mutation UpdateWorkItem($input: WorkItemUpdateInput!) {
			  workItemUpdate(input: $input) {
			    workItem { ` + workItemGraphQLFields + ` }
			    errors
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Mutation", Field: "workItemUpdate", Arguments: []string{"input"}},
				{InputType: "WorkItemUpdateInput", InputFields: []string{
					"id", "title", "descriptionWidget", "stateEvent", "hierarchyWidget",
					"labelsWidget", "assigneesWidget", "milestoneWidget", "statusWidget", "weightWidget",
				}},
			},
		},
		OpAllowedStatuses: {
			Name: OpAllowedStatuses, ReadOnly: true,
			Document: `query AllowedStatuses {
			  workItemAllowedStatuses(first: 100) {
			    nodes { id name category }
			  }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItemAllowedStatuses", Arguments: []string{"first"}},
			},
		},

		OpStatusInputSchema: {
			Name: OpStatusInputSchema, ReadOnly: true,
			Document: `query WorkItemStatusInputSchema {
			  updateInput: __type(name: "WorkItemUpdateInput") {
			    inputFields { name type { kind name ofType { kind name } } }
			  }
			  widgetStatusInput: __type(name: "WorkItemWidgetStatusInput") {
			    inputFields { name }
			  }
			  legacyStatusInput: __type(name: "StatusInput") {
			    inputFields { name }
			  }
			}`,
			Requirements: []SchemaRequirement{
				{InputType: "WorkItemUpdateInput", InputFields: []string{"statusWidget"}},
			},
		},
		OpWorkItemsBatchSummary: {
			Name: OpWorkItemsBatchSummary, ReadOnly: true,
			Document: `query WorkItemsBatchSummary($id0: WorkItemID!) {
			  w0: workItem(id: $id0) { ` + workItemSummaryGraphQLFields + ` }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpWorkItemsBatchDetails: {
			Name: OpWorkItemsBatchDetails, ReadOnly: true,
			Document: `query WorkItemsBatchDetails($id0: WorkItemID!) {
			  w0: workItem(id: $id0) { ` + workItemGraphQLFields + ` }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpWorkItemsBatchMembers: {
			Name: OpWorkItemsBatchMembers, ReadOnly: true,
			Document: `query WorkItemsBatchMembers($id0: WorkItemID!) {
			  w0: workItem(id: $id0) { ` + workItemMemberGraphQLFields + ` }
			}`,
			Requirements: []SchemaRequirement{
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpWorkItemsBatchClosingMRs: {
			Name: OpWorkItemsBatchClosingMRs, ReadOnly: true,
			Document: `query WorkItemsBatchClosingMergeRequests($id0: WorkItemID!) {
			  w0: workItem(id: $id0) { ` + workItemClosingMergeRequestsFields + ` }
			}`,
			Requirements: []SchemaRequirement{
				// Doctor does not introspect widget types; an instance without
				// the development widget answers with an error, which release
				// notes report as a warning.
				{Type: "Query", Field: "workItem", Arguments: []string{"id"}},
			},
		},
		OpRecentGroupWorkItems: {
			Name: OpRecentGroupWorkItems, ReadOnly: true,
			Document: `query RecentGroupWorkItems($groupPath: ID!, $types: [IssueType!], $first: Int!, $after: String) {
			  group(fullPath: $groupPath) {
			    workItems(types: $types, first: $first, after: $after, sort: CREATED_DESC, includeDescendants: true) {
			      nodes {
			        id iid title state createdAt updatedAt webUrl
			        workItemType { name }
			        namespace { fullPath }
			      }
			      pageInfo { hasNextPage endCursor }
			    }
			  }
			}`,
			Requirements: []SchemaRequirement{
				// Without includeDescendants GitLab leaves out work items
				// of subgroups and their projects.
				{Type: "Group", Field: "workItems", Arguments: []string{"types", "first", "after", "sort", "includeDescendants"}},
			},
		},
		OpUpdatedGroupWorkItems: {
			Name: OpUpdatedGroupWorkItems, ReadOnly: true,
			Document: `query UpdatedGroupWorkItems($groupPath: ID!, $types: [IssueType!], $first: Int!, $after: String) {
			  group(fullPath: $groupPath) {
			    workItems(types: $types, first: $first, after: $after, sort: UPDATED_DESC, includeDescendants: true) {
			      nodes {
			        id iid title state createdAt updatedAt webUrl
			        workItemType { name }
			        namespace { fullPath }
			      }
			      pageInfo { hasNextPage endCursor }
			    }
			  }
			}`,
			Requirements: []SchemaRequirement{
				// Without includeDescendants GitLab leaves out work items
				// of subgroups and their projects.
				{Type: "Group", Field: "workItems", Arguments: []string{"types", "first", "after", "sort", "includeDescendants"}},
			},
		},
	}
}

func GraphQLOperationRegistry() []GraphQLOperation {
	all := graphQLOperations()
	order := []OperationName{
		OpWorkItemTypes, OpWorkItem, OpWorkItemByIID, OpWorkItemChildren,
		OpCreateWorkItem, OpUpdateWorkItem, OpAllowedStatuses, OpRecentGroupWorkItems, OpUpdatedGroupWorkItems,
		OpStatusInputSchema, OpWorkItemsBatchSummary, OpWorkItemsBatchDetails, OpWorkItemsBatchMembers, OpWorkItemsBatchClosingMRs,
	}
	out := make([]GraphQLOperation, 0, len(order))
	for _, name := range order {
		out = append(out, all[name])
	}
	return out
}

func operationDocument(name OperationName) string {
	return graphQLOperations()[name].Document
}

func batchOperationName(fields string) OperationName {
	if fields == workItemSummaryGraphQLFields {
		return OpWorkItemsBatchSummary
	}
	if fields == workItemMemberGraphQLFields {
		return OpWorkItemsBatchMembers
	}
	return OpWorkItemsBatchDetails
}
