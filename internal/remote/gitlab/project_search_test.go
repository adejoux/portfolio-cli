package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSearchGroupProjects(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v4/groups/acme%2Fplatform/projects" {
			t.Errorf("path=%s", r.URL.EscapedPath())
		}
		q := r.URL.Query()
		if q.Get("search") != "pay ment" || q.Get("include_subgroups") != "true" || q.Get("per_page") != "20" {
			t.Errorf("query=%s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[{"id":7,"name":"Payments","path_with_namespace":"acme/platform/payments"}]`))
	}))
	defer server.Close()
	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	projects, err := client.SearchGroupProjects(context.Background(), "acme/platform", "pay ment", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].PathWithNamespace != "acme/platform/payments" {
		t.Fatalf("projects=%+v", projects)
	}
}
