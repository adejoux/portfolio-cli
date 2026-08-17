package gitlab

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

type GraphQLCheck struct {
	ID      string         `json:"id"`
	Status  string         `json:"status"`
	Message string         `json:"message,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

type GraphQLDiagnostics struct {
	StatusInputField string         `json:"status_input_field,omitempty"`
	Checks           []GraphQLCheck `json:"checks"`
}

type introspectionField struct {
	Name string `json:"name"`
	Args []struct {
		Name string `json:"name"`
	} `json:"args"`
}

type introspectionType struct {
	Name        string               `json:"name"`
	Fields      []introspectionField `json:"fields"`
	InputFields []struct {
		Name string `json:"name"`
	} `json:"inputFields"`
	EnumValues []struct {
		Name string `json:"name"`
	} `json:"enumValues"`
}

func (c *Client) DiagnoseGraphQL(ctx context.Context, groupPath string, full bool) (GraphQLDiagnostics, error) {
	const q = `query PortfolioDoctorSchema {
      queryType: __type(name: "Query") { fields { name args { name } } }
      mutationType: __type(name: "Mutation") { fields { name args { name } } }
      groupType: __type(name: "Group") { fields { name args { name } } }
      namespaceType: __type(name: "Namespace") { fields { name args { name } } }
      workItemType: __type(name: "WorkItem") { fields { name args { name } } }
      createInput: __type(name: "WorkItemCreateInput") { inputFields { name } }
      updateInput: __type(name: "WorkItemUpdateInput") { inputFields { name } }
      statusInput: __type(name: "WorkItemWidgetStatusInput") { inputFields { name } }
      legacyStatusInput: __type(name: "StatusInput") { inputFields { name } }
      issueType: __type(name: "IssueType") { enumValues { name } }
    }`
	var data struct {
		QueryType         *introspectionType `json:"queryType"`
		MutationType      *introspectionType `json:"mutationType"`
		GroupType         *introspectionType `json:"groupType"`
		NamespaceType     *introspectionType `json:"namespaceType"`
		WorkItemType      *introspectionType `json:"workItemType"`
		CreateInput       *introspectionType `json:"createInput"`
		UpdateInput       *introspectionType `json:"updateInput"`
		StatusInput       *introspectionType `json:"statusInput"`
		LegacyStatusInput *introspectionType `json:"legacyStatusInput"`
		IssueType         *introspectionType `json:"issueType"`
	}
	if err := c.graphql(ctx, q, nil, &data); err != nil {
		return GraphQLDiagnostics{}, fmt.Errorf("GraphQL introspection: %w", err)
	}

	var out GraphQLDiagnostics

	types := map[string]*introspectionType{
		"Query":     data.QueryType,
		"Mutation":  data.MutationType,
		"Group":     data.GroupType,
		"Namespace": data.NamespaceType,
		"WorkItem":  data.WorkItemType,
	}
	inputTypes := map[string]*introspectionType{
		"WorkItemCreateInput": data.CreateInput,
		"WorkItemUpdateInput": data.UpdateInput,
	}

	for _, operation := range GraphQLOperationRegistry() {
		id := "graphql.operation." + strings.ToLower(string(operation.Name))
		failed := false
		for _, requirement := range operation.Requirements {
			if requirement.InputType != "" {
				typ := inputTypes[requirement.InputType]
				if typ == nil {
					out.Checks = append(out.Checks, GraphQLCheck{
						ID: id, Status: "error",
						Message: fmt.Sprintf("required input type %s is unavailable", requirement.InputType),
					})
					failed = true
					break
				}
				have := map[string]bool{}
				for _, field := range typ.InputFields {
					have[field.Name] = true
				}
				var missing []string
				for _, field := range requirement.InputFields {
					if !have[field] {
						missing = append(missing, field)
					}
				}
				if len(missing) > 0 {
					out.Checks = append(out.Checks, GraphQLCheck{
						ID: id, Status: "error",
						Message: fmt.Sprintf("%s missing input fields: %s", requirement.InputType, strings.Join(missing, ", ")),
					})
					failed = true
					break
				}
				continue
			}

			typ := types[requirement.Type]
			if typ == nil {
				out.Checks = append(out.Checks, GraphQLCheck{
					ID: id, Status: "error",
					Message: fmt.Sprintf("required GraphQL type %s is unavailable", requirement.Type),
				})
				failed = true
				break
			}
			found := false
			for _, field := range typ.Fields {
				if field.Name != requirement.Field {
					continue
				}
				found = true
				haveArgs := map[string]bool{}
				for _, arg := range field.Args {
					haveArgs[arg.Name] = true
				}
				var missing []string
				for _, arg := range requirement.Arguments {
					if !haveArgs[arg] {
						missing = append(missing, arg)
					}
				}
				if len(missing) > 0 {
					out.Checks = append(out.Checks, GraphQLCheck{
						ID: id, Status: "error",
						Message: fmt.Sprintf("%s.%s missing arguments: %s", requirement.Type, requirement.Field, strings.Join(missing, ", ")),
					})
					failed = true
				}
				break
			}
			if failed {
				break
			}
			if !found {
				out.Checks = append(out.Checks, GraphQLCheck{
					ID: id, Status: "error",
					Message: fmt.Sprintf("%s.%s is unavailable", requirement.Type, requirement.Field),
				})
				failed = true
				break
			}
		}
		if !failed {
			out.Checks = append(out.Checks, GraphQLCheck{
				ID: id, Status: "ok",
				Details: map[string]any{"read_only": operation.ReadOnly},
			})
		}
	}

	statusFields := []statusInputField{}
	if data.StatusInput != nil {
		for _, f := range data.StatusInput.InputFields {
			statusFields = append(statusFields, statusInputField{Name: f.Name})
		}
	}
	if len(statusFields) == 0 && data.LegacyStatusInput != nil {
		for _, f := range data.LegacyStatusInput.InputFields {
			statusFields = append(statusFields, statusInputField{Name: f.Name})
		}
	}
	out.StatusInputField = chooseStatusInputField(statusFields)
	statusFieldNames := make([]string, 0, len(statusFields))
	for _, field := range statusFields {
		statusFieldNames = append(statusFieldNames, field.Name)
	}
	sort.Strings(statusFieldNames)
	if out.StatusInputField == "" {
		out.Checks = append(out.Checks, GraphQLCheck{
			ID: "graphql.status_widget", Status: "error",
			Message: "no supported status input field (status, statusId, name)",
			Details: map[string]any{"available_fields": statusFieldNames},
		})
	} else {
		out.Checks = append(out.Checks, GraphQLCheck{
			ID: "graphql.status_widget", Status: "ok",
			Details: map[string]any{
				"field":            out.StatusInputField,
				"available_fields": statusFieldNames,
			},
		})
	}

	if data.IssueType == nil {
		out.Checks = append(out.Checks, GraphQLCheck{ID: "graphql.issue_type_enum", Status: "error", Message: "IssueType enum unavailable"})
	} else {
		values := make([]string, 0, len(data.IssueType.EnumValues))
		for _, v := range data.IssueType.EnumValues {
			values = append(values, v.Name)
		}
		sort.Strings(values)
		out.Checks = append(out.Checks, GraphQLCheck{ID: "graphql.issue_type_enum", Status: "ok", Details: map[string]any{"values": values}})
	}

	if full {
		if strings.TrimSpace(groupPath) == "" {
			out.Checks = append(out.Checks, GraphQLCheck{ID: "probe.group_work_items", Status: "error", Message: "group_path is empty"})
		} else {
			for _, kind := range []string{"ISSUE", "EPIC"} {
				_, err := c.RecentGroupWorkItems(ctx, groupPath, kind, 1)
				id := "probe.recent_" + strings.ToLower(kind)
				if err != nil {
					out.Checks = append(out.Checks, GraphQLCheck{ID: id, Status: "error", Message: err.Error()})
				} else {
					out.Checks = append(out.Checks, GraphQLCheck{ID: id, Status: "ok"})
				}
			}
			_, err := c.AllowedStatuses(ctx)
			if err != nil {
				out.Checks = append(out.Checks, GraphQLCheck{ID: "probe.allowed_statuses", Status: "error", Message: err.Error()})
			} else {
				out.Checks = append(out.Checks, GraphQLCheck{ID: "probe.allowed_statuses", Status: "ok"})
			}
		}
	}
	return out, nil
}
