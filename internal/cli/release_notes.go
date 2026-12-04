package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/portfolio-cli/internal/releasenotes"
)

func newMilestoneReleaseNotesCmd() *cobra.Command {
	var audience, remote string
	var force, stdout, evidenceOnly, noAgentsContext, noRemote, publish bool
	cmd := &cobra.Command{
		Use:   "release-notes <id|slug|title>",
		Short: "Write the release notes of a milestone with the configured LLM",
		Long: "Write release notes for the internal team and for customers from the work items that use the milestone " +
			"and the merged GitLab merge requests that close them or are assigned to the milestone: closed items are " +
			"delivered, open ones are not. The LLM writes the prose; references and links are added from the portfolio. " +
			"The notes are saved under storage.release_notes_dir/<milestone>/<audience>.md, and an existing file is only " +
			"replaced with --force. --publish copies the saved customer notes into the milestone description instead.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()
			if publish {
				path, err := releasenotes.Publish(cfg, args[0])
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "Published %s into the milestone description; the next sync pushes it to GitLab\n", path)
				return nil
			}
			audiences, err := releasenotes.ParseAudience(audience)
			if err != nil {
				return err
			}
			opts := releasenotes.Options{
				Config: cfg, Milestone: args[0], Remote: remote, NoRemote: noRemote,
				NoAgentsContext: noAgentsContext, Audiences: audiences, Force: force, Save: !stdout,
				Progress: func(line string) { fmt.Fprintln(errOut, line) },
			}
			if evidenceOnly {
				prepared, err := releasenotes.Prepare(cmd.Context(), opts)
				if err != nil {
					return err
				}
				printWarnings(errOut, prepared.Warnings)
				data, err := json.MarshalIndent(prepared.Evidence, "", "  ")
				if err != nil {
					return err
				}
				fmt.Fprintln(out, string(data))
				return nil
			}
			client, status := llm.New(cfg.LLM)
			if !status.Available {
				return fmt.Errorf("LLM assistance unavailable: %s", status.Reason)
			}
			outcome, err := releasenotes.Run(cmd.Context(), client, opts)
			printWarnings(errOut, outcome.Warnings)
			if err != nil {
				return err
			}
			for _, result := range outcome.Results {
				if path, ok := outcome.Paths[result.Audience]; ok {
					fmt.Fprintf(out, "Wrote %s\n", path)
				} else {
					fmt.Fprintln(out, result.Markdown)
				}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&audience, "audience", "all", "internal, customers or all")
	cmd.Flags().StringVar(&remote, "remote", "", "remote whose references, links and merge requests are used (default: the only configured remote)")
	cmd.Flags().BoolVar(&noRemote, "no-remote", false, "use local files only, without GitLab merge requests")
	cmd.Flags().BoolVar(&force, "force", false, "replace existing release notes")
	cmd.Flags().BoolVar(&stdout, "stdout", false, "print the notes instead of saving them")
	cmd.Flags().BoolVar(&evidenceOnly, "evidence", false, "print the collected data as JSON without calling the LLM")
	cmd.Flags().BoolVar(&noAgentsContext, "no-agents-context", false, "do not send AGENTS.md context to the LLM")
	cmd.Flags().BoolVar(&publish, "publish", false, "copy the saved customer notes into the milestone description, without calling the LLM")
	return cmd
}

func printWarnings(w io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}
