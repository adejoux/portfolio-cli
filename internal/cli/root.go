package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/doctor"
	"github.com/adejoux/portfolio-cli/internal/domain"
	portfolioimport "github.com/adejoux/portfolio-cli/internal/importer"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/portfolio"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	rendermarkdown "github.com/adejoux/portfolio-cli/internal/render/markdown"
	portfoliosearch "github.com/adejoux/portfolio-cli/internal/search"
	portfolioserver "github.com/adejoux/portfolio-cli/internal/server"
	"github.com/adejoux/portfolio-cli/internal/service"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"github.com/adejoux/portfolio-cli/internal/template"
	portfoliotui "github.com/adejoux/portfolio-cli/internal/tui"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var configPath string

func Execute() error { return newRoot().Execute() }
func app() (*service.Service, *markdown.Repository, config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, nil, cfg, err
	}
	repo := markdown.New(cfg)
	projects := markdown.NewProjectRepository(cfg)
	return service.New(repo, projects, template.New(cfg), markdown.NewMilestoneRepository(cfg)), repo, cfg, nil
}
func newRoot() *cobra.Command {
	root := &cobra.Command{Use: "portfolio", Short: "Offline-first Markdown portfolio manager"}
	root.PersistentFlags().StringVar(&configPath, "config", "portfolio.yaml", "configuration file")
	root.AddCommand(newProjectCmd(), newMilestoneCmd(), newKindCmd(domain.KindIssue), newKindCmd(domain.KindEpic), newImportCmd(), newRenderCmd(), newSearchCmd(), newStatusCmd(), newValidateCmd(), newDoctorCmd(), newSyncCmd(), newLLMCmd(), newContextCmd(), newDraftCmd(), newTUICmd(), newServerCmd(), newInitCmd())
	return root
}
func newProjectCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "project", Short: "Manage portfolio projects"}
	cmd.AddCommand(newProjectCreateCmd(), newProjectListCmd(), newProjectShowCmd(), newProjectEditCmd(), newProjectRenameCmd(), newProjectDeleteCmd(), newProjectRefreshCmd())
	return cmd
}

func projectRepository() (*markdown.ProjectRepository, *markdown.Repository, config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, nil, cfg, err
	}
	return markdown.NewProjectRepository(cfg), markdown.New(cfg), cfg, nil
}

func newProjectCreateCmd() *cobra.Command {
	var id, name, description, remote, gitlabPath, issueTemplate, workspace, agentsFile, authoringRef string
	var labels, owners, assignees []string
	var edit bool
	cmd := &cobra.Command{Use: "create", Short: "Create a project definition", RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("--name is required")
		}
		if id == "" {
			id = service.Slug(name)
		}
		repo, _, _, err := projectRepository()
		if err != nil {
			return err
		}
		if _, err := repo.Find(id); err == nil {
			return fmt.Errorf("project %q already exists", id)
		}
		now := time.Now().UTC()
		project := &domain.Project{ID: id, Name: name, Description: description, GitLab: domain.ProjectGitLab{Remote: remote, Path: gitlabPath}, Defaults: domain.ProjectDefaults{IssueTemplate: issueTemplate, Labels: labels, Assignees: assignees}, Authoring: domain.ProjectAuthoring{Workspace: workspace, AgentsFile: agentsFile, Ref: authoringRef}, Owners: owners, CreatedAt: now, UpdatedAt: now}
		if err := repo.Save(project); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Created project %s\nID: %s\nFile: %s\n", project.Name, project.ID, project.Path)
		if edit {
			return openEditor(project.Path)
		}
		return nil
	}}
	cmd.Flags().StringVar(&id, "id", "", "stable project id; defaults to a slug of the name")
	cmd.Flags().StringVar(&name, "name", "", "display name")
	cmd.Flags().StringVar(&description, "description", "", "short project description")
	cmd.Flags().StringVar(&remote, "remote", "", "default remote name")
	cmd.Flags().StringVar(&gitlabPath, "gitlab-path", "", "GitLab namespace/project path")
	cmd.Flags().StringVar(&issueTemplate, "issue-template", "", "default issue template")
	cmd.Flags().StringVar(&workspace, "workspace", "", "local project checkout used for authoring context")
	cmd.Flags().StringVar(&agentsFile, "agents-file", "", "AGENTS.md path relative to the project checkout")
	cmd.Flags().StringVar(&authoringRef, "authoring-ref", "", "Git ref used when loading AGENTS.md remotely")
	cmd.Flags().StringSliceVar(&labels, "label", nil, "default labels")
	cmd.Flags().StringSliceVar(&owners, "owner", nil, "project owners")
	cmd.Flags().StringSliceVar(&assignees, "assignee", nil, "default assignees")
	cmd.Flags().BoolVarP(&edit, "edit", "e", false, "open the generated YAML file in $VISUAL or $EDITOR")
	return cmd
}

func newProjectListCmd() *cobra.Command {
	return &cobra.Command{Use: "list", Short: "List projects", RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, _, err := projectRepository()
		if err != nil {
			return err
		}
		projects, err := repo.List()
		if err != nil {
			return err
		}
		if len(projects) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No projects found")
			return nil
		}
		for _, p := range projects {
			target := p.GitLab.Path
			if target == "" {
				target = "—"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%-24s %-32s %s\n", p.ID, p.Name, target)
		}
		return nil
	}}
}

func newProjectShowCmd() *cobra.Command {
	return &cobra.Command{Use: "show <id|name>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, _, err := projectRepository()
		if err != nil {
			return err
		}
		p, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		data, err := yaml.Marshal(p)
		if err != nil {
			return err
		}
		_, err = cmd.OutOrStdout().Write(data)
		return err
	}}
}

func newProjectEditCmd() *cobra.Command {
	return &cobra.Command{Use: "edit <id|name>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, _, err := projectRepository()
		if err != nil {
			return err
		}
		p, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		return openEditor(p.Path)
	}}
}

func newProjectRenameCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <id|name> <new-name>",
		Short: "Rename a project while preserving its stable ID",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			project, oldName, err := svc.RenameProject(args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Renamed project %q to %q\nID: %s\nFile: %s\n", oldName, project.Name, project.ID, project.Path)
			return nil
		},
	}
}

func newProjectDeleteCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{Use: "delete <id|name>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		projects, items, _, err := projectRepository()
		if err != nil {
			return err
		}
		p, err := projects.Find(args[0])
		if err != nil {
			return err
		}
		if !force {
			for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
				list, e := items.List(kind)
				if e != nil {
					return e
				}
				for _, item := range list {
					if item.Project == p.ID {
						return fmt.Errorf("project %s is referenced by %s %s; use --force to delete it", p.ID, item.Kind, item.ID)
					}
				}
			}
		}
		if _, err := projects.Delete(p.ID); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Deleted project %s\n", p.Name)
		return nil
	}}
	cmd.Flags().BoolVar(&force, "force", false, "delete even when work items reference the project")
	return cmd
}

func newKindCmd(kind domain.Kind) *cobra.Command {
	cmd := &cobra.Command{Use: string(kind), Short: "Manage " + string(kind) + "s locally"}
	cmd.AddCommand(newCreateCmd(kind), newListCmd(kind), newCloseCmd(kind), newShowCmd(kind), newEditCmd(kind), newRenameCmd(kind), newDeleteCmd(kind), newUnlinkCmd(kind))
	if kind == domain.KindEpic {
		cmd.AddCommand(newEpicIssuesCmd(), newEpicRefreshCmd(), newEpicTemplateCmd())
	}
	return cmd
}
func newCreateCmd(kind domain.Kind) *cobra.Command {
	var title, project, parent, milestone, tmpl, desc, status string
	var weight int
	var labels []string
	var edit bool
	c := &cobra.Command{Use: "create", RunE: func(cmd *cobra.Command, args []string) error {
		svc, repo, _, err := app()
		if err != nil {
			return err
		}
		if title == "" {
			return fmt.Errorf("--title is required")
		}
		var weightValue *int
		if cmd.Flags().Changed("weight") {
			weightValue = &weight
		}
		item, err := svc.Create(service.CreateInput{Kind: kind, Title: title, Project: project, Parent: parent, Milestone: milestone, Template: tmpl, Description: desc, Status: status, Weight: weightValue, Labels: labels})
		if err != nil {
			return err
		}
		if kind == domain.KindIssue && strings.TrimSpace(status) != "" {
			item.Status = status
			item.UpdatedAt = time.Now().UTC()
			if err := repo.Save(item); err != nil {
				return err
			}
		}
		fmt.Printf("Created %s %s\nID: %s\nTemplate: %s\nFile: %s\nRemote: not synchronized\n", kind, item.Title, item.ID, item.Template, item.Path)
		if edit {
			return openEditor(item.Path)
		}
		return nil
	}}
	c.Flags().StringVar(&title, "title", "", "title")
	c.Flags().StringVar(&project, "project", "", "project ID or name (required for issues; not allowed for epics)")
	c.Flags().StringVar(&parent, "parent", "", "local parent ID or slug")
	c.Flags().StringVar(&milestone, "milestone", "", "global milestone ID, slug, or exact title")
	c.Flags().IntVar(&weight, "weight", 0, "weight (zero or greater)")
	if kind == domain.KindIssue {
		c.Flags().StringVar(&status, "status", "To do", "work item status, for example To do or In progress")
	}
	c.Flags().StringVar(&tmpl, "template", "", "template name")
	c.Flags().StringVar(&desc, "description", "", "description; when set, it replaces the template body")
	c.Flags().StringSliceVar(&labels, "label", nil, "labels")
	c.Flags().BoolVarP(&edit, "edit", "e", false, "open the generated Markdown file in $VISUAL or $EDITOR")
	return c
}

