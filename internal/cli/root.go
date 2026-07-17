package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	"github.com/example/portfolio-cli/internal/portfolio"
	rendermarkdown "github.com/example/portfolio-cli/internal/render/markdown"
	portfoliosearch "github.com/example/portfolio-cli/internal/search"
	"github.com/example/portfolio-cli/internal/service"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
	"github.com/example/portfolio-cli/internal/template"
	"github.com/spf13/cobra"
)

var configPath string

func Execute() error { return newRoot().Execute() }
func app() (*service.Service, *markdown.Repository, config.Config, error) {
	cfg, err := config.Load(configPath)
	if err != nil {
		return nil, nil, cfg, err
	}
	repo := markdown.New(cfg)
	return service.New(repo, template.New(cfg)), repo, cfg, nil
}
func newRoot() *cobra.Command {
	root := &cobra.Command{Use: "portfolio", Short: "Offline-first Markdown portfolio manager"}
	root.PersistentFlags().StringVar(&configPath, "config", "portfolio.yaml", "configuration file")
	root.AddCommand(newKindCmd(domain.KindIssue), newKindCmd(domain.KindEpic), newRenderCmd(), newSearchCmd(), newStatusCmd(), newValidateCmd(), newSyncCmd(), newInitCmd())
	return root
}
func newKindCmd(kind domain.Kind) *cobra.Command {
	cmd := &cobra.Command{Use: string(kind), Short: "Manage " + string(kind) + "s locally"}
	cmd.AddCommand(newCreateCmd(kind), newListCmd(kind), newCloseCmd(kind), newShowCmd(kind), newEditCmd(kind))
	if kind == domain.KindEpic {
		cmd.AddCommand(newEpicIssuesCmd())
	}
	return cmd
}
func newCreateCmd(kind domain.Kind) *cobra.Command {
	var title, project, group, parent, tmpl, desc string
	var labels []string
	var edit bool
	c := &cobra.Command{Use: "create", RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, _, err := app()
		if err != nil {
			return err
		}
		if title == "" {
			return fmt.Errorf("--title is required")
		}
		item, err := svc.Create(service.CreateInput{Kind: kind, Title: title, Project: project, Group: group, Parent: parent, Template: tmpl, Description: desc, Labels: labels})
		if err != nil {
			return err
		}
		fmt.Printf("Created %s %s\nID: %s\nTemplate: %s\nFile: %s\nRemote: not synchronized\n", kind, item.Title, item.ID, item.Template, item.Path)
		if edit {
			return openEditor(item.Path)
		}
		return nil
	}}
	c.Flags().StringVar(&title, "title", "", "title")
	c.Flags().StringVar(&project, "project", "", "project path")
	c.Flags().StringVar(&group, "group", "", "group path")
	c.Flags().StringVar(&parent, "parent", "", "local parent ID or slug")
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
		fmt.Printf("ID: %s\nTitle: %s\nState: %s\nPath: %s\n\n%s\n", i.ID, i.Title, i.State, i.Path, i.Description)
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

func newRenderCmd() *cobra.Command {
	var output, title string
	var includeClosed bool
	cmd := &cobra.Command{
		Use:   "render",
		Short: "Render the portfolio hierarchy as friendly Markdown",
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, _, _, err := app()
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
			content, err := rendermarkdown.New(rendermarkdown.Options{Title: title}).Render(tree)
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
				if err := index.Rebuild(cmd.Context(), items); err != nil {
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
			if err := index.Rebuild(context.Background(), items); err != nil {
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
		svc, _, _, err := app()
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
		fmt.Printf("Epics: %d\nIssues: %d\nNot synchronized: %d\nNetwork: not checked\n", len(epics), len(issues), pending)
		return nil
	}}
}
func newValidateCmd() *cobra.Command {
	return &cobra.Command{Use: "validate", RunE: func(cmd *cobra.Command, args []string) error {
		svc, _, _, err := app()
		if err != nil {
			return err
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
			}
		}
		fmt.Println("Portfolio is valid")
		return nil
	}}
}
func newSyncCmd() *cobra.Command {
	var remote string
	c := &cobra.Command{Use: "sync", Short: "Plan and inspect remote synchronization"}
	c.PersistentFlags().StringVar(&remote, "remote", "", "remote name from portfolio.yaml")

	c.AddCommand(&cobra.Command{
		Use:   "plan",
		Short: "Build an offline plan from local items and the last remote snapshot",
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
			planner := portfoliosync.NewPlanner(portfoliosync.NewStore(cfg.Storage.Root))
			plan, err := planner.Plan(remoteName, items)
			if err != nil {
				return err
			}
			fmt.Printf("OFFLINE PLAN for %s\n", remoteName)
			if plan.BaseTime == nil {
				fmt.Println("Base snapshot: none")
			} else {
				fmt.Printf("Base snapshot: %s\n", plan.BaseTime.Format(time.RFC3339))
			}
			for _, change := range plan.Changes {
				if change.Action == portfoliosync.ActionNoop {
					continue
				}
				symbol := map[portfoliosync.Action]string{
					portfoliosync.ActionCreate: "+",
					portfoliosync.ActionUpdate: "~",
					portfoliosync.ActionClose:  "-",
				}[change.Action]
				fmt.Printf("%s %-6s %-5s %s", symbol, change.Action, change.Kind, change.Title)
				if len(change.Fields) > 0 {
					fmt.Printf(" [%s]", strings.Join(change.Fields, ", "))
				}
				fmt.Println()
			}
			if !plan.HasChanges() {
				fmt.Println("No changes")
			}
			return nil
		},
	})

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
			fmt.Printf("Local items: %d\n", len(items))
			fmt.Printf("Linked items: %d\n", linked)
			fmt.Printf("Unlinked items: %d\n", len(items)-linked)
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
		Short: "Record linked local items as the synchronization baseline",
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
			snapshot := portfoliosync.SnapshotFromItems(remoteName, items)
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
`
		if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
			return err
		}
		for _, d := range []string{"portfolio/issues", "portfolio/epics", "templates/issues", "templates/epics", ".portfolio"} {
			_ = os.MkdirAll(d, 0o755)
		}
		fmt.Printf("Initialized portfolio in %s\n", configPath)
		return nil
	}}
}
