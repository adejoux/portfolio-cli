package gitlab

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWireDebugAlwaysLogsRequestBefore500Response(t *testing.T) {
	var log bytes.Buffer
	httpClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 500,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"message":"boom"}`)),
				Request:    req,
			}, nil
		}),
	}
	c := &Client{
		baseURL:  "https://gitlab.example",
		http:     httpClient,
		debug:    true,
		debugOut: &log,
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "https://gitlab.example/api/graphql", strings.NewReader(`{"x":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.do(req, []byte(`{"x":1}`), "graphql")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	text := log.String()
	begin := strings.Index(text, "event=request_begin request_id=1")
	response := strings.Index(text, "event=response_begin request_id=1")
	if begin < 0 {
		t.Fatalf("request begin missing: %s", text)
	}
	if response < 0 {
		t.Fatalf("response begin missing: %s", text)
	}
	if begin > response {
		t.Fatalf("response logged before request: %s", text)
	}
	if !strings.Contains(text, `"x": 1`) {
		t.Fatalf("request payload missing: %s", text)
	}
	if !strings.Contains(text, "http_status=500") {
		t.Fatalf("500 status missing: %s", text)
	}
}

func TestConcurrentWireLogsHaveCorrelatedRequestIDs(t *testing.T) {
	var log bytes.Buffer
	httpClient := &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: 200,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"data":{}}`)),
				Request:    req,
			}, nil
		}),
	}
	c := &Client{baseURL: "https://gitlab.example", http: httpClient, debug: true, debugOut: &log}
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest(http.MethodPost, "https://gitlab.example/api/graphql", nil)
		resp, err := c.do(req, []byte(`{"query":"x"}`), "graphql")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	text := log.String()
	for _, id := range []string{"1", "2", "3"} {
		if !strings.Contains(text, "event=request_begin request_id="+id) ||
			!strings.Contains(text, "event=response_begin request_id="+id) {
			t.Fatalf("missing correlation id %s: %s", id, text)
		}
	}
}