func newListCmd(kind domain.Kind) *cobra.Command {
	var epicRef string
	c := &cobra.Command{Use: "list", RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, _, err := app()
		if err != nil {
			return err
		}
		var items []*domain.WorkItem
		if kind == domain.KindIssue && epicRef != "" {
			_, items, err = svc.IssuesByEpic(epicRef)
		} else {
			items, err = svc.List(kind)
		}
		if err != nil {
			return err
		}
		for _, i := range items {
			fmt.Printf("%-20s %-8s %s\n", i.Slug, i.State, i.Title)
		}
		return nil
	}}
	if kind == domain.KindIssue {
		c.Flags().StringVar(&epicRef, "epic", "", "filter by parent epic ID, slug, or exact title")
	}
	return c
}

func newEpicIssuesCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "issues <id|slug|title>",
		Short: "List all issues belonging to an epic",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			epic, issues, err := svc.IssuesByEpic(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("Epic: %s (%s)\n", epic.Title, epic.Slug)
			if len(issues) == 0 {
				fmt.Println("No issues found")
				return nil
			}
			for _, issue := range issues {
				fmt.Printf("%-20s %-8s %s\n", issue.Slug, issue.State, issue.Title)
			}
			return nil
		},
	}
}
func newShowCmd(kind domain.Kind) *cobra.Command {
	return &cobra.Command{Use: "show <id|slug>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		_, repo, _, err := app()
		if err != nil {
			return err
		}
		i, err := repo.Find(kind, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("ID: %s\nTitle: %s\nState: %s\n", i.ID, i.Title, i.State)
		if i.Weight != nil {
			fmt.Printf("Weight: %d\n", *i.Weight)
		}
		fmt.Printf("Path: %s\n\n%s\n", i.Path, i.Description)
		return nil
	}}
}
func newEditCmd(kind domain.Kind) *cobra.Command {
	return &cobra.Command{Use: "edit <id|slug>", Short: "Open the Markdown file in $VISUAL or $EDITOR", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		_, repo, _, err := app()
		if err != nil {
			return err
		}
		item, err := repo.Find(kind, args[0])
		if err != nil {
			return err
		}
		return openEditor(item.Path)
	}}
}

func openEditor(path string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return fmt.Errorf("no editor configured: set VISUAL or EDITOR")
	}

	absPath, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve item path: %w", err)
	}

	// Use the shell so EDITOR values containing arguments, such as
	// "code --wait" or "nvim -f", work as expected. The file path is passed
	// as a positional argument instead of being interpolated into the command.
	c := exec.Command("sh", "-c", editor+` "$1"`, "portfolio-editor", absPath)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("open editor: %w", err)
	}
	return nil
}

func newCloseCmd(kind domain.Kind) *cobra.Command {
	return &cobra.Command{Use: "close <id|slug>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, _, err := app()
		if err != nil {
			return err
		}
		i, err := svc.Close(kind, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Closed %s %s\n", kind, i.Title)
		return nil
	}}
}

func newDeleteCmd(kind domain.Kind) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "delete <id|slug>",
		Short: fmt.Sprintf("Move a local %s to the trash; GitLab is not changed", kind),
		Long:  fmt.Sprintf("Move a local %s file to %s, detach its children and remove it from other items' dependencies. The GitLab item, if any, is kept. Without --yes, only the effects are listed.", kind, service.TrashDir),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			impact, err := svc.WorkItemDeletionImpact(kind, args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if !yes {
				fmt.Fprintf(out, "Would delete %s %s (%s)\n", kind, impact.Item.ID, impact.Item.Title)
				for _, child := range impact.Children {
					fmt.Fprintf(out, "  %s %s loses its parent\n", child.Kind, child.ID)
				}
				for _, dependent := range impact.Dependents {
					fmt.Fprintf(out, "  %s %s loses a dependency\n", dependent.Kind, dependent.ID)
				}
				fmt.Fprintln(out, "Run again with --yes to delete.")
				return nil
			}
			result, err := svc.DeleteWorkItem(kind, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Deleted %s %s; file moved to %s\n", kind, result.Item.ID, result.TrashPath)
			if n := len(result.Children); n > 0 {
				fmt.Fprintf(out, "Detached %d child item(s)\n", n)
			}
			if n := len(result.Dependents); n > 0 {
				fmt.Fprintf(out, "Removed from the dependencies of %d item(s)\n", n)
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete instead of listing the effects")
	return cmd
}

func newUnlinkCmd(kind domain.Kind) *cobra.Command {
	return &cobra.Command{
		Use:   "unlink <id|slug> <remote>",
		Short: fmt.Sprintf("Remove the GitLab mapping of a local %s; the next sync creates it again", kind),
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			item, err := svc.UnlinkWorkItem(kind, args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Unlinked %s %s from %s\n", kind, item.ID, args[1])
			return nil
		},
	}
}

func newRenameCmd(kind domain.Kind) *cobra.Command {
	return &cobra.Command{
		Use:   "rename <id|slug|title> <new-title>",
		Short: "Rename the item and its Markdown file while preserving its stable ID",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			result, err := svc.RenameWorkItem(kind, args[0], args[1])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Renamed %s %q to %q\nID: %s\nSlug: %s -> %s\nFile: %s\n", kind, result.PreviousTitle, result.Item.Title, result.Item.ID, result.PreviousSlug, result.Item.Slug, result.Item.Path)
			if result.UpdatedReferences > 0 {
				fmt.Fprintf(cmd.OutOrStdout(), "Updated references: %d\n", result.UpdatedReferences)
			}
			return nil
		},
	}
}

func newImportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import portfolio objects",
	}
	cmd.AddCommand(
		newImportProjectCmd(),
		newImportIssueCmd(),
		newImportEpicCmd(),
		newImportMilestoneCmd(),
		newImportFileCmd(),
		newImportGitLabLegacyCmd(),
	)
	return cmd
}

func newImportFileCmd() *cobra.Command {
	var file, project, remote string
	var update, dryRun bool
	cmd := &cobra.Command{
		Use:   "file",
		Short: "Import epics and issues from a YAML or JSON document",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(file) == "" {
				return fmt.Errorf("--file is required")
			}
			_, repo, cfg, err := app()
			if err != nil {
				return err
			}
			if remote == "" {
				remote, err = selectRemote(cfg, "")
				if err != nil {
					return fmt.Errorf("select import remote: %w", err)
				}
			}
			if project != "" {
				projects := markdown.NewProjectRepository(cfg)
				p, err := projects.Find(project)
				if err != nil {
					return err
				}
				project = p.ID
			}
			doc, err := portfolioimport.Load(file)
			if err != nil {
				return err
			}
			results, err := portfolioimport.New(repo).Import(doc, portfolioimport.Options{
				Remote: remote, DefaultProject: project, Update: update, DryRun: dryRun,
			})
			if err != nil {
				return err
			}
			printImportResults(cmd, results, dryRun)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "YAML or JSON import document")
	cmd.Flags().StringVar(&project, "project", "", "default project ID or exact project name")
	cmd.Flags().StringVar(&remote, "remote", "", "remote name stored in imported work items")
	cmd.Flags().BoolVar(&update, "update", false, "update items already imported from the same remote ID")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the import plan without writing files")
	return cmd
}

func newImportIssueCmd() *cobra.Command {
	var iid, project, remote string
	var update, dryRun, debugGraphQL bool
	cmd := &cobra.Command{
		Use:   "issue",
		Short: "Import a GitLab issue",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(iid) == "" {
				return fmt.Errorf("--iid is required")
			}
			if strings.TrimSpace(project) == "" {
				return fmt.Errorf("--project is required")
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			remoteCfg := cfg.Remotes[remoteName]
			client, err := gitlabremote.New(remoteCfg)
			if err != nil {
				return err
			}
			if debugGraphQL {
				client.SetGraphQLDebug(true, cmd.ErrOrStderr())
			}
			projectRepo := markdown.NewProjectRepository(cfg)
			localProject, err := projectRepo.Find(project)
			if err != nil {
				return err
			}
			if strings.TrimSpace(localProject.GitLab.Path) == "" {
				return fmt.Errorf("project %s has no gitlab.path", localProject.ID)
			}
			if localProject.GitLab.Remote != "" && localProject.GitLab.Remote != remoteName {
				return fmt.Errorf("project %s uses remote %q, not %q", localProject.ID, localProject.GitLab.Remote, remoteName)
			}
			imp := portfolioimport.NewGitLab(client, markdown.New(cfg), projectRepo, markdown.NewMilestoneRepository(cfg))
			results, err := imp.ImportIssue(cmd.Context(), iid, portfolioimport.GitLabOptions{
				RemoteName:  remoteName,
				GroupPath:   remoteCfg.GroupPath,
				ProjectID:   localProject.ID,
				ProjectPath: localProject.GitLab.Path,
				Update:      update,
				DryRun:      dryRun,
			})
			if err != nil {
				return err
			}
			printImportResults(cmd, results, dryRun)
			return nil
		},
	}
	cmd.Flags().StringVar(&iid, "iid", "", "GitLab issue IID, for example 123 for #123")
	cmd.Flags().StringVar(&project, "project", "", "local project ID or exact name")
	cmd.Flags().StringVar(&remote, "remote", "", "configured GitLab remote")
	cmd.Flags().BoolVar(&update, "update", false, "update an already linked local issue")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be imported without writing files")
	cmd.Flags().BoolVar(&debugGraphQL, "debug-graphql", false, "print GitLab GraphQL requests and responses")
	return cmd
}

