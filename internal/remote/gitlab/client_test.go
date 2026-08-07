package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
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
