package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestCreateUsesHierarchyAndWidgets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("PRIVATE-TOKEN") != "token" {
			t.Errorf("missing token")
		}
		var req struct {
			Variables map[string]map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		input := req.Variables["input"]
		if input["namespacePath"] != "acme/roadmap" {
			t.Errorf("namespacePath=%v", input["namespacePath"])
		}
		h, ok := input["hierarchyWidget"].(map[string]any)
		if !ok || h["parentId"] != "gid://gitlab/WorkItem/1" {
			t.Errorf("hierarchy=%v", input["hierarchyWidget"])
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"workItemCreate":{"workItem":{"id":"gid://gitlab/WorkItem/2","iid":"2","title":"Child","state":"OPEN","updatedAt":"2026-08-07T12:00:00Z"},"errors":[]}}}`))
	}))
	defer srv.Close()

	c, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Create(context.Background(), CreateInput{NamespacePath: "acme/roadmap", TypeID: "gid://gitlab/WorkItems::Type/1", Item: &domain.WorkItem{Title: "Child", Description: "body"}, ParentID: "gid://gitlab/WorkItem/1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "gid://gitlab/WorkItem/2" || got.IID != "2" {
		t.Fatalf("got %+v", got)
	}
}

func TestGetIncludesAssigneeDisplayName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query string `json:"query"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(request.Query, "nodes { username name }") {
			t.Fatalf("query does not request assignee name: %s", request.Query)
		}
		_, _ = w.Write([]byte(`{"data":{"workItem":{"id":"gid://gitlab/WorkItem/1","iid":"1","title":"One","state":"OPEN","workItemType":{"name":"Issue"},"widgets":[{"assignees":{"nodes":[{"username":"alice","name":"Alice Martin"}]}}]}}}`))
	}))
	defer server.Close()
	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	item, err := client.Get(context.Background(), "gid://gitlab/WorkItem/1")
	if err != nil {
		t.Fatal(err)
	}
	if len(item.AssigneeDetails) != 1 || item.AssigneeDetails[0].Name != "Alice Martin" {
		t.Fatalf("assignees=%#v details=%#v", item.Assignees, item.AssigneeDetails)
	}
}

func TestLookupUsersBatchesAndReturnsNames(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string              `json:"query"`
			Variables map[string][]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(request.Query, "users(usernames: $usernames") {
			t.Fatalf("unexpected query: %s", request.Query)
		}
		_, _ = w.Write([]byte(`{"data":{"users":{"nodes":[{"username":"alice","name":"Alice Martin"},{"username":"bob","name":"Bob Smith"}]}}}`))
	}))
	defer server.Close()
	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	users, err := client.LookupUsers(context.Background(), []string{"alice", "bob", "ALICE"})
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 2 || users[0].Name != "Alice Martin" || users[1].Name != "Bob Smith" {
		t.Fatalf("users=%#v", users)
	}
}
