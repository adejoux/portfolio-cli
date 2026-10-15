package domain

import "time"

type ProjectGitLab struct {
	Remote string `yaml:"remote,omitempty"`
	Path   string `yaml:"path,omitempty"`
}

type ProjectDefaults struct {
	IssueTemplate string   `yaml:"issue_template,omitempty"`
	Labels        []string `yaml:"labels,omitempty"`
	Assignees     []string `yaml:"assignees,omitempty"`
}

type ProjectAuthoring struct {
	Workspace  string `yaml:"workspace,omitempty"`
	AgentsFile string `yaml:"agents_file,omitempty"`
	Ref        string `yaml:"ref,omitempty"`
}

type Project struct {
	ID          string           `yaml:"id"`
	Name        string           `yaml:"name"`
	Description string           `yaml:"description,omitempty"`
	GitLab      ProjectGitLab    `yaml:"gitlab,omitempty"`
	Defaults    ProjectDefaults  `yaml:"defaults,omitempty"`
	Owners      []string         `yaml:"owners,omitempty"`
	Authoring   ProjectAuthoring `yaml:"authoring,omitempty"`
	CreatedAt   time.Time        `yaml:"created_at"`
	UpdatedAt   time.Time        `yaml:"updated_at"`
	Path        string           `yaml:"-"`
}
