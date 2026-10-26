package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

func TestDeleteEpicAPIDetachesChildren(t *testing.T) {
	srv, cfg := serverFixture(t)
	rec := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/epics/epc_auth", "1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Deleted          bool   `json:"deleted"`
		ID               string `json:"id"`
		DetachedChildren int    `json:"detachedChildren"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.Deleted || body.ID != "epc_auth" || body.DetachedChildren != 1 {
		t.Fatalf("body=%+v", body)
	}
	items := markdown.New(cfg)
	if _, err := items.Find(domain.KindEpic, "epc_auth"); err == nil {
		t.Fatal("the epic should be deleted")
	}
	if issue, _ := items.Find(domain.KindIssue, "iss_oauth"); issue.Parent != "" {
		t.Fatalf("parent=%q", issue.Parent)
	}

	if rec := doJSONMutation(t, srv, http.MethodDelete, "/api/v1/issues/missing", "2", ""); rec.Code == http.StatusOK {
		t.Fatal("deleting an unknown issue should fail")
	}
}
