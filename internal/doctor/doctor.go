package doctor

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/example/portfolio-cli/internal/config"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

type Check struct {
	ID      string         `json:"id"`
	Group   string         `json:"group"`
	Status  string         `json:"status"`
	Message string         `json:"message,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

type Report struct {
	Healthy bool    `json:"healthy"`
	Checks  []Check `json:"checks"`
}

type Options struct {
	Remote   string
	Full     bool
	GraphQL  bool
	Debug    bool
	DebugOut io.Writer
}

func Run(ctx context.Context, cfg config.Config, opts Options) Report {
	report := Report{Healthy: true}
	add := func(c Check) {
		report.Checks = append(report.Checks, c)
		if c.Status == "error" {
			report.Healthy = false
		}
	}

	if !opts.GraphQL {
		root := cfg.Storage.Root
		if strings.TrimSpace(root) == "" {
			root = "."
		}
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			add(Check{ID: "local.storage_root", Group: "Local", Status: "error", Message: fmt.Sprintf("storage root %q is unavailable", root)})
		} else {
			add(Check{ID: "local.storage_root", Group: "Local", Status: "ok", Details: map[string]any{"path": filepath.Clean(root)}})
		}
		for _, d := range []struct{ id, path string }{
			{"local.issues_dir", cfg.Storage.IssuesDir},
			{"local.epics_dir", cfg.Storage.EpicsDir},
			{"local.projects_dir", cfg.Storage.ProjectsDir},
			{"local.milestones_dir", cfg.Storage.MilestonesDir},
		} {
			if strings.TrimSpace(d.path) == "" {
				add(Check{ID: d.id, Group: "Local", Status: "error", Message: "directory is not configured"})
			} else {
				add(Check{ID: d.id, Group: "Local", Status: "ok", Details: map[string]any{"path": d.path}})
			}
		}
	}

	remoteName := strings.TrimSpace(opts.Remote)
	if remoteName == "" && len(cfg.Remotes) == 1 {
		for name := range cfg.Remotes {
			remoteName = name
		}
	}
	if remoteName == "" {
		add(Check{ID: "gitlab.remote", Group: "GitLab", Status: "error", Message: "select a remote with --remote (required when zero or multiple remotes are configured)"})
		return report
	}
	remote, ok := cfg.Remotes[remoteName]
	if !ok {
		add(Check{ID: "gitlab.remote", Group: "GitLab", Status: "error", Message: fmt.Sprintf("remote %q is not configured", remoteName)})
		return report
	}
	add(Check{ID: "gitlab.remote", Group: "GitLab", Status: "ok", Details: map[string]any{"name": remoteName, "url": remote.URL, "group_path": remote.GroupPath}})

	client, err := gitlabremote.New(remote)
	if err != nil {
		add(Check{ID: "gitlab.client", Group: "GitLab", Status: "error", Message: err.Error()})
		return report
	}
	if opts.Debug {
		out := opts.DebugOut
		if out == nil {
			out = io.Discard
		}
		client.SetGraphQLDebug(true, out)
	}
	add(Check{ID: "gitlab.client", Group: "GitLab", Status: "ok"})

	diagnostics, err := client.DiagnoseGraphQL(ctx, remote.GroupPath, opts.Full)
	if err != nil {
		add(Check{ID: "graphql.introspection", Group: "GraphQL", Status: "error", Message: err.Error()})
		return report
	}
	add(Check{ID: "graphql.introspection", Group: "GraphQL", Status: "ok"})
	for _, c := range diagnostics.Checks {
		add(Check{ID: c.ID, Group: "GraphQL", Status: c.Status, Message: c.Message, Details: c.Details})
	}
	if diagnostics.StatusInputField != "" {
		add(Check{ID: "capability.issue_status", Group: "Capabilities", Status: "ok", Details: map[string]any{"input_field": diagnostics.StatusInputField}})
	}
	return report
}
