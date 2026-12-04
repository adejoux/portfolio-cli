package releasenotes

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

// Options drive Prepare and Run, shared by the CLI, the TUI and the API.
type Options struct {
	Config    config.Config
	Milestone string // ID, slug or title
	// Remote names the GitLab remote whose references are cited and whose
	// merge requests are read. Empty means the only configured remote.
	Remote string
	// NoRemote leaves GitLab out: the notes use local files only.
	NoRemote        bool
	NoAgentsContext bool
	Audiences       []Audience
	// Force replaces existing files; Save false only returns the Markdown.
	Force bool
	Save  bool
	// Progress, when set, receives short status lines.
	Progress func(string)
	// MergeRequests overrides the GitLab client, for tests.
	MergeRequests MergeRequestSource
}

func (o Options) report(format string, args ...any) {
	if o.Progress != nil {
		o.Progress(fmt.Sprintf(format, args...))
	}
}

func (o Options) remoteName() string {
	if o.Remote != "" || len(o.Config.Remotes) != 1 {
		return o.Remote
	}
	for name := range o.Config.Remotes {
		return name
	}
	return ""
}

// Prepared is a milestone and the evidence its notes are written from.
type Prepared struct {
	Milestone *domain.Milestone
	Evidence  Evidence
	Warnings  []string
}

// Prepare loads the milestone and collects its evidence, including the
// merge requests unless NoRemote is set or no remote is configured.
func Prepare(ctx context.Context, opts Options) (Prepared, error) {
	cfg := opts.Config
	milestone, err := markdown.NewMilestoneRepository(cfg).Find(opts.Milestone)
	if err != nil {
		return Prepared{}, err
	}
	repo := markdown.New(cfg)
	epics, err := repo.List(domain.KindEpic)
	if err != nil {
		return Prepared{}, err
	}
	issues, err := repo.List(domain.KindIssue)
	if err != nil {
		return Prepared{}, err
	}
	projects, err := markdown.NewProjectRepository(cfg).List()
	if err != nil {
		return Prepared{}, err
	}
	remote := opts.remoteName()
	prepared := Prepared{Milestone: milestone, Evidence: Collect(cfg.ReleaseNotes, remote, milestone, append(epics, issues...), projects)}
	if opts.NoRemote || remote == "" || !mergeRequestsEnabled(cfg.ReleaseNotes) {
		return prepared, nil
	}
	remoteCfg, ok := cfg.Remotes[remote]
	if !ok {
		return Prepared{}, fmt.Errorf("remote %q is not configured", remote)
	}
	source := opts.MergeRequests
	if source == nil {
		client, err := gitlabremote.New(remoteCfg)
		if err != nil {
			prepared.Warnings = append(prepared.Warnings, fmt.Sprintf("merge requests skipped: %v", err))
			return prepared, nil
		}
		source = client
	}
	opts.report("Reading merge requests from %s…", remote)
	milestoneRemoteID := strings.TrimSpace(milestone.Remotes[remote].ID)
	var warnings []string
	prepared.Evidence, warnings = AddMergeRequests(ctx, source, cfg.ReleaseNotes, prepared.Evidence, remoteCfg.GroupPath, milestoneRemoteID)
	prepared.Warnings = append(prepared.Warnings, warnings...)
	return prepared, nil
}

func mergeRequestsEnabled(cfg config.ReleaseNotes) bool {
	return cfg.IncludeMergeRequests == nil || *cfg.IncludeMergeRequests
}

// Outcome is what Run produced.
type Outcome struct {
	Milestone *domain.Milestone
	Results   []Result
	// Paths holds the saved file of each audience when Save is set.
	Paths    map[Audience]string
	Warnings []string
}

