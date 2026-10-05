package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUpdateUsesDeclaredInputTypeWithoutIntrospection(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(req.Query, "__type") {
			t.Fatalf("update unexpectedly introspected the schema: %s", req.Query)
		}
		if !strings.Contains(req.Query, `$input: WorkItemUpdateInput!`) {
			t.Fatalf("update does not use the declared input type: %s", req.Query)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"workItemUpdate":{"workItem":{"id":"gid://gitlab/WorkItem/42","iid":"42","title":"Updated","state":"OPEN","widgets":[]},"errors":[]}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Update(context.Background(), "gid://gitlab/WorkItem/42", UpdateInput{}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want one mutation without schema discovery", calls)
	}
}

func TestUpdateUsesDeclaredStatusWidgetField(t *testing.T) {
	statusID := "gid://gitlab/WorkItems::Statuses::Status/7"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		variables, ok := req.Variables.(map[string]any)
		if !ok {
			t.Fatalf("variables type=%T", req.Variables)
		}
		input, ok := variables["input"].(map[string]any)
		if !ok {
			t.Fatalf("input=%#v", variables["input"])
		}
		statusWidget, ok := input["statusWidget"].(map[string]any)
		if !ok {
			t.Fatalf("statusWidget=%#v", input["statusWidget"])
		}
		if got := statusWidget["status"]; got != statusID {
			t.Fatalf("status=%#v, want %q", got, statusID)
		}
		if _, ok := input["stateEvent"]; ok {
			t.Fatalf("stateEvent must be omitted when statusWidget is present: %#v", input)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"workItemUpdate":{"workItem":{"id":"gid://gitlab/WorkItem/42","iid":"42","title":"Updated","state":"OPEN","widgets":[]},"errors":[]}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Update(context.Background(), "gid://gitlab/WorkItem/42", UpdateInput{StateEvent: "CLOSE", StatusID: &statusID}); err != nil {
		t.Fatal(err)
	}
}
