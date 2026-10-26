package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestBatchReadsReportProgress(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		data := map[string]any{}
		for i := 0; strings.Contains(req.Query, "w"+strconv.Itoa(i)+": workItem"); i++ {
			data["w"+strconv.Itoa(i)] = map[string]any{
				"id": "gid://gitlab/WorkItem/" + strconv.Itoa(i), "iid": strconv.Itoa(i),
				"title": "Item", "state": "OPEN", "workItemType": map[string]any{"name": "Issue"}, "widgets": []any{},
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()

	client, _ := NewWithHTTP(server.URL, "token", server.Client())
	ids := make([]string, 0, 3*workItemSummaryBatchMaxItems+7)
	for i := range cap(ids) {
		ids = append(ids, "gid://gitlab/WorkItem/"+strconv.Itoa(i+1))
	}
	var calls [][2]int
	ctx := WithBatchProgress(context.Background(), func(done, total int) {
		calls = append(calls, [2]int{done, total})
	})
	if _, err := client.GetManySummary(ctx, ids); err != nil {
		t.Fatal(err)
	}
	if len(calls) < 2 {
		t.Fatalf("expected one progress call per batch, got %v", calls)
	}
	previous := 0
	for _, call := range calls {
		if call[1] != len(ids) || call[0] <= previous || call[0] > len(ids) {
			t.Fatalf("progress calls are not increasing towards %d: %v", len(ids), calls)
		}
		previous = call[0]
	}
	if previous != len(ids) {
		t.Fatalf("last progress call = %d, want %d", previous, len(ids))
	}
}

func TestBatchReadsWithoutProgress(t *testing.T) {
	if fn := batchProgress(WithBatchProgress(context.Background(), nil)); fn != nil {
		t.Fatal("a nil progress function must not be stored")
	}
}
