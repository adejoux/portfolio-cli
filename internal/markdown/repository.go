package markdown

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/fsutil"
	"gopkg.in/yaml.v3"
)

type Repository struct{ cfg config.Config }

func New(cfg config.Config) *Repository { return &Repository{cfg: cfg} }

func (r *Repository) Root() string { return r.cfg.Storage.Root }

func (r *Repository) dir(kind domain.Kind) string {
	rel := r.cfg.Storage.IssuesDir
	if kind == domain.KindEpic {
		rel = r.cfg.Storage.EpicsDir
	}
	return filepath.Join(r.cfg.Storage.Root, rel)
}

// Save writes an item to the file named after its slug. It refuses to replace
// the file of an item with another ID.
func (r *Repository) Save(item *domain.WorkItem) error {
	if err := os.MkdirAll(r.dir(item.Kind), 0o755); err != nil {
		return err
	}
	if err := checkFileStem("slug", item.Slug); err != nil {
		return err
	}
	path := filepath.Join(r.dir(item.Kind), item.Slug+".md")
	if existing, err := parse(path); err == nil {
		if existing.ID != item.ID {
			return fmt.Errorf("%s slug %q already exists, used by %s", item.Kind, item.Slug, existing.ID)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	meta, err := yaml.Marshal(item)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	b.Write(meta)
	b.WriteString("---\n\n")
	b.WriteString(item.Description)
	if !strings.HasSuffix(item.Description, "\n") {
		b.WriteByte('\n')
	}
	if err := fsutil.WriteFileAtomic(path, b.Bytes(), 0o644); err != nil {
		return err
	}
	item.Path = path
	return nil
}

// Rename saves an item under its new slug and removes the previous Markdown file.
// The stable item ID is preserved.
func (r *Repository) Rename(item *domain.WorkItem, oldPath string) error {
	newPath := filepath.Join(r.dir(item.Kind), item.Slug+".md")
	if oldPath != newPath {
		if _, err := os.Stat(newPath); err == nil {
			return fmt.Errorf("%s slug %q already exists", item.Kind, item.Slug)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := r.Save(item); err != nil {
		return err
	}
	if oldPath != "" && oldPath != item.Path {
		if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove previous file: %w", err)
		}
	}
	return nil
}

func parse(path string) (*domain.WorkItem, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	parts := bytes.SplitN(b, []byte("---"), 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("%s: missing YAML front matter", path)
	}
	var item domain.WorkItem
	if err := yaml.Unmarshal(parts[1], &item); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	item.Description = strings.TrimSpace(string(parts[2]))
	item.Path = path
	return &item, nil
}

func (r *Repository) List(kind domain.Kind) ([]*domain.WorkItem, error) {
	dir := r.dir(kind)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*domain.WorkItem
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
			continue
		}
		item, err := parse(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (r *Repository) Find(kind domain.Kind, ref string) (*domain.WorkItem, error) {
	items, err := r.List(kind)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.ID == ref || item.Slug == ref {
			return item, nil
		}
	}
	var titleMatch *domain.WorkItem
	for _, item := range items {
		if strings.EqualFold(item.Title, ref) {
			if titleMatch != nil {
				return nil, fmt.Errorf("multiple %ss have title %q; use an ID or slug", kind, ref)
			}
			titleMatch = item
		}
	}
	if titleMatch != nil {
		return titleMatch, nil
	}
	return nil, fmt.Errorf("%s %q not found", kind, ref)
}
