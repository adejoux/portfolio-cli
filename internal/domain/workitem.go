package domain

import "time"

type Kind string

const (
	KindIssue     Kind = "issue"
	KindEpic      Kind = "epic"
	KindMilestone Kind = "milestone"
)

type RemoteRef struct {
	ID        string `yaml:"id,omitempty"`
	IID       string `yaml:"iid,omitempty"`
	Reference string `yaml:"reference,omitempty"`
	URL       string `yaml:"url,omitempty"`
}

type WorkItem struct {
	ID          string               `yaml:"id"`
	Slug        string               `yaml:"slug"`
	Kind        Kind                 `yaml:"kind"`
	Title       string               `yaml:"title"`
	Project     string               `yaml:"project,omitempty"`
	State       string               `yaml:"state"`
	Status      string               `yaml:"status,omitempty"`
	Weight      *int                 `yaml:"weight,omitempty"`
	Parent      string               `yaml:"parent,omitempty"`
	Milestone   string               `yaml:"milestone,omitempty"`
	Template    string               `yaml:"template,omitempty"`
	Labels      []string             `yaml:"labels,omitempty"`
	Assignees   []string             `yaml:"assignees,omitempty"`
	DependsOn   []string             `yaml:"depends_on,omitempty"`
	Remotes     map[string]RemoteRef `yaml:"remotes,omitempty"`
	CreatedAt   time.Time            `yaml:"created_at"`
	UpdatedAt   time.Time            `yaml:"updated_at"`
	Description string               `yaml:"-"`
	Path        string               `yaml:"-"`
}