func newImportEpicCmd() *cobra.Command {
	var iid, remote string
	var update, dryRun, debugGraphQL, withChildren bool
	cmd := &cobra.Command{
		Use:   "epic",
		Short: "Import a global GitLab epic",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(iid) == "" {
				return fmt.Errorf("--iid is required")
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			remoteCfg := cfg.Remotes[remoteName]
			if strings.TrimSpace(remoteCfg.GroupPath) == "" {
				return fmt.Errorf("remote %q has no group_path configured", remoteName)
			}
			client, err := gitlabremote.New(remoteCfg)
			if err != nil {
				return err
			}
			if debugGraphQL {
				client.SetGraphQLDebug(true, cmd.ErrOrStderr())
			}
			imp := portfolioimport.NewGitLab(
				client,
				markdown.New(cfg),
				markdown.NewProjectRepository(cfg),
				markdown.NewMilestoneRepository(cfg),
			)
			results, err := imp.ImportEpic(cmd.Context(), iid, portfolioimport.GitLabOptions{
				RemoteName:   remoteName,
				GroupPath:    remoteCfg.GroupPath,
				Update:       update,
				DryRun:       dryRun,
				WithChildren: withChildren,
			})
			if err != nil {
				return err
			}
			printImportResults(cmd, results, dryRun)
			return nil
		},
	}
	cmd.Flags().StringVar(&iid, "iid", "", "GitLab epic/work-item IID in group_path")
	cmd.Flags().StringVar(&remote, "remote", "", "configured GitLab remote")
	cmd.Flags().BoolVar(&update, "update", false, "update already linked local items")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be imported without writing files")
	cmd.Flags().BoolVar(&debugGraphQL, "debug-graphql", false, "print GitLab GraphQL requests and responses")
	cmd.Flags().BoolVar(&withChildren, "children", true, "recursively import child epics and mapped child issues")
	return cmd
}

