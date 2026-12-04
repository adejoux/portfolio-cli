package releasenotes

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/fsutil"
)

// Path is where an audience's notes for milestone are kept:
// <release_notes_dir>/<milestone slug>/<audience>.md under the storage root.
// They live outside the milestones folder, whose Markdown files are all read
// as milestones.
func Path(cfg config.Config, milestone *domain.Milestone, audience Audience) string {
	dir := strings.TrimSpace(cfg.Storage.ReleaseNotesDir)
	if dir == "" {
		dir = "portfolio/release-notes"
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cfg.Storage.Root, filepath.FromSlash(dir))
	}
	name := firstNonEmpty(strings.TrimSpace(milestone.Slug), milestone.ID)
	return filepath.Join(dir, name, string(audience)+".md")
}

// ErrExists is returned by Write when the file exists and force is false.
var ErrExists = errors.New("release notes already exist")

// CheckNew returns ErrExists when path exists, so a caller can refuse before
// generating notes it could not save.
func CheckNew(path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%w: %s (use --force to replace it)", ErrExists, path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Write saves content to path. An existing file, which may hold manual edits,
// is only replaced when force is set.
func Write(path, content string, force bool) error {
	if !force {
		if err := CheckNew(path); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, []byte(content), 0o644)
}
