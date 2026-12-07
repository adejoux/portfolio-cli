package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiagnoseGraphQLDetectsPortfolioOperationsAndStatusVariant(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{
		  "queryType":{"fields":[
		    {"name":"workItem","args":[{"name":"id"}]},
		    {"name":"workItemAllowedStatuses","args":[{"name":"first"}]}
		  ]},
		  "mutationType":{"fields":[
		    {"name":"workItemCreate","args":[{"name":"input"}]},
		    {"name":"workItemUpdate","args":[{"name":"input"}]}
		  ]},
		  "groupType":{"fields":[{"name":"workItems","args":[{"name":"types"},{"name":"first"},{"name":"after"},{"name":"sort"},{"name":"includeDescendants"}]}]},
		  "namespaceType":{"fields":[
		    {"name":"workItemTypes","args":[]},
		    {"name":"workItem","args":[{"name":"iid"}]}
		  ]},
		  "workItemType":{"fields":[]},
		  "createInput":{"inputFields":[
		    {"name":"namespacePath"},{"name":"workItemTypeId"},{"name":"title"},
		    {"name":"descriptionWidget"},{"name":"hierarchyWidget"},{"name":"labelsWidget"},
		    {"name":"assigneesWidget"},{"name":"milestoneWidget"},{"name":"weightWidget"}
		  ]},
		  "updateInput":{"inputFields":[
		    {"name":"id"},{"name":"title"},{"name":"descriptionWidget"},{"name":"stateEvent"},
		    {"name":"hierarchyWidget"},{"name":"labelsWidget"},{"name":"assigneesWidget"},
		    {"name":"milestoneWidget"},{"name":"statusWidget"},{"name":"weightWidget"}
		  ]},
		  "statusInput":{"inputFields":[{"name":"status"}]},
		  "legacyStatusInput":null,
		  "issueType":{"enumValues":[{"name":"ISSUE"},{"name":"EPIC"}]}
		}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.DiagnoseGraphQL(context.Background(), "platform", false)
	if err != nil {
		t.Fatal(err)
	}
	if got.StatusInputField != "status" {
		t.Fatalf("status field=%q, want status", got.StatusInputField)
	}
	for _, check := range got.Checks {
		if check.Status == "error" {
			t.Fatalf("unexpected failed check: %#v", check)
		}
	}
}

func TestDiagnoseGraphQLReportsMissingMutation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{
		  "queryType":{"fields":[]},
		  "mutationType":{"fields":[]},
		  "groupType":{"fields":[]},
		  "namespaceType":{"fields":[]},
		  "workItemType":{"fields":[]},
		  "createInput":{"inputFields":[]},
		  "updateInput":{"inputFields":[]},
		  "statusInput":{"inputFields":[]},
		  "legacyStatusInput":null,
		  "issueType":{"enumValues":[]}
		}}`))
	}))
	defer server.Close()
	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	got, err := client.DiagnoseGraphQL(context.Background(), "platform", false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, check := range got.Checks {
		if check.ID == "graphql.operation.createworkitem" && check.Status == "error" {
			found = true
		}
	}
	if !found {
		t.Fatal("missing WorkItemCreate operation failure")
	}
}
