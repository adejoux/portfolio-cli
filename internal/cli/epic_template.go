package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/bulk"
	"github.com/adejoux/portfolio-cli/internal/completion"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/fsutil"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
	"github.com/adejoux/portfolio-cli/internal/usercache"
	"github.com/spf13/cobra"
)

func newEpicTemplateCmd() *cobra.Command {
	var output, remoteName string
	var force bool
	cmd := &cobra.Command{
		Use:   "template",
		Short: "Write an Excel file to fill in with many epics",
		Long: `Write an Excel file to fill in with many epics.

Its drop-down lists offer the open epics, active milestones, labels and known
users of the portfolio. With --remote, the labels are read from the GitLab
group instead, because an epic can only use group labels.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !force {
				if _, err := os.Stat(output); err == nil {
					return fmt.Errorf("%s already exists; use --force to replace it", output)
				} else if !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			lists, err := epicTemplateLists(cmd, remoteName)
			if err != nil {
				return err
			}
			content, err := bulk.EpicWorkbook(lists)
			if err != nil {
				return err
			}
			if err := fsutil.WriteFileAtomic(output, content, 0o644); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s\nLists: %d epics, %d milestones, %d labels, %d users\n",
				output, len(lists.Parents), len(lists.Milestones), len(lists.Labels), len(lists.Assignees))
			if remoteName == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "Labels come from local files; use --remote to list the GitLab group labels.")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "epics.xlsx", "Excel file to write")
	cmd.Flags().StringVar(&remoteName, "remote", "", "GitLab remote whose group labels are listed")
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing file")
	return cmd
}

func epicTemplateLists(cmd *cobra.Command, remoteName string) (bulk.Lists, error) {
	svc, _, cfg, err := app()
	if err != nil {
		return bulk.Lists{}, err
	}
	snapshot := service.Snapshot{}
	if snapshot.Epics, err = svc.List(domain.KindEpic); err != nil {
		return bulk.Lists{}, err
	}
	if snapshot.Issues, err = svc.List(domain.KindIssue); err != nil {
		return bulk.Lists{}, err
	}
	if snapshot.Projects, err = markdown.NewProjectRepository(cfg).List(); err != nil {
		return bulk.Lists{}, err
	}
	if snapshot.Milestones, err = markdown.NewMilestoneRepository(cfg).List(); err != nil {
		return bulk.Lists{}, err
	}
	for name := range cfg.Remotes {
		if remoteName != "" && name != remoteName {
			continue
		}
		// The cache only adds suggestions; without it, users come from files.
		if directory, err := usercache.NewStore(cfg.Storage.Root).Load(name); err == nil && (remoteName != "" || len(cfg.Remotes) == 1) {
			snapshot.Users = directory.Users
		}
	}

	lists := bulk.Lists{
		Parents:    bulk.ParentValues(snapshot.Epics),
		Milestones: bulk.MilestoneValues(snapshot.Milestones),
		Labels:     bulk.Values(completion.LabelOptions(snapshot)),
		Assignees:  bulk.Values(completion.UserOptions(snapshot)),
	}
	if remoteName == "" {
		return lists, nil
	}
	if remoteName, err = selectRemote(cfg, remoteName); err != nil {
		return bulk.Lists{}, err
	}
	remote := cfg.Remotes[remoteName]
	if strings.TrimSpace(remote.GroupPath) == "" {
		return bulk.Lists{}, fmt.Errorf("remote %q has no group_path configured", remoteName)
	}
	client, err := gitlabremote.New(remote)
	if err != nil {
		return bulk.Lists{}, err
	}
	labels, err := client.ListGroupLabels(cmd.Context(), remote.GroupPath)
	if err != nil {
		return bulk.Lists{}, fmt.Errorf("list the labels of group %s: %w", remote.GroupPath, err)
	}
	slices.SortFunc(labels, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	lists.Labels = slices.Compact(labels)
	return lists, nil
}
