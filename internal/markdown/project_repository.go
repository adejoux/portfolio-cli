package markdown

import (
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

type ProjectRepository struct{ cfg config.Config }

func NewProjectRepository(cfg config.Config) *ProjectRepository { return &ProjectRepository{cfg: cfg} }

func (r *ProjectRepository) dir() string {
	return filepath.Join(r.cfg.Storage.Root, r.cfg.Storage.ProjectsDir)
}

func (r *ProjectRepository) Save(project *domain.Project) error {
	if err := checkFileStem("project id", project.ID); err != nil {
		return err
	}
	if strings.TrimSpace(project.Name) == "" {
		return errors.New("project name is required")
	}
	if err := os.MkdirAll(r.dir(), 0o755); err != nil {
		return err
	}
	path := filepath.Join(r.dir(), project.ID+".yaml")
	data, err := yaml.Marshal(project)
	if err != nil {
		return fmt.Errorf("marshal project: %w", err)
	}
	if err := fsutil.WriteFileAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("write project: %w", err)
	}
	project.Path = path
	return nil
}

func (r *ProjectRepository) List() ([]*domain.Project, error) {
	entries, err := os.ReadDir(r.dir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var projects []*domain.Project
	for _, entry := range entries {
		if entry.IsDir() || (filepath.Ext(entry.Name()) != ".yaml" && filepath.Ext(entry.Name()) != ".yml") {
			continue
		}
		path := filepath.Join(r.dir(), entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var project domain.Project
		if err := yaml.Unmarshal(data, &project); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		project.Path = path
		projects = append(projects, &project)
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Name < projects[j].Name })
	return projects, nil
}

func (r *ProjectRepository) Find(ref string) (*domain.Project, error) {
	projects, err := r.List()
	if err != nil {
		return nil, err
	}
	for _, project := range projects {
		if project.ID == ref {
			return project, nil
		}
	}
	var match *domain.Project
	for _, project := range projects {
		if strings.EqualFold(project.Name, ref) {
			if match != nil {
				return nil, fmt.Errorf("multiple projects have name %q; use the project id", ref)
			}
			match = project
		}
	}
	if match != nil {
		return match, nil
	}
	return nil, fmt.Errorf("project %q not found", ref)
}

func (r *ProjectRepository) Delete(ref string) (*domain.Project, error) {
	project, err := r.Find(ref)
	if err != nil {
		return nil, err
	}
	if err := os.Remove(project.Path); err != nil {
		return nil, fmt.Errorf("delete project: %w", err)
	}
	return project, nil
}
