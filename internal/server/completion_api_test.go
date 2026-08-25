package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/example/portfolio-cli/internal/completion"
	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/service"
)

func TestCompletionsEndpointReturnsCatalog(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	readModel := service.NewReadModel(cfg, "")
	if _, err := readModel.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := &Server{cfg: cfg, readModel: readModel}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/completions", nil)
	srv.handleCompletions(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got completion.Catalog
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Projects == nil || got.Epics == nil || got.Milestones == nil || got.Users == nil || got.WorkItems == nil {
		t.Fatalf("expected non-nil completion collections: %#v", got)
	}
}
