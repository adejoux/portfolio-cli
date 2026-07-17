package template

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
)

func TestRenderEditableSkeleton(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "templates", "issues")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "feature.md"), []byte("# {{ .Title }}\n\n## Objective\n\n<!-- fill me -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Storage.Root = root
	cfg.Templates.IssuesDir = "templates/issues"

	got, err := New(cfg).Render(&domain.WorkItem{Kind: domain.KindIssue, Template: "feature", Title: "Schematics provider"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "# Schematics provider") {
		t.Fatalf("title was not rendered: %q", got)
	}
	if !strings.Contains(got, "<!-- fill me -->") {
		t.Fatalf("editable placeholder was not preserved: %q", got)
	}
}
