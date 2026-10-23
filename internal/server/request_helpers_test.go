package server

import (
	"io"
	"net/http"
	"net/http/httptest"
)

// newRequest builds a request as the loopback web UI sends it: addressed to a
// loopback host and, when it carries a body, declared as JSON.
func newRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = "127.0.0.1:8080"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}