func newImportMilestoneCmd() *cobra.Command {
	var remoteName string
	var iid int
	var listOnly, update, dryRun bool
	cmd := &cobra.Command{
		Use:     "milestone",
		Aliases: []string{"milestones"},
		Short:   "Import a global GitLab milestone",
		RunE: func(cmd *cobra.Command, args []string) error {
			repo, cfg, err := milestoneRepository()
			if err != nil {
				return err
			}
			remoteName, err = selectRemote(cfg, remoteName)
			if err != nil {
				return err
			}
			remoteCfg := cfg.Remotes[remoteName]
			if strings.TrimSpace(remoteCfg.GroupPath) == "" {
				return fmt.Errorf("remote %q has no group_path configured", remoteName)
			}
			client, err := gitlabremote.New(remoteCfg)
			if err != nil {
				return err
			}
			imp := portfolioimport.NewMilestoneGitLab(client, repo)
			if listOnly {
				remoteMilestones, err := imp.List(cmd.Context(), remoteCfg.GroupPath)
				if err != nil {
					return err
				}
				local, err := repo.List()
				if err != nil {
					return err
				}
				linked := map[string]bool{}
				for _, m := range local {
					if ref, ok := m.Remotes[remoteName]; ok {
						linked[ref.ID] = ref.ID != ""
						linked["iid:"+ref.IID] = ref.IID != ""
					}
				}
				fmt.Fprintln(cmd.OutOrStdout(), "IID      STATE     IMPORTED  TITLE")
				for _, rm := range remoteMilestones {
					imported := "no"
					if linked[fmt.Sprint(rm.ID)] || linked["iid:"+fmt.Sprint(rm.IID)] {
						imported = "yes"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%-7d  %-8s  %-8s  %s\n", rm.IID, rm.State, imported, rm.Title)
				}
				return nil
			}
			if iid <= 0 {
				return fmt.Errorf("--iid is required unless --list is used")
			}
			m, created, err := imp.ImportByIID(cmd.Context(), remoteName, remoteCfg.GroupPath, iid, update, dryRun)
			if err != nil {
				return err
			}
			action := "Updated"
			if created {
				action = "Imported"
			} else if !update {
				action = "Already imported"
			}
			if dryRun {
				action = "Would import"
				if !created {
					action = "Would update"
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s milestone %s\nID: %s\nGitLab: %%%d\n", action, m.Title, m.ID, iid)
			if !dryRun && m.Path != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "File: %s\n", m.Path)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remoteName, "remote", "", "GitLab remote name")
	cmd.Flags().IntVar(&iid, "iid", 0, "GitLab group milestone IID")
	cmd.Flags().BoolVar(&listOnly, "list", false, "list GitLab group milestones and import status")
	cmd.Flags().BoolVar(&update, "update", false, "refresh an already imported milestone")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be imported without writing files")
	return cmd
}

func newImportProjectCmd() *cobra.Command {
	var remoteName, projectPath, localID string
	var update, dryRun bool
	cmd := &cobra.Command{
		Use:   "project",
		Short: "Import a GitLab project definition",
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(projectPath) == "" {
				return fmt.Errorf("--path is required")
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			remoteName, err = selectRemote(cfg, remoteName)
			if err != nil {
				return err
			}
			remoteCfg := cfg.Remotes[remoteName]
			client, err := gitlabremote.New(remoteCfg)
			if err != nil {
				return err
			}
			remoteProject, err := client.GetProject(cmd.Context(), projectPath)
			if err != nil {
				return err
			}
			if strings.TrimSpace(localID) == "" {
				localID = service.Slug(remoteProject.Name)
			}
			repo := markdown.NewProjectRepository(cfg)
			existing, findErr := repo.Find(localID)
			if findErr == nil && !update {
				return fmt.Errorf("project %q already exists; use --update to refresh it", localID)
			}
			now := time.Now().UTC()
			project := existing
			created := findErr != nil
			if created {
				project = &domain.Project{ID: localID, CreatedAt: now}
			}
			project.Name = remoteProject.Name
			project.Description = remoteProject.Description
			project.GitLab = domain.ProjectGitLab{Remote: remoteName, Path: remoteProject.PathWithNamespace}
			project.UpdatedAt = now
			if dryRun {
				fmt.Fprintf(cmd.OutOrStdout(), "Would import project %s\nID: %s\nGitLab path: %s\n", project.Name, project.ID, project.GitLab.Path)
				return nil
			}
			if err := repo.Save(project); err != nil {
				return err
			}
			action := "Updated"
			if created {
				action = "Imported"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s project %s\nID: %s\nGitLab path: %s\nFile: %s\n", action, project.Name, project.ID, project.GitLab.Path, project.Path)
			return nil
		},
	}
	cmd.Flags().StringVar(&remoteName, "remote", "", "configured GitLab remote")
	cmd.Flags().StringVar(&projectPath, "path", "", "GitLab path_with_namespace, for example group/subgroup/project")
	cmd.Flags().StringVar(&localID, "id", "", "local project ID; defaults to a slug of the GitLab project name")
	cmd.Flags().BoolVar(&update, "update", false, "refresh an existing local project")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be imported without writing files")
	return cmd
}

func printImportResults(cmd *cobra.Command, results []portfolioimport.Result, dryRun bool) {
	portfolioimport.SortResults(results)
	for _, result := range results {
		symbol := map[portfolioimport.Action]string{
			portfolioimport.ActionCreate: "+",
			portfolioimport.ActionUpdate: "~",
			portfolioimport.ActionSkip:   "=",
		}[result.Action]
		fmt.Fprintf(cmd.OutOrStdout(), "%s %-6s %-5s %s", symbol, result.Action, result.Kind, result.Title)
		if result.LocalID != "" {
			fmt.Fprintf(cmd.OutOrStdout(), " [%s]", result.LocalID)
		}
		fmt.Fprintln(cmd.OutOrStdout())
	}
	if dryRun {
		fmt.Fprintln(cmd.OutOrStdout(), "Dry run: no files were written")
	}
}

// Temporary compatibility shim for scripts using `portfolio import gitlab`.
func newImportGitLabLegacyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:        "gitlab",
		Short:      "Deprecated GitLab import syntax",
		Deprecated: "use `portfolio import issue` or `portfolio import epic`",
		Hidden:     true,
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return fmt.Errorf("deprecated syntax: use `portfolio import issue --iid ... --project ...` or `portfolio import epic --iid ...`")
	}
	return cmd
}

func newRenderCmd() *cobra.Command {
	var output, title, descriptionMode string
	var includeClosed, full bool
	cmd := &cobra.Command{
		Use:   "render",
		Short: "Render the portfolio hierarchy as friendly Markdown",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			epics, err := svc.List(domain.KindEpic)
			if err != nil {
				return err
			}
			issues, err := svc.List(domain.KindIssue)
			if err != nil {
				return err
			}
			tree, err := portfolio.Build(epics, issues, portfolio.BuildOptions{IncludeClosed: includeClosed})
			if err != nil {
				return err
			}
			milestones, err := markdown.NewMilestoneRepository(cfg).List()
			if err != nil {
				return err
			}
			content, err := rendermarkdown.New(rendermarkdown.Options{Title: title, Full: full, Milestones: milestones, DescriptionMode: rendermarkdown.DescriptionMode(descriptionMode)}).Render(tree)
			if err != nil {
				return err
			}
			if output == "" || output == "-" {
				_, err = cmd.OutOrStdout().Write(content)
				return err
			}
			if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil && filepath.Dir(output) != "." {
				return err
			}
			if err := os.WriteFile(output, content, 0o644); err != nil {
				return fmt.Errorf("write rendered portfolio: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Rendered portfolio to %s\n", output)
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "-", "output file, or - for standard output")
	cmd.Flags().StringVar(&title, "title", "Portfolio", "document title")
	cmd.Flags().BoolVar(&includeClosed, "include-closed", false, "include closed epics and issues")
	cmd.Flags().BoolVar(&full, "full", false, "include complete metadata and descriptions for every epic and issue")
	cmd.Flags().StringVar(&descriptionMode, "description", "inline", "description rendering mode: inline, details, or code")
	return cmd
}

func newSearchCmd() *cobra.Command {
	var kind, state, project, label string
	var limit int
	var literal, noReindex bool

	cmd := &cobra.Command{
		Use:   "search <query>",
		Short: "Search titles, descriptions, projects, labels, assignees, and metadata",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			index := portfoliosearch.New(cfg.Storage.Root)
			if !noReindex {
				items, err := allItems(svc)
				if err != nil {
					return err
				}
				projectRepo := markdown.NewProjectRepository(cfg)
				projects, err := projectRepo.List()
				if err != nil {
					return err
				}
				if err := index.RebuildWithProjects(cmd.Context(), items, projects); err != nil {
					return err
				}
			}

			query := args[0]
			if literal {
				query = portfoliosearch.LiteralQuery(query)
			}
			var itemKind domain.Kind
			if kind != "" {
				itemKind = domain.Kind(kind)
				if itemKind != domain.KindIssue && itemKind != domain.KindEpic {
					return fmt.Errorf("invalid --kind %q: expected issue or epic", kind)
				}
			}
			results, err := index.Search(cmd.Context(), query, portfoliosearch.Filters{
				Kind: itemKind, State: state, Project: project, Label: label, Limit: limit,
			})
			if err != nil {
				return err
			}
			if len(results) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No matching work items")
				return nil
			}
			for _, result := range results {
				projectName := result.Project
				if projectName == "" {
					projectName = "—"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%-5s %-8s %-24s %s\n", result.Kind, result.State, projectName, result.Title)
				if result.Description != "" {
					fmt.Fprintf(cmd.OutOrStdout(), "      %s\n", strings.ReplaceAll(result.Description, "\n", " "))
				}
				fmt.Fprintf(cmd.OutOrStdout(), "      %s\n", result.Path)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&kind, "kind", "", "filter by issue or epic")
	cmd.Flags().StringVar(&state, "state", "", "filter by state")
	cmd.Flags().StringVar(&project, "project", "", "filter by exact project path")
	cmd.Flags().StringVar(&label, "label", "", "filter by label")
	cmd.Flags().IntVar(&limit, "limit", 50, "maximum number of results")
	cmd.Flags().BoolVar(&literal, "literal", false, "search all words literally instead of using SQLite FTS syntax")
	cmd.Flags().BoolVar(&noReindex, "no-reindex", false, "reuse the existing search index without scanning Markdown files")

	cmd.AddCommand(&cobra.Command{
		Use:   "index",
		Short: "Rebuild the SQLite full-text search index",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			items, err := allItems(svc)
			if err != nil {
				return err
			}
			index := portfoliosearch.New(cfg.Storage.Root)
			projectRepo := markdown.NewProjectRepository(cfg)
			projects, err := projectRepo.List()
			if err != nil {
				return err
			}
			if err := index.RebuildWithProjects(context.Background(), items, projects); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Indexed %d work items in %s\n", len(items), index.Path())
			return nil
		},
	})
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{Use: "status", RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, cfg, err := app()
		if err != nil {
			return err
		}
		issues, _ := svc.List(domain.KindIssue)
		epics, _ := svc.List(domain.KindEpic)
		pending := 0
		for _, i := range append(epics, issues...) {
			if len(i.Remotes) == 0 {
				pending++
			}
		}
		projects, _ := markdown.NewProjectRepository(cfg).List()
		milestones, _ := markdown.NewMilestoneRepository(cfg).List()
		for _, m := range milestones {
			if len(m.Remotes) == 0 {
				pending++
			}
		}
		fmt.Printf("Projects: %d\nMilestones: %d\nEpics: %d\nIssues: %d\nNot synchronized: %d\nNetwork: not checked\n", len(projects), len(milestones), len(epics), len(issues), pending)
		return nil
	}}
}
func newValidateCmd() *cobra.Command {
	return &cobra.Command{Use: "validate", RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, cfg, err := app()
		if err != nil {
			return err
		}
		projectRepo := markdown.NewProjectRepository(cfg)
		projects, err := projectRepo.List()
		if err != nil {
			return err
		}
		projectIDs := map[string]bool{}
		projectByID := map[string]*domain.Project{}
		for _, project := range projects {
			projectIDs[project.ID] = true
			projectByID[project.ID] = project
		}
		milestoneRepo := markdown.NewMilestoneRepository(cfg)
		milestones, err := milestoneRepo.List()
		if err != nil {
			return err
		}
		milestoneIDs := map[string]bool{}
		for _, m := range milestones {
			if m.ID == "" || m.Title == "" || m.Slug == "" {
				return fmt.Errorf("invalid milestone in %s", m.Path)
			}
			milestoneIDs[m.ID] = true
			milestoneIDs[m.Slug] = true
			milestoneIDs[strings.ToLower(m.Title)] = true
		}
		seen := map[string]string{}
		for _, k := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
			items, e := svc.List(k)
			if e != nil {
				return e
			}
			for _, i := range items {
				if i.ID == "" || i.Title == "" || i.Slug == "" {
					return fmt.Errorf("invalid item in %s", i.Path)
				}
				if p, ok := seen[i.ID]; ok {
					return fmt.Errorf("duplicate id %s in %s and %s", i.ID, p, i.Path)
				}
				seen[i.ID] = i.Path
				if i.Kind == domain.KindEpic && i.Project != "" {
					return fmt.Errorf("%s: epics are global and must not reference project %q", i.Path, i.Project)
				}
				if i.Kind == domain.KindIssue && i.Project == "" {
					return fmt.Errorf("%s: issues require a project", i.Path)
				}
				if i.Project != "" && !projectIDs[i.Project] {
					return fmt.Errorf("%s references unknown project %q", i.Path, i.Project)
				}
				if i.Milestone != "" && !milestoneIDs[i.Milestone] && !milestoneIDs[strings.ToLower(i.Milestone)] {
					return fmt.Errorf("%s references unknown milestone %q", i.Path, i.Milestone)
				}
				if i.Kind == domain.KindIssue {
					project := projectByID[i.Project]
					if project.GitLab.Path == "" {
						return fmt.Errorf("project %q has no gitlab.path for issue %s", project.ID, i.ID)
					}
					remoteName := project.GitLab.Remote
					if remoteName == "" && len(cfg.Remotes) == 1 {
						for name := range cfg.Remotes {
							remoteName = name
						}
					}
					if remoteName != "" {
						remoteCfg, ok := cfg.Remotes[remoteName]
						if !ok {
							return fmt.Errorf("project %q references unknown remote %q", project.ID, remoteName)
						}
						if i.Milestone != "" && remoteCfg.GroupPath != "" && project.GitLab.Path != remoteCfg.GroupPath && !strings.HasPrefix(project.GitLab.Path, strings.TrimRight(remoteCfg.GroupPath, "/")+"/") {
							return fmt.Errorf("%s: project %q must be inside group_path %q to use global group milestone %q", i.Path, project.GitLab.Path, remoteCfg.GroupPath, i.Milestone)
						}
					}
				}
			}
		}
		epics, err := svc.List(domain.KindEpic)
		if err != nil {
			return err
		}
		issues, err := svc.List(domain.KindIssue)
		if err != nil {
			return err
		}
		if err := service.CheckParents(epics, issues); err != nil {
			return err
		}
		if len(epics) > 0 || len(milestones) > 0 {
			for name, remote := range cfg.Remotes {
				if remote.Type == "gitlab" && strings.TrimSpace(remote.GroupPath) == "" {
					return fmt.Errorf("remote %q requires group_path because the portfolio contains global epics or milestones", name)
				}
			}
		}
		fmt.Println("Portfolio is valid")
		return nil
	}}
}

