package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/tuilog"
)

func TestModelKeepsDebugConfiguration(t *testing.T) {
	logger, err := tuilog.Open(t.TempDir()+"/tui.log", true)
	if err != nil {
		t.Fatal(err)
	}
	defer logger.Close()
	m := Model{logger: logger, debug: true}
	if !m.debug || !m.logger.DebugEnabled() {
		t.Fatal("TUI debug configuration was not retained")
	}
}
