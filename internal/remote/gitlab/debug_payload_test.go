package gitlab

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestDebugGraphQLLogsExactPayload(t *testing.T) {
	var out bytes.Buffer
	c := &Client{debug: true, debugOut: &out}
	req := gqlRequest{
		Query: `mutation Update($input: WorkItemUpdateInput!) { workItemUpdate(input: $input) { errors } }`,
		Variables: map[string]any{"input": map[string]any{
			"id": "gid://gitlab/WorkItem/42", "title": "Renamed epic",
		}},
	}
	payload, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	c.debugGraphQLRequest(req.Query, req.Variables, payload)
	text := out.String()
	if !strings.Contains(text, "payload:") {
		t.Fatalf("missing payload: %s", text)
	}
	if !strings.Contains(text, `"title": "Renamed epic"`) {
		t.Fatalf("missing mutation input: %s", text)
	}
	if !strings.Contains(text, `"query":`) || !strings.Contains(text, `"variables":`) {
		t.Fatalf("missing GraphQL envelope: %s", text)
	}
}
