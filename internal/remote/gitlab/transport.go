package gitlab

import (
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	// maxResponseBytes bounds any single GitLab response held in memory.
	maxResponseBytes = 64 << 20
	// maxErrorDetailBytes bounds the response excerpt carried in error
	// messages; GitLab error pages can be large HTML documents.
	maxErrorDetailBytes = 512
	// maxRateLimitRetries is how many times a request rejected with HTTP 429
	// is retried. GitLab does not process a rate-limited request, so retrying
	// is safe for mutations too.
	maxRateLimitRetries = 3
	maxRetryDelay       = 60 * time.Second
)

var errResponseTooLarge = errors.New("gitlab response exceeds the size limit")

// newHTTPClient returns the client used for GitLab calls. Unlike
// http.DefaultClient it cannot wait forever on an unresponsive server: the
// overall timeout covers reading paged GraphQL and REST responses.
func newHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ResponseHeaderTimeout = 90 * time.Second
	return &http.Client{Transport: transport, Timeout: 3 * time.Minute}
}

type limitedBody struct {
	io.ReadCloser
	remaining int64
}

func limitResponseBody(body io.ReadCloser) io.ReadCloser {
	return &limitedBody{ReadCloser: body, remaining: maxResponseBytes}
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		// Distinguish a body that ends exactly at the limit from one that
		// keeps going.
		var probe [1]byte
		if n, _ := b.ReadCloser.Read(probe[:]); n > 0 {
			return 0, errResponseTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	return n, err
}

// retryAfter returns how long to wait before retrying a rate-limited request,
// honouring GitLab's Retry-After header and otherwise backing off
// exponentially.
func retryAfter(resp *http.Response, attempt int, now time.Time) time.Duration {
	delay := time.Duration(1<<attempt) * time.Second
	if raw := strings.TrimSpace(resp.Header.Get("Retry-After")); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
			delay = time.Duration(seconds) * time.Second
		} else if at, err := http.ParseTime(raw); err == nil {
			delay = at.Sub(now)
		}
	}
	if delay < 0 {
		delay = 0
	}
	if delay > maxRetryDelay {
		delay = maxRetryDelay
	}
	return delay
}

// errorDetail returns a bounded, single-line excerpt of an error response.
func errorDetail(raw []byte) string {
	detail := strings.TrimSpace(string(raw))
	if len(detail) > maxErrorDetailBytes {
		detail = strings.ToValidUTF8(detail[:maxErrorDetailBytes], "") + "…"
	}
	return strings.Join(strings.Fields(detail), " ")
}

func rateLimited(resp *http.Response, err error) bool {
	return err == nil && resp != nil && resp.StatusCode == http.StatusTooManyRequests
}

// replayable reports whether the request body can be sent again.
func replayable(req *http.Request) bool {
	return req.Body == nil || req.Body == http.NoBody || req.GetBody != nil
}
