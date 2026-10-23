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

type MilestoneRepository struct{ cfg config.Config }

func NewMilestoneRepository(cfg config.Config) *MilestoneRepository {
	return &MilestoneRepository{cfg: cfg}
}
func (r *MilestoneRepository) dir() string {
	return filepath.Join(r.cfg.Storage.Root, r.cfg.Storage.MilestonesDir)
}

func (r *MilestoneRepository) Save(m *domain.Milestone) error {
	if m.Slug == "" {
		return errors.New("milestone slug is required")
	}
	if err := os.MkdirAll(r.dir(), 0o755); err != nil {
		return err
	}
	meta, err := yaml.Marshal(m)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	b.Write(meta)
	b.WriteString("---\n\n")
	b.WriteString(m.Description)
	if !strings.HasSuffix(m.Description, "\n") {
		b.WriteByte('\n')
	}
	if err := checkFileStem("milestone slug", m.Slug); err != nil {
		return err
	}
	path := filepath.Join(r.dir(), m.Slug+".md")
	if err := fsutil.WriteFileAtomic(path, b.Bytes(), 0o644); err != nil {
		return err
	}
	m.Path = path
	return nil
}

func parseMilestone(path string) (*domain.Milestone, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text := string(b)
	if !strings.HasPrefix(text, "---\n") {
		return nil, fmt.Errorf("%s: missing YAML front matter", path)
	}
	parts := strings.SplitN(strings.TrimPrefix(text, "---\n"), "\n---\n", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("%s: invalid YAML front matter", path)
	}
	var m domain.Milestone
	if err := yaml.Unmarshal([]byte(parts[0]), &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	m.Description = strings.TrimPrefix(parts[1], "\n")
	m.Path = path
	return &m, nil
}

func (r *MilestoneRepository) List() ([]*domain.Milestone, error) {
	entries, err := os.ReadDir(r.dir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*domain.Milestone
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
			continue
		}
		m, err := parseMilestone(filepath.Join(r.dir(), e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Title < out[j].Title })
	return out, nil
}

func (r *MilestoneRepository) Find(ref string) (*domain.Milestone, error) {
	items, err := r.List()
	if err != nil {
		return nil, err
	}
	var titleMatch *domain.Milestone
	for _, m := range items {
		if m.ID == ref || m.Slug == ref {
			return m, nil
		}
		if strings.EqualFold(m.Title, ref) {
			if titleMatch != nil {
				return nil, fmt.Errorf("milestone title %q is ambiguous", ref)
			}
			titleMatch = m
		}
	}
	if titleMatch != nil {
		return titleMatch, nil
	}
	return nil, fmt.Errorf("milestone %q not found", ref)
}

func (r *MilestoneRepository) Rename(m *domain.Milestone, oldPath string) error {
	if err := checkFileStem("milestone slug", m.Slug); err != nil {
		return err
	}
	newPath := filepath.Join(r.dir(), m.Slug+".md")
	if oldPath != newPath {
		if _, err := os.Stat(newPath); err == nil {
			return fmt.Errorf("milestone slug %q already exists", m.Slug)
		}
	}
	if err := r.Save(m); err != nil {
		return err
	}
	if oldPath != "" && oldPath != m.Path {
		if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
func (r *MilestoneRepository) Delete(ref string) (*domain.Milestone, error) {
	m, err := r.Find(ref)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(m.Path); err != nil {
		return nil, err
	}
	return m, nil
}
