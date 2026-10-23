package gitlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimitedRequestIsRetriedWithBody(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"title":"x"}` {
			t.Errorf("attempt %d body=%q", calls.Load()+1, body)
		}
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"id":7}`))
	}))
	defer srv.Close()

	client, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ ID int }
	if err := client.restJSON(context.Background(), http.MethodPost, "/api/v4/things", map[string]string{"title": "x"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.ID != 7 || calls.Load() != 2 {
		t.Fatalf("out=%+v calls=%d", out, calls.Load())
	}
}

func TestRateLimitRetryStopsWhenContextIsCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	client, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = client.restJSON(ctx, http.MethodGet, "/api/v4/things", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("retry wait ignored the context")
	}
}

func TestErrorResponseIsTruncated(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("<html>\n" + strings.Repeat("x", 10_000) + "</html>"))
	}))
	defer srv.Close()

	client, err := NewWithHTTP(srv.URL, "token", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	err = client.restJSON(context.Background(), http.MethodGet, "/api/v4/things", nil, nil)
	if err == nil || len(err.Error()) > maxErrorDetailBytes+100 || strings.Contains(err.Error(), "\n") {
		t.Fatalf("err length=%d", len(err.Error()))
	}
}

func TestLimitedBodyRejectsOversizedResponse(t *testing.T) {
	body := limitedBody{ReadCloser: io.NopCloser(strings.NewReader(strings.Repeat("a", 11))), remaining: 10}
	_, err := io.ReadAll(&body)
	if !errors.Is(err, errResponseTooLarge) {
		t.Fatalf("err=%v", err)
	}
	exact := limitedBody{ReadCloser: io.NopCloser(strings.NewReader(strings.Repeat("a", 10))), remaining: 10}
	if data, err := io.ReadAll(&exact); err != nil || len(data) != 10 {
		t.Fatalf("data=%d err=%v", len(data), err)
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	header := func(v string) *http.Response {
		return &http.Response{Header: http.Header{"Retry-After": []string{v}}}
	}
	if got := retryAfter(header("5"), 0, now); got != 5*time.Second {
		t.Fatalf("seconds: %v", got)
	}
	if got := retryAfter(header(now.Add(10*time.Second).Format(http.TimeFormat)), 0, now); got != 10*time.Second {
		t.Fatalf("date: %v", got)
	}
	if got := retryAfter(header("3600"), 0, now); got != maxRetryDelay {
		t.Fatalf("cap: %v", got)
	}
	if got := retryAfter(&http.Response{Header: http.Header{}}, 2, now); got != 4*time.Second {
		t.Fatalf("backoff: %v", got)
	}
}
