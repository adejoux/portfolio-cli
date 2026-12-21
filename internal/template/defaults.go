package template

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// defaultTemplates holds the starter templates written by "portfolio init".
// They are the same files as examples/templates.
//
//go:embed defaults
var defaultTemplates embed.FS

// WriteDefaults writes the starter templates below dir, as issues/<name>.md
// and epics/<name>.md. An existing file is kept.
func WriteDefaults(dir string) error {
	root, err := fs.Sub(defaultTemplates, "defaults")
	if err != nil {
		return err
	}
	return fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		content, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("write template %s: %w", name, err)
		}
		_, err = f.Write(content)
		return errors.Join(err, f.Close())
	})
}
