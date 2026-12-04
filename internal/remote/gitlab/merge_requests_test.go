package gitlab

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClosingMergeRequestsReadsTheDevelopmentWidget(t *testing.T) {
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(raw, &req)
		query = req.Query
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{
		  "w0":{"id":"gid://gitlab/WorkItem/1","widgets":[{},{"closingMergeRequests":{"nodes":[
		    {"mergeRequest":{"iid":"42","title":"Add SSO","description":"Uses OIDC","state":"merged","mergedAt":"2026-11-02T10:00:00Z",
		      "webUrl":"https://gitlab.example/acme/api/-/merge_requests/42","labels":{"nodes":[{"title":"type::feature"}]},"project":{"fullPath":"acme/api"}}},
		    {"mergeRequest":{"iid":"43","title":"Draft","state":"opened","project":{"fullPath":"acme/api"},"labels":{"nodes":[]}}}
		  ]}}]},
		  "w1":null
		}}`))
	}))
	defer server.Close()
	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.ClosingMergeRequests(context.Background(), []string{"gid://gitlab/WorkItem/1", "gid://gitlab/WorkItem/2"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "WorkItemWidgetDevelopment") || !strings.Contains(query, "closingMergeRequests") {
		t.Fatalf("query=%s", query)
	}
	mrs := got["gid://gitlab/WorkItem/1"]
	if len(mrs) != 2 || len(got) != 1 {
		t.Fatalf("got=%+v", got)
	}
	first := mrs[0]
	if first.Reference() != "acme/api!42" || !first.Merged() || first.MergedAt == nil || first.Labels[0] != "type::feature" || first.WebURL == "" {
		t.Fatalf("first=%+v", first)
	}
	if mrs[1].Merged() {
		t.Fatal("an opened merge request is not merged")
	}
}

func TestGroupMilestoneMergeRequestsUsesRESTAndPaginates(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"iid":7,"title":"Bump deps","state":"merged","merged_at":"2026-11-03T09:00:00Z",
		  "web_url":"https://gitlab.example/acme/web/-/merge_requests/7","labels":["chore"],"references":{"full":"acme/web!7"}}]`))
	}))
	defer server.Close()
	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.GroupMilestoneMergeRequests(context.Background(), "acme", "12")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || !strings.HasPrefix(paths[0], "/api/v4/groups/acme/milestones/12/merge_requests?per_page=100&page=1") {
		t.Fatalf("paths=%v", paths)
	}
	if len(got) != 1 || got[0].Reference() != "acme/web!7" || !got[0].Merged() || got[0].Labels[0] != "chore" {
		t.Fatalf("got=%+v", got)
	}
	if _, err := client.GroupMilestoneMergeRequests(context.Background(), "acme", ""); err == nil {
		t.Fatal("a milestone ID is required")
	}
}