func newProjectRefreshCmd() *cobra.Command {
	return newCollectionRefreshCmd(portfoliosync.CollectionProject)
}
func newMilestoneRefreshCmd() *cobra.Command {
	return newCollectionRefreshCmd(portfoliosync.CollectionMilestone)
}
func newEpicRefreshCmd() *cobra.Command {
	return newCollectionRefreshCmd(portfoliosync.CollectionEpic)
}

func newCollectionRefreshCmd(kind portfoliosync.CollectionKind) *cobra.Command {
	var remoteName string
	var dryRun, includeClosed, debugGraphQL bool
	var conflictPolicy string
	label := string(kind)
	short := "Refresh GitLab issues linked to this " + label
	if kind == portfoliosync.CollectionEpic {
		short = "Refresh all GitLab descendants of this epic"
	}
	cmd := &cobra.Command{
		Use: "refresh <id|name>", Short: short, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if debugGraphQL {
				gitlabremote.SetDefaultDebug(true, cmd.ErrOrStderr())
				defer gitlabremote.SetDefaultDebug(false, nil)
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			itemsRepo := markdown.New(cfg)
			projectRepo := markdown.NewProjectRepository(cfg)
			milestoneRepo := markdown.NewMilestoneRepository(cfg)
			localID, requestedRemote := "", strings.TrimSpace(remoteName)
			switch kind {
			case portfoliosync.CollectionProject:
				project, err := projectRepo.Find(args[0])
				if err != nil {
					return err
				}
				localID = project.ID
				if requestedRemote == "" {
					requestedRemote = strings.TrimSpace(project.GitLab.Remote)
				}
			case portfoliosync.CollectionMilestone:
				milestone, err := milestoneRepo.Find(args[0])
				if err != nil {
					return err
				}
				localID = milestone.ID
				if requestedRemote == "" && len(milestone.Remotes) == 1 {
					for name := range milestone.Remotes {
						requestedRemote = name
					}
				}
			case portfoliosync.CollectionEpic:
				epic, err := itemsRepo.Find(domain.KindEpic, args[0])
				if err != nil {
					return err
				}
				localID = epic.ID
				if requestedRemote == "" && len(epic.Remotes) == 1 {
					for name := range epic.Remotes {
						requestedRemote = name
					}
				}
			default:
				return fmt.Errorf("unsupported collection kind %q", kind)
			}
			selectedRemote, err := selectRemote(cfg, requestedRemote)
			if err != nil {
				return err
			}
			if strings.TrimSpace(cfg.Remotes[selectedRemote].GroupPath) == "" {
				return fmt.Errorf("remote %q has no group_path configured", selectedRemote)
			}
			epics, err := itemsRepo.List(domain.KindEpic)
			if err != nil {
				return err
			}
			issues, err := itemsRepo.List(domain.KindIssue)
			if err != nil {
				return err
			}
			items := append(epics, issues...)
			projects, err := projectRepo.List()
			if err != nil {
				return err
			}
			milestones, err := milestoneRepo.List()
			if err != nil {
				return err
			}
			store := portfoliosync.NewStore(cfg.Storage.Root)
			var includeClosedOverride *bool
			if kind != portfoliosync.CollectionEpic && cmd.Flags().Changed("include-closed") {
				value := includeClosed
				includeClosedOverride = &value
			}
			plan, err := portfoliosync.RemoteCollectionPlanFor(cmd.Context(), cfg, selectedRemote, kind, localID, items, projects, milestones, store, includeClosedOverride)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "REFRESH PLAN for %s %s on %s\n", label, localID, selectedRemote)
			printCollectionChanges(cmd, plan.Changes)
			if dryRun {
				return nil
			}
			policy := portfoliosync.ConflictPolicy(strings.ToLower(strings.TrimSpace(conflictPolicy)))
			switch policy {
			case portfoliosync.ConflictFail, portfoliosync.ConflictLocal, portfoliosync.ConflictRemote:
			default:
				return fmt.Errorf("invalid --conflict value %q: expected fail, local, or remote", conflictPolicy)
			}
			collectionResult, err := portfolioimport.ApplyCollectionImports(cmd.Context(), cfg, selectedRemote, itemsRepo, projectRepo, milestoneRepo, plan, nil)
			if err != nil {
				return err
			}
			epics, err = itemsRepo.List(domain.KindEpic)
			if err != nil {
				return err
			}
			issues, err = itemsRepo.List(domain.KindIssue)
			if err != nil {
				return err
			}
			items = append(epics, issues...)
			selectedIDs := map[string]bool{}
			for _, id := range collectionResult.LocalIDs {
				if id != "" {
					selectedIDs[id] = true
				}
			}
			if current, ok := plan.Current[portfoliosync.CollectionKey(kind, localID)]; ok {
				for _, member := range current.Members {
					if member.LocalID != "" {
						selectedIDs[member.LocalID] = true
					}
				}
			}
			ids := make([]string, 0, len(selectedIDs))
			for id := range selectedIDs {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			result := portfoliosync.ApplyResult{}
			if len(ids) > 0 {
				result, err = portfoliosync.NewApplier(cfg, itemsRepo, projectRepo, store).Apply(cmd.Context(), selectedRemote, items, portfoliosync.ApplyOptions{ConflictPolicy: policy, ItemIDs: ids, DebugGraphQL: debugGraphQL, DebugOut: cmd.ErrOrStderr()})
				if err != nil {
					return err
				}
			}
			result.ImportedMembers, result.MissingRemoteMembers = collectionResult.ImportedMembers, collectionResult.MissingRemoteMembers
			if err := store.RecordCollectionPlan(selectedRemote, plan); err != nil {
				return fmt.Errorf("record collection baseline: %w", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Refreshed %s %s\nImported members: %d\nUpdated: %d\nPulled: %d\nClosed: %d\nMissing remote members: %d\n", label, localID, result.ImportedMembers, result.Updated, result.Pulled, result.Closed, result.MissingRemoteMembers)
			if result.Blocked+result.Failed > 0 {
				printApplyResult(cmd.OutOrStdout(), result)
			}
			if result.Failed > 0 {
				return fmt.Errorf("refresh completed with %d failed item(s); see FAILED above", result.Failed)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remoteName, "remote", "", "configured GitLab remote")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "preview collection membership changes without writing files")
	if kind != portfoliosync.CollectionEpic {
		cmd.Flags().BoolVar(&includeClosed, "include-closed", false, "include newly discovered closed issues in the tracked collection")
	}
	cmd.Flags().StringVar(&conflictPolicy, "conflict", "fail", "conflict policy for existing members: fail, local, or remote")
	cmd.Flags().BoolVar(&debugGraphQL, "debug-graphql", false, "print GitLab GraphQL requests and responses")
	return cmd
}

func printCollectionChanges(cmd *cobra.Command, changes []portfoliosync.CollectionChange) {
	if len(changes) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No collection membership changes")
		return
	}
	for _, change := range changes {
		symbol := "~"
		if change.Action == portfoliosync.CollectionImport {
			symbol = "+"
		} else if change.Action == portfoliosync.CollectionMissingRemote {
			symbol = "-"
		} else if change.Action == portfoliosync.CollectionBlocked {
			symbol = "!"
		}
		memberRef := change.Member.ProjectPath + "#" + change.Member.IID
		if change.Member.Kind == domain.KindEpic {
			memberRef = "&" + change.Member.IID
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s %-17s %-9s %s %s\n", symbol, change.Action, change.CollectionKind, memberRef, change.Member.Title)
		if change.Action == portfoliosync.CollectionBlocked {
			if change.Reason != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "  Why: %s\n", change.Reason)
			}
			if change.BlockedHint != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "  How to fix: %s\n", change.BlockedHint)
			}
		}
	}
}