// Run prepares the evidence and writes the notes of every audience. With
// Save, existing files are checked before any LLM call and only replaced
// with Force.
func Run(ctx context.Context, generator llm.Generator, opts Options) (Outcome, error) {
	if generator == nil {
		return Outcome{}, errors.New("LLM assistance is unavailable")
	}
	audiences := opts.Audiences
	if len(audiences) == 0 {
		audiences = Audiences
	}
	cfg := opts.Config
	milestone, err := markdown.NewMilestoneRepository(cfg).Find(opts.Milestone)
	if err != nil {
		return Outcome{}, err
	}
	if opts.Save && !opts.Force {
		for _, audience := range audiences {
			if err := CheckNew(Path(cfg, milestone, audience)); err != nil {
				return Outcome{}, err
			}
		}
	}
	prepared, err := Prepare(ctx, opts)
	if err != nil {
		return Outcome{}, err
	}
	evidence := prepared.Evidence
	if len(evidence.Delivered) == 0 && len(evidence.NotDelivered) == 0 {
		return Outcome{}, fmt.Errorf("no work item uses milestone %s", milestone.Title)
	}
	outcome := Outcome{Milestone: prepared.Milestone, Paths: map[Audience]string{}, Warnings: prepared.Warnings}
	var contextDocs []Context
	if !opts.NoAgentsContext {
		var warnings []string
		contextDocs, warnings = agentsContext(ctx, cfg, evidence)
		outcome.Warnings = append(outcome.Warnings, warnings...)
	}
	var internal *Result
	for _, audience := range audiences {
		var result Result
		if audience == AudienceCustomers && internal != nil && fullCustomers(cfg.ReleaseNotes) {
			// Same entries as the internal notes, without references: no
			// second LLM call, and no repeated warnings.
			result = *internal
			result.Audience, result.Warnings = AudienceCustomers, nil
			result.Markdown = RenderFor(internal.Draft, internal.Evidence, AudienceCustomers, cfg.ReleaseNotes, internal.Now)
		} else {
			opts.report("Writing %s release notes for %s…", audience, milestone.Title)
			result, err = Generate(ctx, generator, Request{Audience: audience, Evidence: evidence, Context: contextDocs, Config: cfg.ReleaseNotes})
			if err != nil {
				return outcome, fmt.Errorf("%s release notes: %w", audience, err)
			}
			if audience == AudienceInternal {
				internal = &result
			}
		}
		for _, warning := range result.Warnings {
			outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("%s: %s", audience, warning))
		}
		outcome.Results = append(outcome.Results, result)
		if opts.Save {
			path := Path(cfg, milestone, audience)
			if err := Write(path, result.Markdown, true); err != nil {
				return outcome, err
			}
			outcome.Paths[audience] = path
		}
	}
	return outcome, nil
}

// agentsContext gathers the global AGENTS.md and the AGENTS.md of every
// project with an item in the milestone, once each, within the configured
// total size.
func agentsContext(ctx context.Context, cfg config.Config, evidence Evidence) ([]Context, []string) {
	projectIDs := map[string]bool{}
	for _, list := range [][]EvidenceItem{evidence.Delivered, evidence.NotDelivered} {
		for _, item := range list {
			if item.ProjectID != "" {
				projectIDs[item.ProjectID] = true
			}
		}
	}
	refs := make([]string, 0, len(projectIDs))
	for id := range projectIDs {
		refs = append(refs, id)
	}
	sort.Strings(refs)
	refs = append([]string{""}, refs...)

	resolver := authoring.NewContextResolver(cfg)
	budget := cfg.Authoring.AgentsContext.MaxTotalBytes
	if budget <= 0 {
		budget = 48 * 1024
	}
	seen := map[string]bool{}
	var docs []Context
	var warnings []string
	for _, ref := range refs {
		result := resolver.Resolve(ctx, ref)
		warnings = append(warnings, result.Warnings...)
		if result.Disabled {
			return nil, dedupe(warnings)
		}
		for _, doc := range result.Documents {
			key := doc.Scope + "|" + doc.Project + "|" + doc.Path
			if seen[key] || len(doc.Content) > budget {
				continue
			}
			seen[key] = true
			budget -= len(doc.Content)
			name := doc.Path
			if doc.Project != "" {
				name = doc.Project + ":" + doc.Path
			}
			docs = append(docs, Context{Path: name, Content: doc.Content})
		}
	}
	return docs, dedupe(warnings)
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
