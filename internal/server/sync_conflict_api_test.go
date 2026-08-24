package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestSyncApplyRejectsInvalidConflictOverride(t *testing.T) {
	srv, _ := serverFixture(t)
	revision := srv.readModel.Snapshot().Revision

	body := `{
		"remote":"gitlab-main",
		"conflictPolicy":"fail",
		"conflictOverrides":{"iss_oauth":"merge"}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/apply", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", `"`+itoaRevision(revision)+`"`)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "invalid conflict override") {
		t.Fatalf("body=%s", rec.Body.String())
	}
}

func itoaRevision(revision uint64) string {
	return strconv.FormatUint(revision, 10)
}