func newSyncCmd() *cobra.Command {
	var remote string
	var debugGraphQL bool
	c := &cobra.Command{Use: "sync", Short: "Plan and inspect remote synchronization"}
	c.PersistentFlags().StringVar(&remote, "remote", "", "remote name from portfolio.yaml")
	c.PersistentFlags().BoolVar(&debugGraphQL, "debug-graphql", false, "print GitLab GraphQL queries, variables and responses (token is never printed)")

	var offlinePlan bool
	var fullPlan bool
	planCmd := &cobra.Command{
		Use:   "plan",
		Short: "Build a three-way synchronization plan against GitLab",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			items, err := allItems(svc)
			if err != nil {
				return err
			}
			store := portfoliosync.NewStore(cfg.Storage.Root)
			var plan portfoliosync.Plan
			if offlinePlan {
				plan, err = portfoliosync.NewPlanner(store).Plan(remoteName, items)
			} else {
				plan, err = portfoliosync.RemotePlanWithOptions(cmd.Context(), cfg, remoteName, items, store, debugGraphQL, cmd.ErrOrStderr(), portfoliosync.RemotePlanOptions{Full: fullPlan})
			}
			if err != nil {
				return err
			}
			snapshot, err := store.Load(remoteName)
			if err != nil {
				return err
			}
			milestones, err := markdown.NewMilestoneRepository(cfg).List()
			if err != nil {
				return err
			}
			projects, err := markdown.NewProjectRepository(cfg).List()
			if err != nil {
				return err
			}
			var milestoneChanges []portfoliosync.Change
			if offlinePlan {
				milestoneChanges = portfoliosync.PlanMilestones(remoteName, milestones, snapshot)
			} else {
				milestoneChanges, err = portfoliosync.RemoteMilestonePlanWithOptions(cmd.Context(), cfg, remoteName, milestones, store, debugGraphQL, cmd.ErrOrStderr(), plan.FullVerification)
				if err != nil {
					return err
				}
			}
			var collectionPlan portfoliosync.CollectionPlan
			if !offlinePlan && plan.FullVerification {
				collectionPlan, err = portfoliosync.RemoteCollectionPlan(cmd.Context(), cfg, remoteName, items, projects, milestones, store)
				if err != nil {
					return err
				}
				if err := store.MarkRemoteFullScan(remoteName, plan.ScanStartedAt); err != nil {
					return fmt.Errorf("record full verification: %w", err)
				}
			}
			if offlinePlan {
				fmt.Printf("OFFLINE PLAN for %s\n", remoteName)
			} else if plan.FullVerification {
				fmt.Printf("FULL SYNC VERIFICATION for %s\n", remoteName)
			} else {
				fmt.Printf("INCREMENTAL SYNC PLAN for %s (%d remote candidates)\n", remoteName, plan.RemoteCandidates)
			}
			if plan.Dormant > 0 {
				fmt.Printf("Dormant items (watched through GitLab updates only): %d\n", plan.Dormant)
			}
			if plan.BaseTime == nil {
				fmt.Println("Base snapshot: none")
			} else {
				fmt.Printf("Base snapshot: %s\n", plan.BaseTime.Format(time.RFC3339))
			}
			for _, change := range milestoneChanges {
				if change.Action == portfoliosync.ActionNoop {
					continue
				}
				symbol := map[portfoliosync.Action]string{portfoliosync.ActionCreate: "+", portfoliosync.ActionUpdate: "~", portfoliosync.ActionPull: "<", portfoliosync.ActionConflict: "!", portfoliosync.ActionClose: "-", portfoliosync.ActionBlocked: "!"}[change.Action]
				fmt.Printf("%s %-6s %-9s %s\n", symbol, change.Action, change.Kind, change.Title)
				if change.Action == portfoliosync.ActionBlocked {
					fmt.Printf("  Why: %s\n  How to fix: %s\n", change.BlockedReason, change.BlockedHint)
				}
			}
			if !offlinePlan && len(collectionPlan.Changes) > 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "Collection membership changes:")
				printCollectionChanges(cmd, collectionPlan.Changes)
			}
			for _, change := range plan.Changes {
				if change.Action == portfoliosync.ActionNoop {
					continue
				}
				symbol := map[portfoliosync.Action]string{
					portfoliosync.ActionCreate:   "+",
					portfoliosync.ActionUpdate:   "~",
					portfoliosync.ActionPull:     "<",
					portfoliosync.ActionConflict: "!",
					portfoliosync.ActionClose:    "-",
					portfoliosync.ActionBlocked:  "!",
				}[change.Action]
				fmt.Printf("%s %-6s %-5s %s", symbol, change.Action, change.Kind, change.Title)
				if len(change.Fields) > 0 {
					fmt.Printf(" [%s]", strings.Join(change.Fields, ", "))
				}
				fmt.Println()
				if change.Action == portfoliosync.ActionBlocked {
					fmt.Printf("  Why: %s\n  How to fix: %s\n", change.BlockedReason, change.BlockedHint)
				}
			}
			milestoneHasChanges := false
			for _, change := range milestoneChanges {
				if change.Action != portfoliosync.ActionNoop {
					milestoneHasChanges = true
					break
				}
			}
			if !plan.HasChanges() && !milestoneHasChanges && len(collectionPlan.Changes) == 0 {
				fmt.Println("No changes")
			}
			return nil
		},
	}
	planCmd.Flags().BoolVar(&offlinePlan, "offline", false, "do not contact GitLab; compare only local files with the last snapshot")
	planCmd.Flags().BoolVar(&fullPlan, "full", false, "verify every linked item, milestone, and tracked collection")
	c.AddCommand(planCmd)

	var forceApply bool
	var conflictPolicy string
	var syncSource string
	var applyIDs []string
	var detachParents []string
	var detachMilestones []string
	var replaceParents []string
	var replaceMilestones []string
	var noProgress bool
	applyCmd := &cobra.Command{
		Use:   "apply",
		Short: "Apply the local synchronization plan to GitLab",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, repo, cfg, err := app()
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			items, err := allItems(svc)
			if err != nil {
				return err
			}
			policy := portfoliosync.ConflictPolicy(strings.ToLower(strings.TrimSpace(conflictPolicy)))
			switch policy {
			case portfoliosync.ConflictFail, portfoliosync.ConflictLocal, portfoliosync.ConflictRemote:
			default:
				return fmt.Errorf("invalid --conflict value %q: expected fail, local, or remote", conflictPolicy)
			}
			source := portfoliosync.SyncSource(strings.ToLower(strings.TrimSpace(syncSource)))
			if source == "" {
				source = portfoliosync.SourceAuto
			}
			switch source {
			case portfoliosync.SourceAuto, portfoliosync.SourceLocal, portfoliosync.SourceGitLab:
			default:
				return fmt.Errorf("invalid --source value %q: expected auto, local, or gitlab", syncSource)
			}
			if forceApply {
				if source != portfoliosync.SourceAuto && source != portfoliosync.SourceLocal {
					return fmt.Errorf("--force cannot be combined with --source=%s; use --source=local instead", source)
				}
				source = portfoliosync.SourceLocal
			}
			projectRepo := markdown.NewProjectRepository(cfg)
			milestoneRepo := markdown.NewMilestoneRepository(cfg)
			store := portfoliosync.NewStore(cfg.Storage.Root)
			var collectionPlan portfoliosync.CollectionPlan
			var collectionResult portfolioimport.CollectionApplyResult
			if len(applyIDs) == 0 {
				projects, err := projectRepo.List()
				if err != nil {
					return err
				}
				milestones, err := milestoneRepo.List()
				if err != nil {
					return err
				}
				collectionPlan, err = portfoliosync.RemoteCollectionPlan(cmd.Context(), cfg, remoteName, items, projects, milestones, store)
				if err != nil {
					return fmt.Errorf("collection plan: %w", err)
				}
				collectionResult, err = portfolioimport.ApplyCollectionImports(cmd.Context(), cfg, remoteName, repo, projectRepo, milestoneRepo, collectionPlan, nil)
				if err != nil {
					return err
				}
				items, err = allItems(svc)
				if err != nil {
					return err
				}
			}
			if source == portfoliosync.SourceGitLab {
				if _, err := portfolioimport.RefreshMappedWorkItems(cmd.Context(), cfg, remoteName, repo, projectRepo, milestoneRepo, applyIDs); err != nil {
					return fmt.Errorf("prepare forced GitLab source: %w", err)
				}
				items, err = allItems(svc)
				if err != nil {
					return err
				}
			}
			dependencyResolutions := map[string]portfoliosync.DependencyResolution{}
			for _, id := range detachParents {
				resolution := dependencyResolutions[id]
				resolution.Parent = &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyDetach}
				dependencyResolutions[id] = resolution
			}
			for _, id := range detachMilestones {
				resolution := dependencyResolutions[id]
				resolution.Milestone = &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyDetach}
				dependencyResolutions[id] = resolution
			}
			for _, value := range replaceParents {
				id, replacement, ok := strings.Cut(value, "=")
				if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(replacement) == "" {
					return fmt.Errorf("invalid --replace-parent %q: expected ITEM=LOCAL_PARENT", value)
				}
				resolution := dependencyResolutions[strings.TrimSpace(id)]
				resolution.Parent = &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyReplace, Replacement: strings.TrimSpace(replacement)}
				dependencyResolutions[strings.TrimSpace(id)] = resolution
			}
			for _, value := range replaceMilestones {
				id, replacement, ok := strings.Cut(value, "=")
				if !ok || strings.TrimSpace(id) == "" || strings.TrimSpace(replacement) == "" {
					return fmt.Errorf("invalid --replace-milestone %q: expected ITEM=LOCAL_MILESTONE", value)
				}
				resolution := dependencyResolutions[strings.TrimSpace(id)]
				resolution.Milestone = &portfoliosync.DependencyChoice{Action: portfoliosync.DependencyReplace, Replacement: strings.TrimSpace(replacement)}
				dependencyResolutions[strings.TrimSpace(id)] = resolution
			}
			sourceOverrides := map[string]portfoliosync.SyncSource{}
			for id := range dependencyResolutions {
				sourceOverrides[id] = portfoliosync.SourceLocal
			}
			var progress portfoliosync.ProgressFunc
			var renderer *syncProgressRenderer
			if !noProgress {
				renderer = newSyncProgressRenderer(cmd.ErrOrStderr())
				progress = renderer.Update
				defer renderer.Finish()
			}
			applier := portfoliosync.NewApplier(cfg, repo, projectRepo, store)
			result, err := applier.Apply(cmd.Context(), remoteName, items, portfoliosync.ApplyOptions{ConflictPolicy: policy, Source: source, SourceOverrides: sourceOverrides, DependencyResolutions: dependencyResolutions, ItemIDs: applyIDs, DebugGraphQL: debugGraphQL, DebugOut: cmd.ErrOrStderr(), Progress: progress})
			if err != nil {
				// Report what was synchronized before the run stopped.
				if result.Created+result.Updated+result.Pulled+result.Closed+result.Failed+result.Blocked > 0 {
					fmt.Fprintf(cmd.OutOrStdout(), "Sync to %s stopped before completion.\n", remoteName)
					printApplyResult(cmd.OutOrStdout(), result)
				}
				return err
			}
			if len(applyIDs) == 0 {
				result.ImportedMembers, result.MissingRemoteMembers = collectionResult.ImportedMembers, collectionResult.MissingRemoteMembers
				if err := store.RecordCollectionPlan(remoteName, collectionPlan); err != nil {
					return fmt.Errorf("record collection baselines: %w", err)
				}
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Applied sync to %s\n", remoteName)
			printApplyResult(cmd.OutOrStdout(), result)
			if result.Failed > 0 {
				return fmt.Errorf("sync completed with %d failed item(s); see FAILED above", result.Failed)
			}
			return nil
		},
	}
	applyCmd.Flags().StringVar(&conflictPolicy, "conflict", "fail", "conflict policy: fail, local (local wins), or remote (GitLab wins and is pulled locally)")
	applyCmd.Flags().StringVar(&syncSource, "source", "auto", "force reconciliation source: auto, local, or gitlab")
	applyCmd.Flags().BoolVar(&forceApply, "force", false, "deprecated alias for --source=local")
	applyCmd.Flags().StringSliceVar(&applyIDs, "id", nil, "apply only the selected local work item or milestone ID (repeatable)")
	applyCmd.Flags().StringSliceVar(&detachParents, "detach-parent", nil, "remove the stale parent from the selected local item ID (repeatable)")
	applyCmd.Flags().StringSliceVar(&detachMilestones, "detach-milestone", nil, "remove the stale milestone from the selected local item ID (repeatable)")
	applyCmd.Flags().StringSliceVar(&replaceParents, "replace-parent", nil, "replace a parent using ITEM=LOCAL_PARENT (repeatable)")
	applyCmd.Flags().StringSliceVar(&replaceMilestones, "replace-milestone", nil, "replace a milestone using ITEM=LOCAL_MILESTONE (repeatable)")
	applyCmd.Flags().BoolVar(&noProgress, "no-progress", false, "disable synchronization progress output")
	c.AddCommand(applyCmd)

	c.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show local synchronization state",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			items, err := allItems(svc)
			if err != nil {
				return err
			}
			store := portfoliosync.NewStore(cfg.Storage.Root)
			snapshot, err := store.Load(remoteName)
			if err != nil {
				return err
			}
			linked := 0
			for _, item := range items {
				if _, ok := item.Remotes[remoteName]; ok {
					linked++
				}
			}
			fmt.Printf("Remote: %s\n", remoteName)
			milestones, _ := markdown.NewMilestoneRepository(cfg).List()
			fmt.Printf("Local items: %d\n", len(items)+len(milestones))
			for _, m := range milestones {
				if _, ok := m.Remotes[remoteName]; ok {
					linked++
				}
			}
			fmt.Printf("Linked items: %d\n", linked)
			fmt.Printf("Unlinked items: %d\n", len(items)+len(milestones)-linked)
			fmt.Printf("Snapshot items: %d\n", len(snapshot.Items))
			if snapshot.RefreshedAt.IsZero() {
				fmt.Println("Last snapshot: never")
			} else {
				fmt.Printf("Last snapshot: %s\n", snapshot.RefreshedAt.Format(time.RFC3339))
			}
			fmt.Println("Network: not checked")
			return nil
		},
	})

	c.AddCommand(&cobra.Command{
		Use:   "snapshot",
		Short: "Record linked local items and GitLab timestamps as the synchronization baseline",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, cfg, err := app()
			if err != nil {
				return err
			}
			remoteName, err := selectRemote(cfg, remote)
			if err != nil {
				return err
			}
			items, err := allItems(svc)
			if err != nil {
				return err
			}
			milestones, err := markdown.NewMilestoneRepository(cfg).List()
			if err != nil {
				return err
			}
			snapshot, err := portfoliosync.RemoteSnapshotWithMilestones(cmd.Context(), cfg, remoteName, items, milestones)
			if err != nil {
				return err
			}
			if err := portfoliosync.NewStore(cfg.Storage.Root).Save(snapshot); err != nil {
				return err
			}
			fmt.Printf("Saved snapshot for %s with %d linked items\n", remoteName, len(snapshot.Items))
			return nil
		},
	})
	return c
}

