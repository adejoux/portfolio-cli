package sync

import (
	"bytes"
	"testing"
)

func TestApplyOptionsCanCarryDebugSink(t *testing.T) {
	var out bytes.Buffer
	opts := ApplyOptions{DebugGraphQL: true, DebugOut: &out}
	if !opts.DebugGraphQL || opts.DebugOut == nil {
		t.Fatal("debug options not retained")
	}
}
