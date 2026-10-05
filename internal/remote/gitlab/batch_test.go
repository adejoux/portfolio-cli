package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	items, err := client.GetMany(context.Background(), []string{
		"gid://gitlab/WorkItem/1",
		"gid://gitlab/WorkItem/2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(items) != 2 {
		t.Fatalf("calls=%d items=%d", calls, len(items))
	}
}

func TestGetManySplitsOn422QueryTooLarge(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := atomic.AddInt32(&calls, 1)
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}

		if call == 1 {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`query too large`))
			return
		}

		data := map[string]any{}
		for i := 0; ; i++ {
			alias := "w" + strconv.Itoa(i)
			if !strings.Contains(req.Query, alias+": workItem") {
				break
			}
			data[alias] = map[string]any{
				"id":           "gid://gitlab/WorkItem/" + strconv.Itoa(i+1),
				"iid":          strconv.Itoa(i + 1),
				"title":        "Item",
				"state":        "OPEN",
				"workItemType": map[string]any{"name": "Issue"},
				"widgets":      []any{},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	_, err := client.GetMany(context.Background(), []string{
		"gid://gitlab/WorkItem/1",
		"gid://gitlab/WorkItem/2",
		"gid://gitlab/WorkItem/3",
		"gid://gitlab/WorkItem/4",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls < 3 {
		t.Fatalf("expected initial failure + split requests, got %d calls", calls)
	}
}

func TestGetManyIsolatesMissingWorkItem(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}

		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(req.Query, "$id1") {
			_, _ = w.Write([]byte(`{"data":{"w0":null,"w1":null},"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission to perform this action"}]}`))
			return
		}
		variables, ok := req.Variables.(map[string]any)
		if !ok {
			t.Fatalf("unexpected variables type %T", req.Variables)
		}
		if variables["id0"] == "gid://gitlab/WorkItem/2" {
			_, _ = w.Write([]byte(`{"data":{"w0":null},"errors":[{"message":"The resource that you are attempting to access does not exist or you don't have permission to perform this action"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"w0":{"id":"gid://gitlab/WorkItem/1","iid":"1","title":"One","state":"OPEN","workItemType":{"name":"Issue"},"widgets":[]}}}`))
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	items, err := client.GetMany(context.Background(), []string{
		"gid://gitlab/WorkItem/1",
		"gid://gitlab/WorkItem/2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 3 {
		t.Fatalf("calls=%d, want initial batch plus two isolated reads", calls)
	}
	if len(items) != 1 {
		t.Fatalf("items=%d, want only the accessible item", len(items))
	}
	if _, ok := items["gid://gitlab/WorkItem/1"]; !ok {
		t.Fatal("accessible work item was not returned")
	}
}

func TestGetManyKeepsUnrelatedGraphQLError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"w0":null},"errors":[{"message":"request is not authorized"}]}`))
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	_, err := client.GetMany(context.Background(), []string{"gid://gitlab/WorkItem/1"})
	if err == nil || !strings.Contains(err.Error(), "request is not authorized") {
		t.Fatalf("expected unrelated GraphQL error, got %v", err)
	}
}

func TestWorkItemBatchChunkHonorsItemLimit(t *testing.T) {
	ids := make([]string, workItemSummaryBatchMaxItems+10)
	for i := range ids {
		ids[i] = "gid://gitlab/WorkItem/" + strconv.Itoa(i+1)
	}
	chunks := workItemBatchChunks(ids, workItemSummaryGraphQLFields, workItemSummaryBatchMaxItems)
	seen := 0
	for _, chunk := range chunks {
		if len(chunk) > workItemSummaryBatchMaxItems {
			t.Fatalf("chunk size %d exceeds max items %d", len(chunk), workItemSummaryBatchMaxItems)
		}
		seen += len(chunk)
	}
	if seen != len(ids) {
		t.Fatalf("chunked %d items, want %d", seen, len(ids))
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
