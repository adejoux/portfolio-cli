package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestSearchAcceptsInputThatIsNotFTSSyntax(t *testing.T) {
	srv, _ := serverFixture(t)

	for _, query := range []string{"oauth", "OAuth callback", "oauth-callback", `"oauth`, "c++", "api:v2"} {
		req := newRequest(http.MethodGet, "/api/v1/search?q="+url.QueryEscape(query), nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("q=%q status=%d body=%s", query, rec.Code, rec.Body.String())
		}
	}
}

func TestSearchLiteralParameterMatchesWords(t *testing.T) {
	srv, _ := serverFixture(t)

	req := newRequest(http.MethodGet, "/api/v1/search?literal=true&q="+url.QueryEscape("oauth callback"), nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var results []SearchResultDTO
	if err := json.NewDecoder(rec.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].ID != "iss_oauth" {
		t.Fatalf("results=%#v", results)
	}
}
