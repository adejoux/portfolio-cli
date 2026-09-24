package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecentGroupWorkItemsUsesSingleLightweightGraphQLQuery(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/graphql" {
			t.Fatalf("unexpected endpoint %q", r.URL.Path)
		}
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(request.Query, "workItems") ||
			!strings.Contains(request.Query, "sort: CREATED_DESC") {
			t.Fatalf("unexpected query: %s", request.Query)
		}
		for _, forbidden := range []string{"widgets", "description", "assignees", "labels"} {
			if strings.Contains(request.Query, forbidden) {
				t.Fatalf("summary query unexpectedly requests %q", forbidden)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"group":{"workItems":{"nodes":[
		  {"id":"gid://gitlab/WorkItem/1","iid":"42","title":"Newest","state":"OPEN","createdAt":"2026-08-13T10:00:00Z","webUrl":"https://gitlab.example/groups/group/-/work_items/42","workItemType":{"name":"Issue"},"namespace":{"fullPath":"group/api"}}
		]}}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	items, err := client.RecentGroupWorkItems(context.Background(), "group", "ISSUE", 50)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls=%d, want one GraphQL request", calls)
	}
	if len(items) != 1 || items[0].IID != "42" || items[0].NamespacePath != "group/api" {
		t.Fatalf("unexpected items %#v", items)
	}
	if items[0].WebURL != "https://gitlab.example/groups/group/-/work_items/42" {
		t.Fatalf("web URL=%q", items[0].WebURL)
	}
}

func TestRecentGroupWorkItemsRejectsUnsupportedType(t *testing.T) {
	client, _ := NewWithHTTP("http://example.invalid", "token", http.DefaultClient)
	if _, err := client.RecentGroupWorkItems(context.Background(), "group", "TASK", 50); err == nil {
		t.Fatal("expected unsupported type error")
	}
}
