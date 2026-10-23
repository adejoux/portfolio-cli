package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
)

type syncProgressRenderer struct {
	out         io.Writer
	interactive bool
	lastWidth   int
	lastLine    string
}

func newSyncProgressRenderer(out io.Writer) *syncProgressRenderer {
	renderer := &syncProgressRenderer{out: out}
	if file, ok := out.(*os.File); ok {
		if info, err := file.Stat(); err == nil {
			renderer.interactive = info.Mode()&os.ModeCharDevice != 0
		}
	}
	return renderer
}

func (r *syncProgressRenderer) Update(event portfoliosync.ProgressEvent) {
	if r == nil || r.out == nil {
		return
	}
	line := formatSyncProgress(event)
	if line == r.lastLine {
		return
	}
	r.lastLine = line
	if r.interactive {
		padding := max(0, r.lastWidth-len(line))
		fmt.Fprintf(r.out, "\r%s%s", line, strings.Repeat(" ", padding))
		r.lastWidth = len(line)
		return
	}
	fmt.Fprintln(r.out, line)
}

func (r *syncProgressRenderer) Finish() {
	if r != nil && r.out != nil && r.interactive && r.lastLine != "" {
		fmt.Fprintln(r.out)
	}
}

func formatSyncProgress(event portfoliosync.ProgressEvent) string {
	const width = 20
	phaseFraction := 0.0
	if event.Total > 0 {
		phaseFraction = float64(event.Current) / float64(event.Total)
	}
	overall := 0.0
	if event.PhaseCount > 0 {
		overall = (float64(max(0, event.PhaseIndex-1)) + phaseFraction) / float64(event.PhaseCount)
	}
	filled := min(width, max(0, int(overall*width)))
	count := ""
	if event.Total > 0 {
		count = fmt.Sprintf(" %d/%d", event.Current, event.Total)
	}
	item := ""
	if event.ItemTitle != "" {
		item = " · " + event.ItemTitle
	}
	return fmt.Sprintf("[%s%s] %3.0f%% · %s%s%s", strings.Repeat("=", filled), strings.Repeat("-", width-filled), overall*100, event.Message, count, item)
}

