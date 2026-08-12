package config

import (
	"errors"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Remote struct {
	Type      string `yaml:"type"`
	URL       string `yaml:"url"`
	TokenEnv  string `yaml:"token_env"`
	GroupPath string `yaml:"group_path"`
}

type Config struct {
	Version int `yaml:"version"`
	Storage struct {
		Root          string `yaml:"root"`
		IssuesDir     string `yaml:"issues_dir"`
		EpicsDir      string `yaml:"epics_dir"`
		ProjectsDir   string `yaml:"projects_dir"`
		MilestonesDir string `yaml:"milestones_dir"`
	} `yaml:"storage"`
	Templates struct {
		IssuesDir    string `yaml:"issues_dir"`
		EpicsDir     string `yaml:"epics_dir"`
		IssueDefault string `yaml:"issue_default"`
		EpicDefault  string `yaml:"epic_default"`
	} `yaml:"templates"`
	Remotes map[string]Remote `yaml:"remotes"`
}

func Default() Config {
	var c Config
	c.Version = 1
	c.Storage.Root = "."
	c.Storage.IssuesDir = "portfolio/issues"
	c.Storage.EpicsDir = "portfolio/epics"
	c.Storage.ProjectsDir = "portfolio/projects"
	c.Storage.MilestonesDir = "portfolio/milestones"
	c.Templates.IssuesDir = "templates/issues"
	c.Templates.EpicsDir = "templates/epics"
	c.Templates.IssueDefault = "feature"
	c.Templates.EpicDefault = "product"
	return c
}

func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := yaml.Unmarshal(b, &c); err != nil {
		return c, err
	}
	base := filepath.Dir(path)
	if c.Storage.Root == "" {
		c.Storage.Root = base
	} else if !filepath.IsAbs(c.Storage.Root) {
		c.Storage.Root = filepath.Clean(filepath.Join(base, c.Storage.Root))
	}
	return c, nil
}
