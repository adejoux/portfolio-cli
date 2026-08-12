package domain

import "time"

type Milestone struct {
	ID          string               `yaml:"id"`
	Slug        string               `yaml:"slug"`
	Title       string               `yaml:"title"`
	State       string               `yaml:"state"`
	StartDate   string               `yaml:"start_date,omitempty"`
	DueDate     string               `yaml:"due_date,omitempty"`
	Remotes     map[string]RemoteRef `yaml:"remotes,omitempty"`
	CreatedAt   time.Time            `yaml:"created_at"`
	UpdatedAt   time.Time            `yaml:"updated_at"`
	Description string               `yaml:"-"`
	Path        string               `yaml:"-"`
}
