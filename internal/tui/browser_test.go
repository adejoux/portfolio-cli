package tui

import "testing"

func TestOpenSelectedInBrowserRequiresWebURL(t *testing.T) {
	m := Model{rows: []row{{ID: "issue-1", Title: "Issue"}}}
	m.cursor = 0
	if cmd := m.openSelectedInBrowser(); cmd != nil {
		t.Fatal("expected no command when selected item has no web URL")
	}
	if m.status != "Selected item has no web page" {
		t.Fatalf("status = %q", m.status)
	}
}

func TestOpenSelectedInBrowserBuildsCommand(t *testing.T) {
	m := Model{rows: []row{{ID: "issue-1", Title: "Issue", RemoteURL: "https://gitlab.example.com/group/project/-/issues/1"}}}
	m.cursor = 0
	if cmd := m.openSelectedInBrowser(); cmd == nil {
		t.Fatal("expected browser command for selected item URL")
	}
	if m.status != "Opening web page…" {
		t.Fatalf("status = %q", m.status)
	}
}
