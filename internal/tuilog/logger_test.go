package tuilog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoggerWritesInfoAndDebug(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tui.log")
	l, err := Open(path, true)
	if err != nil {
		t.Fatal(err)
	}
	l.Info("started", "remote", "gitlab-main")
	l.Debug("request", "operation", "WorkItemUpdate")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "started") || !strings.Contains(text, "WorkItemUpdate") {
		t.Fatalf("unexpected log: %s", text)
	}
}
