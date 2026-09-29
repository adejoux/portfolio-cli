package gitlab

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRecentGroupIssuesPageUsesRESTGroupEndpoint(t *testing.T) {
	var requestPath string
	var token string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestPath = r.URL.RequestURI()
		token = r.Header.Get("PRIVATE-TOKEN")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Next-Page", "3")
		_, _ = w.Write([]byte(`[
		  {
		    "id": 10042,
		    "iid": 42,
		    "title": "OAuth callback",
		    "state": "opened",
		    "created_at": "2026-08-19T08:00:00Z",
		    "updated_at": "2026-09-29T07:00:00Z",
		    "labels": ["squad::identity", "2026-qap4::committed"],
		    "web_url": "https://gitlab.example/group/backend/api/-/issues/42",
		    "references": {
		      "short": "#42",
		      "relative": "backend/api#42",
		      "full": "group/backend/api#42"
		    }
		  }
		]`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.RecentGroupIssuesPage(context.Background(), "group/backend", 50, "2")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(requestPath, "/api/v4/groups/group%2Fbackend/issues?") &&
		!strings.HasPrefix(requestPath, "/api/v4/groups/group/backend/issues?") {
		t.Fatalf("unexpected request path %q", requestPath)
	}
	for _, want := range []string{"order_by=created_at", "sort=desc", "per_page=50", "page=2"} {
		if !strings.Contains(requestPath, want) {
			t.Fatalf("request path %q missing %q", requestPath, want)
		}
	}
	if token != "token" {
		t.Fatalf("PRIVATE-TOKEN=%q", token)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items=%#v", page.Items)
	}
	if got := page.Items[0].ProjectPath; got != "group/backend/api" {
		t.Fatalf("project path=%q", got)
	}
	if got := page.Items[0].IID; got != "42" {
		t.Fatalf("iid=%q", got)
	}
	if got := page.Items[0].WebURL; got != "https://gitlab.example/group/backend/api/-/issues/42" {
		t.Fatalf("web URL=%q", got)
	}
	if got := page.Items[0].Labels; len(got) != 2 || got[0] != "squad::identity" {
		t.Fatalf("labels=%v", got)
	}
	if got := page.Items[0].UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"); got != "2026-09-29T07:00:00Z" {
		t.Fatalf("updated at=%q", got)
	}
	if !page.HasNextPage || page.EndCursor != "3" {
		t.Fatalf("pagination=%#v", page)
	}
}

func TestProjectPathFromIssueReference(t *testing.T) {
	tests := map[string]string{
		"group/project#42":           "group/project",
		"group/subgroup/project#123": "group/subgroup/project",
		"":                           "",
		"#42":                        "",
	}
	for input, want := range tests {
		if got := projectPathFromIssueReference(input); got != want {
			t.Fatalf("%q => %q want %q", input, got, want)
		}
	}
}

func TestProjectPathFromIssueWebURL(t *testing.T) {
	got := projectPathFromIssueWebURL(
		"https://gitlab.example.com",
		"https://gitlab.example.com/group/subgroup/project/-/issues/42",
	)
	if got != "group/subgroup/project" {
		t.Fatalf("path=%q", got)
	}
}
