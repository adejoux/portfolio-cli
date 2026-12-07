package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUpdatedGroupWorkItemsSinceUsesUpdatedOrderAndStopsAtWatermark(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(request.Query, "sort: UPDATED_DESC") {
			t.Fatalf("query is not ordered by updatedAt: %s", request.Query)
		}
		if !strings.Contains(request.Query, "includeDescendants: true") {
			t.Fatalf("query leaves out subgroups and their projects: %s", request.Query)
		}
		types, ok := request.Variables["types"].([]any)
		if !ok || len(types) != 2 || types[0] != "ISSUE" || types[1] != "EPIC" {
			t.Fatalf("types=%#v, want ISSUE and EPIC", request.Variables["types"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"group":{"workItems":{
		  "nodes":[
		    {"id":"gid://gitlab/WorkItem/2","iid":"2","title":"Changed","state":"OPEN","updatedAt":"2026-09-30T08:05:00Z","workItemType":{"name":"Issue"},"namespace":{"fullPath":"group/api"}},
		    {"id":"gid://gitlab/WorkItem/1","iid":"1","title":"Old","state":"OPEN","updatedAt":"2026-09-30T07:59:00Z","workItemType":{"name":"Epic"},"namespace":{"fullPath":"group"}}
		  ],
		  "pageInfo":{"hasNextPage":true,"endCursor":"should-not-be-used"}
		}}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	since := time.Date(2026, time.September, 30, 8, 0, 0, 0, time.UTC)
	items, err := client.UpdatedGroupWorkItemsSince(context.Background(), "group", since)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want pagination to stop on the first old item", calls)
	}
	if len(items) != 1 || items[0].ID != "gid://gitlab/WorkItem/2" {
		t.Fatalf("items=%#v, want only the changed item", items)
	}
}
