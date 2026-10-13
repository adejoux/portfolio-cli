package cli

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/example/portfolio-cli/internal/authoring"
	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/llm"
	"github.com/example/portfolio-cli/internal/markdown"
	"github.com/spf13/cobra"
)

func newLLMCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "llm", Short: "Inspect the optional LLM authoring connection"}
	cmd.AddCommand(&cobra.Command{Use: "status", Short: "Show whether LLM assistance is available", RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		_, status := llm.New(cfg.LLM)
		data, err := json.MarshalIndent(status, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
		return nil
	}})
	return cmd
}

func newDraftCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "draft", Short: "Generate a reviewable work-item proposal with the configured LLM"}
	cmd.AddCommand(newDraftKindCmd(domain.KindIssue), newDraftKindCmd(domain.KindEpic))
	return cmd
}

func newDraftKindCmd(kind domain.Kind) *cobra.Command {
	var instruction, title, description, project, parent, milestone, templateName, mode, format string
	var labels []string
	cmd := &cobra.Command{Use: string(kind), Short: "Draft an " + string(kind), RunE: func(cmd *cobra.Command, _ []string) error {
		cfg, err := config.Load(configPath)
		if err != nil {
			return err
		}
		client, status := llm.New(cfg.LLM)
		if !status.Available {
			return fmt.Errorf("LLM assistance unavailable: %s", status.Reason)
		}
		proposal, err := authoring.New(cfg, client).Draft(cmd.Context(), authoring.Request{
			Mode: authoring.Mode(mode), Kind: kind, Instruction: instruction,
			Title: title, Description: description, Project: project, Parent: parent,
			Milestone: milestone, Template: templateName, Labels: labels,
			AllowedLabels: localLabels(cfg),
		})
		if err != nil {
			return err
		}
		if strings.EqualFold(format, "json") {
			data, _ := json.MarshalIndent(proposal, "", "  ")
			fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return nil
		}
		fmt.Fprintf(cmd.OutOrStdout(), "# %s\n\n%s", proposal.Title, proposal.Description)
		if len(proposal.Labels) > 0 {
			fmt.Fprintf(cmd.OutOrStdout(), "\n\nLabels: %s", strings.Join(proposal.Labels, ", "))
		}
		fmt.Fprintln(cmd.OutOrStdout())
		return nil
	}}
	cmd.Flags().StringVarP(&instruction, "prompt", "p", "", "what the issue or epic should describe")
	cmd.Flags().StringVar(&title, "title", "", "existing title to improve or complete")
	cmd.Flags().StringVar(&description, "description", "", "existing Markdown description")
	cmd.Flags().StringVar(&project, "project", "", "project context")
	cmd.Flags().StringVar(&parent, "parent", "", "parent epic context")
	cmd.Flags().StringVar(&milestone, "milestone", "", "milestone context")
	cmd.Flags().StringVar(&templateName, "template", "", "local template to use as a skeleton")
	cmd.Flags().StringSliceVar(&labels, "label", nil, "current labels")
	cmd.Flags().StringVar(&mode, "mode", string(authoring.ModeGenerate), "generate, improve, complete, shorten, or acceptance-criteria")
	cmd.Flags().StringVar(&format, "format", "markdown", "markdown or json")
	return cmd
}

func localLabels(cfg config.Config) []string {
	seen := map[string]string{}
	add := func(values []string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				seen[strings.ToLower(value)] = value
			}
		}
	}
	repo := markdown.New(cfg)
	if items, err := repo.List(domain.KindIssue); err == nil {
		for _, item := range items { add(item.Labels) }
	}
	if items, err := repo.List(domain.KindEpic); err == nil {
		for _, item := range items { add(item.Labels) }
	}
	if projects, err := markdown.NewProjectRepository(cfg).List(); err == nil {
		for _, project := range projects { add(project.Defaults.Labels) }
	}
	out := make([]string, 0, len(seen))
	for _, value := range seen { out = append(out, value) }
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

