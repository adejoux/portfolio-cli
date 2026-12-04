package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
)

func newMilestoneReleaseNotesCmd() *cobra.Command {
	var audience, remote string
	var force, stdout, evidenceOnly, noAgentsContext bool
	cmd := &cobra.Command{
		Use:   "release-notes <id|slug|title>",
		Short: "Write the release notes of a milestone with the configured LLM",
		Long: "Write release notes for the internal team and for customers from the work items that use the milestone: " +
			"closed items are delivered, open ones are not. The LLM writes the prose; references and links are added from " +
			"the portfolio. The notes are saved under storage.release_notes_dir/<milestone>/<audience>.md, and an existing " +
			"file is only replaced with --force.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			audiences, err := releasenotes.ParseAudience(audience)
			if err != nil {
				return err
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			milestone, err := markdown.NewMilestoneRepository(cfg).Find(args[0])
			if err != nil {
				return err
			}
			items, projects, err := releaseNotesItems(cfg)
			if err != nil {
				return err
			}
			if remote == "" && len(cfg.Remotes) == 1 {
				for name := range cfg.Remotes {
					remote = name
				}
			}
			evidence := releasenotes.Collect(cfg.ReleaseNotes, remote, milestone, items, projects)
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			if evidenceOnly {
				data, err := json.MarshalIndent(evidence, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(data))
				return nil
			}
			if len(evidence.Delivered) == 0 && len(evidence.NotDelivered) == 0 {
				return fmt.Errorf("no work item uses milestone %s", milestone.Title)
			}
			if !force && !stdout {
				// Refuse before spending LLM calls on notes that cannot be saved.
				for _, a := range audiences {
					if err := releasenotes.CheckNew(releasenotes.Path(cfg, milestone, a)); err != nil {
						return err
					}
				}
			}
			client, status := llm.New(cfg.LLM)
			if !status.Available {
				return fmt.Errorf("LLM assistance unavailable: %s", status.Reason)
			}
			var contextDocs []releasenotes.Context
			if !noAgentsContext {
				var warnings []string
				contextDocs, warnings = releaseNotesContext(cmd.Context(), cfg, evidence)
				for _, warning := range warnings {
					fmt.Fprintf(errOut, "warning: %s\n", warning)
				}
			}
			for _, a := range audiences {
				fmt.Fprintf(errOut, "Writing %s release notes for %s…\n", a, milestone.Title)
				result, err := releasenotes.Generate(cmd.Context(), client, releasenotes.Request{
					Audience: a, Evidence: evidence, Context: contextDocs, Config: cfg.ReleaseNotes,
				})
				if err != nil {
					return fmt.Errorf("%s release notes: %w", a, err)
				}
				for _, warning := range result.Warnings {
					fmt.Fprintf(errOut, "warning (%s): %s\n", a, warning)
				}
				if stdout {
					fmt.Fprintln(out, result.Markdown)
					continue
				}
				path := releasenotes.Path(cfg, milestone, a)
				if err := releasenotes.Write(path, result.Markdown, true); err != nil {
					return err
				}
				fmt.Fprintf(out, "Wrote %s\n", path)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&audience, "audience", "all", "internal, customers or all")
	cmd.Flags().StringVar(&remote, "remote", "", "remote whose references and links are cited (default: the only configured remote)")
	cmd.Flags().BoolVar(&force, "force", false, "replace existing release notes")
	cmd.Flags().BoolVar(&stdout, "stdout", false, "print the notes instead of saving them")
	cmd.Flags().BoolVar(&evidenceOnly, "evidence", false, "print the collected work items as JSON without calling the LLM")
	cmd.Flags().BoolVar(&noAgentsContext, "no-agents-context", false, "do not send AGENTS.md context to the LLM")
	return cmd
}

func releaseNotesItems(cfg config.Config) ([]*domain.WorkItem, []*domain.Project, error) {
	repo := markdown.New(cfg)
	epics, err := repo.List(domain.KindEpic)
	if err != nil {
		return nil, nil, err
	}
	issues, err := repo.List(domain.KindIssue)
	if err != nil {
		return nil, nil, err
	}
	projects, err := markdown.NewProjectRepository(cfg).List()
	if err != nil {
		return nil, nil, err
	}
	return append(epics, issues...), projects, nil
}

// releaseNotesContext gathers the global AGENTS.md and the AGENTS.md of every
// project with an item in the milestone, once each, within the configured
// total size.
func releaseNotesContext(ctx context.Context, cfg config.Config, evidence releasenotes.Evidence) ([]releasenotes.Context, []string) {
	projectIDs := map[string]bool{}
	for _, item := range append(append([]releasenotes.EvidenceItem{}, evidence.Delivered...), evidence.NotDelivered...) {
		if item.ProjectID != "" {
			projectIDs[item.ProjectID] = true
		}
	}
	refs := []string{""}
	for id := range projectIDs {
		refs = append(refs, id)
	}
	sort.Strings(refs[1:])

	resolver := authoring.NewContextResolver(cfg)
	budget := cfg.Authoring.AgentsContext.MaxTotalBytes
	if budget <= 0 {
		budget = 48 * 1024
	}
	seen := map[string]bool{}
	var docs []releasenotes.Context
	var warnings []string
	for _, ref := range refs {
		result := resolver.Resolve(ctx, ref)
		warnings = append(warnings, result.Warnings...)
		if result.Disabled {
			return nil, warnings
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
			docs = append(docs, releasenotes.Context{Path: name, Content: doc.Content})
		}
	}
	return docs, dedupe(warnings)
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := values[:0]
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
