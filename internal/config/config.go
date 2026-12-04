package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Remote struct {
	Type      string `yaml:"type"`
	URL       string `yaml:"url"`
	TokenEnv  string `yaml:"token_env"`
	GroupPath string `yaml:"group_path"`
	// FullVerificationInterval is how long a sync plan may rely on GitLab's
	// incremental updatedAt feed before it reads a summary of every linked
	// item again, written as a Go duration such as "24h" or "6h30m". Empty
	// means DefaultFullVerificationInterval; "0" verifies on every plan.
	FullVerificationInterval string `yaml:"full_verification_interval,omitempty"`
}

// DefaultFullVerificationInterval is the periodic full verification interval
// of a remote that does not set full_verification_interval.
const DefaultFullVerificationInterval = 24 * time.Hour

// FullVerificationEvery returns the remote's full verification interval.
func (r Remote) FullVerificationEvery() (time.Duration, error) {
	value := strings.TrimSpace(r.FullVerificationInterval)
	if value == "" {
		return DefaultFullVerificationInterval, nil
	}
	interval, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("full_verification_interval %q: %w", value, err)
	}
	if interval < 0 {
		return 0, fmt.Errorf("full_verification_interval %q must not be negative", value)
	}
	return interval, nil
}

// LLM configures the optional OpenAI-compatible authoring assistant. Endpoint
// is the API base URL (for example https://api.openai.com/v1); credentials are
// only ever read from TokenEnv.
type LLM struct {
	Provider              string `yaml:"provider"`
	Endpoint              string `yaml:"endpoint"`
	Model                 string `yaml:"model"`
	TokenEnv              string `yaml:"token_env"`
	TimeoutSeconds        int    `yaml:"timeout_seconds"`
	ConnectTimeoutSeconds int    `yaml:"connect_timeout_seconds"`
	IdleTimeoutSeconds    int    `yaml:"idle_timeout_seconds"`
	TotalTimeoutSeconds   int    `yaml:"total_timeout_seconds"`
	Streaming             *bool  `yaml:"streaming"`
	MaxOutputTokens       int    `yaml:"max_output_tokens"`
}

type AgentsContext struct {
	Enabled        bool   `yaml:"enabled"`
	GlobalFile     string `yaml:"global_file"`
	RemoteFallback bool   `yaml:"remote_fallback"`
	Cache          bool   `yaml:"cache"`
	MaxFileBytes   int    `yaml:"max_file_bytes"`
	MaxTotalBytes  int    `yaml:"max_total_bytes"`
}

type Authoring struct {
	AgentsContext AgentsContext `yaml:"agents_context"`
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
	Remotes   map[string]Remote `yaml:"remotes"`
	LLM       *LLM              `yaml:"llm,omitempty"`
	Authoring Authoring         `yaml:"authoring,omitempty"`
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
	// AGENTS.md context only reaches the LLM when one is configured; it can
	// be turned off with authoring.agents_context.enabled: false.
	c.Authoring.AgentsContext.Enabled = true
	c.Authoring.AgentsContext.GlobalFile = "AGENTS.md"
	c.Authoring.AgentsContext.RemoteFallback = true
	c.Authoring.AgentsContext.Cache = true
	c.Authoring.AgentsContext.MaxFileBytes = 32 * 1024
	c.Authoring.AgentsContext.MaxTotalBytes = 48 * 1024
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
	for name, remote := range c.Remotes {
		if _, err := remote.FullVerificationEvery(); err != nil {
			return c, fmt.Errorf("remote %q: %w", name, err)
		}
	}
	base := filepath.Dir(path)
	if c.Storage.Root == "" {
		c.Storage.Root = base
	} else if !filepath.IsAbs(c.Storage.Root) {
		c.Storage.Root = filepath.Clean(filepath.Join(base, c.Storage.Root))
	}
	return c, nil
}
