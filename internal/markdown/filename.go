package markdown

import (
	"fmt"
	"strings"
)

// checkFileStem guards the identifiers that become file names (work item and
// milestone slugs, project IDs). They arrive from the CLI, the TUI, the HTTP
// API and GitLab imports, so a separator or ".." must never be able to move a
// write outside the configured directory.
func checkFileStem(kind, stem string) error {
	if stem == "" {
		return fmt.Errorf("%s is required", kind)
	}
	if stem == "." || stem == ".." || strings.HasPrefix(stem, ".") ||
		strings.ContainsAny(stem, `/\:`) || strings.ContainsRune(stem, 0) {
		return fmt.Errorf("invalid %s %q: must not contain path separators or start with a dot", kind, stem)
	}
	return nil
}
