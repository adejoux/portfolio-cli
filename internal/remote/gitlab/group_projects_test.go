package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListGroupProjectsIncludesSubgroupsAndPaginates(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.EscapedPath() != "/api/v4/groups/platform/projects" {
			t.Fatalf("unexpected path %q", r.URL.EscapedPath())
		}
		q := r.URL.Query()
		if q.Get("include_subgroups") != "true" || q.Get("with_shared") != "false" {
			t.Fatalf("unexpected group project query %q", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		page := q.Get("page")
		if page == "1" {
			// A full first page forces pagination.
			fmt.Fprint(w, "[")
			for i := 0; i < 100; i++ {
				if i > 0 {
					fmt.Fprint(w, ",")
				}
				fmt.Fprintf(w, `{"id":%d,"name":"P%d","path":"p%d","path_with_namespace":"platform/sub/p%d","description":"d"}`, i+1, i, i, i)
			}
			fmt.Fprint(w, "]")
			return
		}
		fmt.Fprint(w, `[{"id":101,"name":"Last","path":"last","path_with_namespace":"platform/last","description":"last description"}]`)
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	projects, err := client.ListGroupProjects(context.Background(), "platform")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls=%d, want 2", calls)
	}
	if len(projects) != 101 {
		t.Fatalf("projects=%d, want 101", len(projects))
	}
	if projects[100].PathWithNamespace != "platform/last" || !strings.Contains(projects[100].Description, "last") {
		t.Fatalf("unexpected last project %#v", projects[100])
	}
}