func allItems(svc *service.Service) ([]*domain.WorkItem, error) {
	var all []*domain.WorkItem
	for _, kind := range []domain.Kind{domain.KindEpic, domain.KindIssue} {
		items, err := svc.List(kind)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
	}
	return all, nil
}

func selectRemote(cfg config.Config, requested string) (string, error) {
	if requested != "" {
		if _, ok := cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if len(cfg.Remotes) == 0 {
		return "", fmt.Errorf("no remote configured in portfolio.yaml")
	}
	if len(cfg.Remotes) > 1 {
		return "", fmt.Errorf("multiple remotes configured; select one with --remote")
	}
	for name := range cfg.Remotes {
		return name, nil
	}
	return "", fmt.Errorf("no remote configured in portfolio.yaml")
}

func newTUICmd() *cobra.Command {
	var remote string
	var theme string
	var markdownMode string
	var logFile string
	var debug bool
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "Explore and synchronize the portfolio interactively",
		RunE: func(cmd *cobra.Command, args []string) error {
			switch theme {
			case "dark", "light":
			default:
				return fmt.Errorf("invalid TUI theme %q: expected dark or light", theme)
			}
			switch markdownMode {
			case "glamour", "plain":
			default:
				return fmt.Errorf("invalid TUI markdown mode %q: expected glamour or plain", markdownMode)
			}
			return portfoliotui.Run(portfoliotui.Options{
				ConfigPath: configPath,
				Remote:     remote,
				Theme:      theme,
				Markdown:   markdownMode,
				LogFile:    logFile,
				Debug:      debug,
			})
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "remote name used by the sync view")
	cmd.Flags().StringVar(&theme, "theme", "dark", "TUI theme: dark or light")
	cmd.Flags().StringVar(&markdownMode, "markdown", "glamour", "Markdown renderer for descriptions: glamour or plain")
	cmd.Flags().StringVar(&logFile, "log-file", ".portfolio/tui.log", "TUI operation log file")
	cmd.Flags().BoolVar(&debug, "debug", false, "enable detailed TUI and GitLab request/response logging")
	return cmd
}

func newServerCmd() *cobra.Command {
	var listen string
	var remote string
	var openBrowser bool
	var noUI bool
	var debug bool
	var tokenEnv string
	var pollInterval time.Duration

	cmd := &cobra.Command{
		Use:   "server",
		Short: "Serve the local portfolio over HTTP with a live graph UI",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}

			srv, err := portfolioserver.New(cfg, portfolioserver.Options{
				Listen:       listen,
				Remote:       remote,
				Open:         openBrowser,
				NoUI:         noUI,
				Debug:        debug,
				TokenEnv:     tokenEnv,
				PollInterval: pollInterval,
			})
			if err != nil {
				return err
			}

			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return srv.Run(ctx)
		},
	}
	cmd.Flags().StringVar(&listen, "listen", "127.0.0.1:8080", "HTTP listen address")
	cmd.Flags().StringVar(&remote, "remote", "", "GitLab remote used for remote links")
	cmd.Flags().BoolVar(&openBrowser, "open", false, "open the embedded web UI in the default browser")
	cmd.Flags().BoolVar(&noUI, "no-ui", false, "serve only the HTTP API")
	cmd.Flags().BoolVar(&debug, "debug", false, "log HTTP requests")
	cmd.Flags().StringVar(&tokenEnv, "token-env", "", "environment variable containing a bearer token (required for non-loopback listen addresses)")
	cmd.Flags().DurationVar(&pollInterval, "poll-interval", 750*time.Millisecond, "filesystem change detection interval")
	return cmd
}

func newInitCmd() *cobra.Command {
	return &cobra.Command{Use: "init", RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := os.Stat(configPath); err == nil {
			return fmt.Errorf("%s already exists", configPath)
		}
		content := `version: 1
storage:
  root: .
  issues_dir: portfolio/issues
  epics_dir: portfolio/epics
  projects_dir: portfolio/projects
  milestones_dir: portfolio/milestones
templates:
  issues_dir: templates/issues
  epics_dir: templates/epics
  issue_default: feature
  epic_default: product
remotes:
  gitlab-main:
    type: gitlab
    url: https://gitlab.example.com
    token_env: GITLAB_TOKEN
    group_path: portfolio/roadmap
`
		if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
			return err
		}
		for _, d := range []string{"portfolio/issues", "portfolio/epics", "portfolio/projects", "portfolio/milestones", ".portfolio"} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
		}
		if err := template.WriteDefaults("templates"); err != nil {
			return err
		}
		fmt.Printf("Initialized portfolio in %s\n", configPath)
		return nil
	}}
}

func newMilestoneCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "milestone", Short: "Manage global portfolio milestones"}
	cmd.AddCommand(newMilestoneCreateCmd(), newMilestoneListCmd(), newMilestoneShowCmd(), newMilestoneEditCmd(), newMilestoneRenameCmd(), newMilestoneStateCmd("close"), newMilestoneStateCmd("reopen"), newMilestoneDeleteCmd(), newMilestoneRefreshCmd(), newMilestoneReleaseNotesCmd())
	return cmd
}

func milestoneRepository() (*markdown.MilestoneRepository, config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, cfg, err
	}
	return markdown.NewMilestoneRepository(cfg), cfg, nil
}

func newMilestoneCreateCmd() *cobra.Command {
	var title, startDate, dueDate, description string
	var edit bool
	cmd := &cobra.Command{Use: "create", Short: "Create a global milestone", RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(title) == "" {
			return fmt.Errorf("--title is required")
		}
		if startDate != "" {
			if _, err := time.Parse("2006-01-02", startDate); err != nil {
				return fmt.Errorf("invalid --start-date: %w", err)
			}
		}
		if dueDate != "" {
			if _, err := time.Parse("2006-01-02", dueDate); err != nil {
				return fmt.Errorf("invalid --due-date: %w", err)
			}
		}
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		slug := service.Slug(title)
		if _, err := repo.Find(slug); err == nil {
			return fmt.Errorf("milestone %q already exists", slug)
		}
		now := time.Now().UTC()
		m := &domain.Milestone{ID: service.NewMilestoneID(), Slug: slug, Title: title, State: "active", StartDate: startDate, DueDate: dueDate, Description: description, CreatedAt: now, UpdatedAt: now}
		if err := repo.Save(m); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Created milestone %s\nID: %s\nFile: %s\n", m.Title, m.ID, m.Path)
		if edit {
			return openEditor(m.Path)
		}
		return nil
	}}
	cmd.Flags().StringVar(&title, "title", "", "milestone title")
	cmd.Flags().StringVar(&startDate, "start-date", "", "start date YYYY-MM-DD")
	cmd.Flags().StringVar(&dueDate, "due-date", "", "due date YYYY-MM-DD")
	cmd.Flags().StringVar(&description, "description", "", "description")
	cmd.Flags().BoolVarP(&edit, "edit", "e", false, "open the Markdown file in $VISUAL or $EDITOR")
	return cmd
}
func newMilestoneListCmd() *cobra.Command {
	return &cobra.Command{Use: "list", RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		ms, err := repo.List()
		if err != nil {
			return err
		}
		for _, m := range ms {
			fmt.Fprintf(cmd.OutOrStdout(), "%-22s %-8s %-12s %-12s %s\n", m.Slug, m.State, m.StartDate, m.DueDate, m.Title)
		}
		return nil
	}}
}
func newMilestoneShowCmd() *cobra.Command {
	return &cobra.Command{Use: "show <id|slug|title>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		m, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		b, err := yaml.Marshal(m)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.OutOrStdout(), string(b))
		if m.Description != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "\n%s\n", m.Description)
		}
		return nil
	}}
}
func newMilestoneEditCmd() *cobra.Command {
	return &cobra.Command{Use: "edit <id|slug|title>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		m, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		return openEditor(m.Path)
	}}
}
func newMilestoneRenameCmd() *cobra.Command {
	return &cobra.Command{Use: "rename <id|slug|title> <new-title>", Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		m, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		oldPath, oldTitle := m.Path, m.Title
		m.Title = strings.TrimSpace(args[1])
		m.Slug = service.Slug(m.Title)
		m.UpdatedAt = time.Now().UTC()
		if err := repo.Rename(m, oldPath); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Renamed milestone %q to %q\nID: %s\n", oldTitle, m.Title, m.ID)
		return nil
	}}
}
func newMilestoneStateCmd(action string) *cobra.Command {
	return &cobra.Command{Use: action + " <id|slug|title>", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		repo, _, err := milestoneRepository()
		if err != nil {
			return err
		}
		m, err := repo.Find(args[0])
		if err != nil {
			return err
		}
		if action == "close" {
			m.State = "closed"
		} else {
			m.State = "active"
		}
		m.UpdatedAt = time.Now().UTC()
		if err := repo.Save(m); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s milestone %s\n", capitalize(action), m.Title)
		return nil
	}}
}

// printApplyResult prints sync counts followed by each blocked and failed
// item with the reason and a hint to fix it.
func printApplyResult(w io.Writer, result portfoliosync.ApplyResult) {
	fmt.Fprintf(w, "Created: %d\nUpdated: %d\nPulled: %d\nClosed: %d\nUnchanged: %d\nBlocked: %d\nFailed: %d\nImported members: %d\nMissing remote members: %d\n",
		result.Created, result.Updated, result.Pulled, result.Closed, result.Skipped, result.Blocked, result.Failed, result.ImportedMembers, result.MissingRemoteMembers)
	for _, blocked := range result.BlockedItems {
		fmt.Fprintf(w, "\nBLOCKED %s %s · %s\n  Why: %s\n", blocked.Kind, blocked.ID, blocked.Title, blocked.Reason)
		if blocked.Hint != "" {
			fmt.Fprintf(w, "  How to fix: %s\n", blocked.Hint)
		}
	}
	for _, failed := range result.FailedItems {
		retry := ""
		if failed.Retryable {
			retry = " (temporary: sync again)"
		}
		fmt.Fprintf(w, "\nFAILED %s %s %s · %s%s\n  Error: %s\n", failed.Action, failed.Kind, failed.ID, failed.Title, retry, failed.Error)
		if failed.Hint != "" {
			fmt.Fprintf(w, "  How to fix: %s\n", failed.Hint)
		}
	}
}

func newMilestoneDeleteCmd() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "delete <id|slug|title>",
		Short: "Move a local milestone to the trash; GitLab is not changed",
		Long: fmt.Sprintf("Move a local milestone file to %s and forget its sync state. The GitLab milestone, if any, is kept. "+
			"A milestone used by work items is refused unless --force, which removes it from those items first.", service.TrashDir),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
			if err != nil {
				return err
			}
			impact, err := svc.MilestoneDeletionImpact(args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if len(impact.Items) > 0 && !force {
				for _, item := range impact.Items {
					fmt.Fprintf(out, "  %s %s uses this milestone\n", item.Kind, item.ID)
				}
				return fmt.Errorf("milestone %s is used by %d work item(s); use --force to remove it from them and delete it", impact.Milestone.ID, len(impact.Items))
			}
			result, err := svc.DeleteMilestoneAndDetach(args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "Deleted milestone %s (%s); file moved to %s\n", result.Milestone.ID, result.Milestone.Title, result.TrashPath)
			if n := len(result.Items); n > 0 {
				fmt.Fprintf(out, "Removed the milestone from %d work item(s)\n", n)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "remove the milestone from the work items that use it, then delete it")
	return cmd
}

func newDoctorCmd() *cobra.Command {
	var remote string
	var full bool
	var graphqlOnly bool
	var jsonOutput bool
	var debug bool

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Validate local configuration and GitLab compatibility",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			report := doctor.Run(cmd.Context(), cfg, doctor.Options{
				Remote:   remote,
				Full:     full,
				GraphQL:  graphqlOnly,
				Debug:    debug,
				DebugOut: cmd.ErrOrStderr(),
			})
			if jsonOutput {
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(report); err != nil {
					return err
				}
			} else {
				printDoctorReport(cmd, report)
			}
			if !report.Healthy {
				return doctorExitError{}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&remote, "remote", "", "GitLab remote to diagnose")
	cmd.Flags().BoolVar(&full, "full", false, "run safe read-only runtime probes in addition to schema checks")
	cmd.Flags().BoolVar(&graphqlOnly, "graphql", false, "run only GitLab/GraphQL compatibility checks")
	cmd.Flags().BoolVar(&jsonOutput, "json", false, "emit a machine-readable JSON report")
	cmd.Flags().BoolVar(&debug, "debug", false, "print GitLab GraphQL requests and responses to stderr")
	return cmd
}

type doctorExitError struct{}

func (doctorExitError) Error() string { return "doctor found blocking errors" }

func printDoctorReport(cmd *cobra.Command, report doctor.Report) {
	out := cmd.OutOrStdout()
	fmt.Fprintln(out, "Portfolio Doctor")
	fmt.Fprintln(out, strings.Repeat("─", 64))
	lastGroup := ""
	for _, check := range report.Checks {
		if check.Group != lastGroup {
			if lastGroup != "" {
				fmt.Fprintln(out)
			}
			fmt.Fprintln(out, check.Group)
			lastGroup = check.Group
		}
		mark := "✓"
		if check.Status == "warning" {
			mark = "!"
		}
		if check.Status == "error" {
			mark = "✗"
		}
		fmt.Fprintf(out, "  %s %-34s", mark, check.ID)
		if check.Message != "" {
			fmt.Fprintf(out, " %s", check.Message)
		}
		if len(check.Details) > 0 {
			if field, ok := check.Details["field"]; ok {
				fmt.Fprintf(out, " (%v)", field)
			}
			if field, ok := check.Details["input_field"]; ok {
				fmt.Fprintf(out, " (%v)", field)
			}
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out)
	if report.Healthy {
		fmt.Fprintln(out, "Result: HEALTHY")
	} else {
		fmt.Fprintln(out, "Result: UNHEALTHY")
	}
}
