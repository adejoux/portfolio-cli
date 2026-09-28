package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStatusWidgetInputFieldUsesExactNestedInputType(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")

		switch calls {
		case 1:
			if !strings.Contains(req.Query, `__type(name: "WorkItemUpdateInput")`) {
				t.Fatalf("unexpected discovery query: %s", req.Query)
			}
			_, _ = w.Write([]byte(`{"data":{"updateInput":{"name":"WorkItemUpdateInput","inputFields":[
			  {"name":"statusWidget","type":{"kind":"INPUT_OBJECT","name":"WorkItemWidgetStatusInput","ofType":null}}
			]}}}`))
		case 2:
			if got := req.Variables["name"]; got != "WorkItemWidgetStatusInput" {
				t.Fatalf("type name=%#v", got)
			}
			_, _ = w.Write([]byte(`{"data":{"statusInput":{"kind":"INPUT_OBJECT","inputFields":[
			  {"name":"status","type":{"kind":"SCALAR","name":"WorkItemStatusID","ofType":null}}
			]}}}`))
		default:
			t.Fatalf("unexpected request %d", calls)
		}
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	field, err := client.statusWidgetInputField(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if field != "status" {
		t.Fatalf("field=%q, want status", field)
	}
	if calls != 2 {
		t.Fatalf("calls=%d, want 2", calls)
	}
}

func TestUpdateUsesRuntimeInputTypeWhenDefaultIsUnavailable(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch calls {
		case 1:
			if !strings.Contains(req.Query, `__type(name: "WorkItemUpdateInput")`) {
				t.Fatalf("unexpected default schema query: %s", req.Query)
			}
			_, _ = w.Write([]byte(`{"data":{"updateInput":null}}`))
		case 2:
			_, _ = w.Write([]byte(`{"data":{"mutation":{"fields":[
			  {"name":"workItemUpdate","args":[{"name":"input","type":{"kind":"NON_NULL","name":null,"ofType":{"kind":"INPUT_OBJECT","name":"WorkItemUpdateInputV2","ofType":null}}}]}
			]}}}`))
		case 3:
			if got := req.Variables["name"]; got != "WorkItemUpdateInputV2" {
				t.Fatalf("discovered type name=%#v", got)
			}
			_, _ = w.Write([]byte(`{"data":{"updateInput":{"name":"WorkItemUpdateInputV2","inputFields":[{"name":"id","type":{"kind":"SCALAR","name":"WorkItemID","ofType":null}}]}}}`))
		case 4:
			if !strings.Contains(req.Query, `$input: WorkItemUpdateInputV2!`) {
				t.Fatalf("update mutation did not use discovered input type: %s", req.Query)
			}
			_, _ = w.Write([]byte(`{"data":{"workItemUpdate":{"workItem":{"id":"gid://gitlab/WorkItem/42","iid":"42","title":"Updated","state":"OPEN","widgets":[]},"errors":[]}}}`))
		default:
			t.Fatalf("unexpected request %d", calls)
		}
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Update(context.Background(), "gid://gitlab/WorkItem/42", UpdateInput{}); err != nil {
		t.Fatal(err)
	}
	if calls != 4 {
		t.Fatalf("calls=%d, want 4", calls)
	}
}

func TestNamedGraphQLTypeHandlesNestedNonNull(t *testing.T) {
	ref := graphQLTypeRef{
		Kind: "NON_NULL",
		OfType: &graphQLTypeRef{
			Kind: "NON_NULL",
			OfType: &graphQLTypeRef{
				Kind: "INPUT_OBJECT",
				Name: "WorkItemWidgetStatusInput",
			},
		},
	}
	if got := namedGraphQLType(ref); got != "WorkItemWidgetStatusInput" {
		t.Fatalf("type=%q", got)
	}
}
