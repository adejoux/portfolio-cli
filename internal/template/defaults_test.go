package template

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteDefaultsKeepsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	feature := filepath.Join(dir, "issues", "feature.md")
	if err := os.MkdirAll(filepath.Dir(feature), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(feature, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteDefaults(dir); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(feature); err != nil || string(got) != "mine\n" {
		t.Fatalf("existing template was replaced: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "epics", "product.md")); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultsMatchExamples(t *testing.T) {
	read := func(root fs.FS) map[string]string {
		files := map[string]string{}
		err := fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			content, err := fs.ReadFile(root, name)
			files[name] = string(content)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	embedded, err := fs.Sub(defaultTemplates, "defaults")
	if err != nil {
		t.Fatal(err)
	}
	defaults, examples := read(embedded), read(os.DirFS("../../examples/templates"))
	if len(defaults) != len(examples) {
		t.Fatalf("%d default templates, %d examples", len(defaults), len(examples))
	}
	for name, content := range examples {
		if defaults[name] != content {
			t.Errorf("%s differs between defaults and examples/templates", name)
		}
	}
}
