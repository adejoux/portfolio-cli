package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRecentGroupIssuesPageUsesGroupFullPathAndCursor(t *testing.T) {
	var variables map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		variables = req.Variables
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"issues":{
		  "nodes":[
		    {"id":"gid://gitlab/Issue/42","iid":"42","title":"OAuth callback","state":"opened","createdAt":"2026-08-19T08:00:00Z",
		     "project":{"fullPath":"group/backend/api","name":"API"}}
		  ],
		  "pageInfo":{"hasNextPage":true,"endCursor":"cursor-2"}
		}}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	page, err := client.RecentGroupIssuesPage(context.Background(), "group", 50, "cursor-1")
	if err != nil {
		t.Fatal(err)
	}
	if variables["groupPath"] != "group" || variables["after"] != "cursor-1" {
		t.Fatalf("variables=%#v", variables)
	}
	if len(page.Items) != 1 || page.Items[0].ProjectPath != "group/backend/api" {
		t.Fatalf("unexpected page %#v", page)
	}
	if !page.HasNextPage || page.EndCursor != "cursor-2" {
		t.Fatalf("unexpected pagination %#v", page)
	}
}
