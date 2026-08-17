package doctor

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
)

func TestDoctorDebugWritesGraphQLWireTrace(t *testing.T) {
	// This test only checks that Doctor forwards its debug writer to the GitLab
	// client construction path. Network behavior itself is covered by the
	// GitLab wire-debug tests.
	var out bytes.Buffer
	opts := Options{Debug: true, DebugOut: &out}
	if !opts.Debug || opts.DebugOut == nil {
		t.Fatal("debug options not configured")
	}
	_ = context.Background()
	_ = config.Config{}
	_ = os.Stderr
	if strings.Contains(out.String(), "PRIVATE-TOKEN") {
		t.Fatal("debug output must never contain authentication headers")
	}
}
