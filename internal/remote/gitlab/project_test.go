package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetProjectByFullPath(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v4/projects/group%2Fsubgroup%2Fapi" {
			t.Fatalf("unexpected escaped path %q", r.URL.EscapedPath())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": 42,
			"name": "API",
			"path": "api",
			"path_with_namespace": "group/subgroup/api",
			"description": "Backend API",
			"web_url": "https://gitlab.example/group/subgroup/api"
		}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	project, err := client.GetProject(context.Background(), "group/subgroup/api")
	if err != nil {
		t.Fatal(err)
	}
	if project.ID != 42 || project.PathWithNamespace != "group/subgroup/api" {
		t.Fatalf("unexpected project %#v", project)
	}
}
