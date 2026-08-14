package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecentGroupWorkItemsPageUsesCursor(t *testing.T) {
	var seenAfter any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		seenAfter = req.Variables["after"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"group":{"workItems":{
		  "nodes":[{"id":"gid://gitlab/WorkItem/2","iid":"2","title":"Second page","state":"OPEN","createdAt":"2026-08-13T10:00:00Z","workItemType":{"name":"Issue"},"namespace":{"fullPath":"group/api"}}],
		  "pageInfo":{"hasNextPage":true,"endCursor":"cursor-2"}
		}}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.RecentGroupWorkItemsPage(context.Background(), "group", "ISSUE", 50, "cursor-1")
	if err != nil {
		t.Fatal(err)
	}
	if seenAfter != "cursor-1" {
		t.Fatalf("after=%#v, want cursor-1", seenAfter)
	}
	if !page.HasNextPage || page.EndCursor != "cursor-2" || len(page.Items) != 1 {
		t.Fatalf("unexpected page %#v", page)
	}
}
