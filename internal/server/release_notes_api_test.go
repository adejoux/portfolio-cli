package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

type staticGenerator string

func (g staticGenerator) Generate(context.Context, llm.GenerateRequest) (string, error) {
	return string(g), nil
}

func TestReleaseNotesAPI(t *testing.T) {
	srv, cfg := serverFixture(t)
	now := time.Now().UTC()
	if err := markdown.NewMilestoneRepository(cfg).Save(&domain.Milestone{ID: "mil_q1", Slug: "q1", Title: "Q1", State: "active", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	items := markdown.New(cfg)
	issue, err := items.Find(domain.KindIssue, "iss_oauth")
	if err != nil {
		t.Fatal(err)
	}
	issue.Milestone, issue.State = "q1", "closed"
	if err := items.Save(issue); err != nil {
		t.Fatal(err)
	}

	srv.llmStatus = llm.Status{}
	if rec := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones/q1/release-notes", "1", `{}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("without an LLM: status=%d", rec.Code)
	}

	srv.llmStatus = llm.Status{Available: true, Enabled: true, Model: "test"}
	srv.llm = staticGenerator(`{"summary":"Done.","sections":[{"title":"Other changes","items":[{"text":"OAuth callback.","refs":["iss_oauth"]}]}]}`)
	write := func() *httptest.ResponseRecorder {
		return doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones/q1/release-notes", "1", `{"noRemote":true}`)
	}
	rec := write()
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Files []releaseNotesFileDTO `json:"files"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Files) != 2 || !body.Files[0].Exists || !strings.Contains(body.Files[0].Markdown, "OAuth callback.") {
		t.Fatalf("files=%+v", body.Files)
	}
	if rec := write(); rec.Code != http.StatusConflict {
		t.Fatalf("existing files: status=%d", rec.Code)
	}

	get := httptest.NewRecorder()
	srv.Handler().ServeHTTP(get, newRequest(http.MethodGet, "/api/v1/milestones/q1/release-notes", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), "customers") {
		t.Fatalf("get: status=%d body=%s", get.Code, get.Body.String())
	}

	publish := httptest.NewRecorder()
	srv.Handler().ServeHTTP(publish, newRequest(http.MethodPost, "/api/v1/milestones/q1/release-notes/publish", nil))
	if publish.Code != http.StatusOK {
		t.Fatalf("publish: status=%d body=%s", publish.Code, publish.Body.String())
	}
	milestone, _ := markdown.NewMilestoneRepository(cfg).Find("q1")
	if !strings.Contains(milestone.Description, "OAuth callback.") {
		t.Fatalf("description=%q", milestone.Description)
	}

	if rec := doJSONMutation(t, srv, http.MethodPost, "/api/v1/milestones/missing/release-notes", "1", `{"noRemote":true}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown milestone: status=%d", rec.Code)
	}
}
