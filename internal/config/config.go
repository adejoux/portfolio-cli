package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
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

// ReleaseNoteSection files the work items carrying Label (case-insensitive)
// under Title. A label ending in "::" matches every scoped label with that
// prefix, for example "type::".
type ReleaseNoteSection struct {
	Label string `yaml:"label"`
	Title string `yaml:"title"`
}

// ReleaseNotes configures "milestone release-notes".
type ReleaseNotes struct {
	// Language the notes are written in, for example "en" or "fr".
	Language string `yaml:"language"`
	// Sections are tried in order; an item matching none goes under
	// OtherSection.
	Sections     []ReleaseNoteSection `yaml:"sections"`
	OtherSection string               `yaml:"other_section"`
	// IncludeMergeRequests reads from GitLab the merged merge requests that
	// close the milestone's work items or are assigned to the milestone.
	IncludeMergeRequests *bool `yaml:"include_merge_requests"`
	// MaxDescriptionChars clips each work item description sent to the LLM.
	MaxDescriptionChars int `yaml:"max_description_chars"`
	// CustomersDetail is "full" (default): the customer notes carry the same
	// entries as the internal ones, from the same LLM answer, without
	// references or links. "summary" asks the LLM for a shorter,
	// benefit-oriented version instead.
	CustomersDetail string `yaml:"customers_detail"`
	// CustomersComingNext adds a short "coming next" paragraph to summary
	// customer notes, written from the items that were not delivered.
	CustomersComingNext *bool `yaml:"customers_coming_next"`
	// ShowProjects labels each entry with the projects of the items it
	// cites: "all" (default), "internal" (internal notes only) or "none".
	ShowProjects string `yaml:"show_projects"`
	// MaxOutputTokens raises llm.max_output_tokens for release notes, which
	// are longer than a work item draft.
	MaxOutputTokens int `yaml:"max_output_tokens"`
}

type Config struct {
	Version int `yaml:"version"`
	Storage struct {
		Root            string `yaml:"root"`
		IssuesDir       string `yaml:"issues_dir"`
		EpicsDir        string `yaml:"epics_dir"`
		ProjectsDir     string `yaml:"projects_dir"`
		MilestonesDir   string `yaml:"milestones_dir"`
		ReleaseNotesDir string `yaml:"release_notes_dir"`
	} `yaml:"storage"`
	Templates struct {
		IssuesDir    string `yaml:"issues_dir"`
		EpicsDir     string `yaml:"epics_dir"`
		IssueDefault string `yaml:"issue_default"`
		EpicDefault  string `yaml:"epic_default"`
	} `yaml:"templates"`
	Remotes      map[string]Remote `yaml:"remotes"`
	LLM          *LLM              `yaml:"llm,omitempty"`
	Authoring    Authoring         `yaml:"authoring,omitempty"`
	ReleaseNotes ReleaseNotes      `yaml:"release_notes,omitempty"`
	Sync         Sync              `yaml:"sync,omitempty"`
}

// Sync tunes synchronization for every remote.
type Sync struct {
	// DormantAfter makes a closed work item dormant once GitLab has not
	// changed it for this long and it is unchanged locally since the last
	// sync, written as a duration with an optional day unit ("180d",
	// "4320h"). Empty or "0" keeps every item active.
	DormantAfter string `yaml:"dormant_after,omitempty"`
}

// DormantAfterDuration parses DormantAfter; zero means dormancy is off.
func (s Sync) DormantAfterDuration() (time.Duration, error) {
	return ParseDays(s.DormantAfter)
}

// ParseDays parses a Go duration that may also use a "d" (day) unit, alone
// or first: "180d", "1d12h", "36h". Empty means zero.
func ParseDays(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "0" {
		return 0, nil
	}
	var days time.Duration
	if idx := strings.Index(value, "d"); idx > 0 {
		n, err := strconv.Atoi(value[:idx])
		if err != nil || n < 0 {
			return 0, fmt.Errorf("invalid duration %q", value)
		}
		days = time.Duration(n) * 24 * time.Hour
		value = value[idx+1:]
		if value == "" {
			return days, nil
		}
	}
	rest, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", value, err)
	}
	if rest < 0 {
		return 0, fmt.Errorf("duration %q must not be negative", value)
	}
	return days + rest, nil
}

func Default() Config {
	var c Config
	c.Version = 1
	c.Storage.Root = "."
	c.Storage.IssuesDir = "portfolio/issues"
	c.Storage.EpicsDir = "portfolio/epics"
	c.Storage.ProjectsDir = "portfolio/projects"
	c.Storage.MilestonesDir = "portfolio/milestones"
	c.Storage.ReleaseNotesDir = "portfolio/release-notes"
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
	c.ReleaseNotes.Language = "en"
	c.ReleaseNotes.Sections = []ReleaseNoteSection{
		{Label: "type::feature", Title: "New features"},
		{Label: "type::enhancement", Title: "Improvements"},
		{Label: "type::bug", Title: "Fixes"},
	}
	c.ReleaseNotes.OtherSection = "Other changes"
	c.ReleaseNotes.MaxDescriptionChars = 600
	c.ReleaseNotes.MaxOutputTokens = 4000
	c.ReleaseNotes.ShowProjects = "all"
	c.ReleaseNotes.CustomersDetail = "full"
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
	if _, err := c.Sync.DormantAfterDuration(); err != nil {
		return c, fmt.Errorf("sync.dormant_after: %w", err)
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
