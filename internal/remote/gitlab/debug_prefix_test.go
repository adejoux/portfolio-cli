package gitlab

import (
	"bytes"
	"strings"
	"testing"
)

func TestDebugGraphQLHasDebugLevelPrefix(t *testing.T) {
	var out bytes.Buffer
	c := &Client{debug: true, debugOut: &out}
	c.debugGraphQLRequest("query Test { __typename }", map[string]any{"x": 1}, []byte(`{"query":"query Test { __typename }","variables":{"x":1}}`))
	c.debugGraphQLResponse(500, []byte(`{"error":"boom"}`))

	text := out.String()
	if !strings.Contains(text, "level=DEBUG") {
		t.Fatalf("missing DEBUG level in trace: %s", text)
	}
	if !strings.Contains(text, "http_status=500") {
		t.Fatalf("missing HTTP status in trace: %s", text)
	}
}
