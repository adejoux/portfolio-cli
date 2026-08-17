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
			_, _ = w.Write([]byte(`{"data":{"updateInput":{"inputFields":[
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
