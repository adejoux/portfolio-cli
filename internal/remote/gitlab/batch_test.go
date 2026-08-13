package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestGetManyUsesOneRequestForSmallBatch(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(req.Query, "w0: workItem") || !strings.Contains(req.Query, "w1: workItem") {
			t.Fatalf("expected aliased work item batch query, got %s", req.Query)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{
			"w0":{"id":"gid://gitlab/WorkItem/1","iid":"1","title":"One","state":"OPEN","workItemType":{"name":"Issue"},"widgets":[]},
			"w1":{"id":"gid://gitlab/WorkItem/2","iid":"2","title":"Two","state":"OPEN","workItemType":{"name":"Issue"},"widgets":[]}
		}}`))
	}))
	defer server.Close()

	client, err := NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	items, err := client.GetMany(context.Background(), []string{
		"gid://gitlab/WorkItem/1",
		"gid://gitlab/WorkItem/2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("HTTP calls = %d, want 1", calls)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
}

func TestGetManyChunksLargeInput(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		// Returning null aliases is sufficient to verify chunk count.
		_, _ = w.Write([]byte(`{"data":{}}`))
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	ids := make([]string, workItemBatchSize*2+1)
	for i := range ids {
		ids[i] = "gid://gitlab/WorkItem/" + strings.Repeat("x", i+1)
	}
	if _, err := client.GetMany(context.Background(), ids); err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("HTTP calls = %d, want 3", calls)
	}
}

func TestGetManyDeduplicatesIDs(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		_, _ = w.Write([]byte(`{"data":{"w0":{"id":"gid://gitlab/WorkItem/1","iid":"1","title":"One","state":"OPEN","workItemType":{"name":"Issue"},"widgets":[]}}}`))
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	items, err := client.GetMany(context.Background(), []string{
		"gid://gitlab/WorkItem/1",
		"gid://gitlab/WorkItem/1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(items) != 1 {
		t.Fatalf("calls=%d items=%d, want 1/1", calls, len(items))
	}
}
