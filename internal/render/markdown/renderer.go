package markdown

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/portfolio"
)

type Options struct {
	Title       string
	GeneratedAt time.Time
}

type Renderer struct{ opts Options }

func New(opts Options) *Renderer {
	if strings.TrimSpace(opts.Title) == "" {
		opts.Title = "Portfolio"
	}
	if opts.GeneratedAt.IsZero() {
		opts.GeneratedAt = time.Now()
	}
	return &Renderer{opts: opts}
}

func (r *Renderer) Render(tree *portfolio.Tree) ([]byte, error) {
	if tree == nil {
		return nil, fmt.Errorf("portfolio tree is nil")
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "# %s\n\n", escape(r.opts.Title))
	fmt.Fprintf(&out, "_Generated on %s_\n\n", r.opts.GeneratedAt.Format("2006-01-02 15:04 MST"))
	fmt.Fprintf(&out, "| Metric | Count |\n|---|---:|\n")
	fmt.Fprintf(&out, "| Open epics | %d |\n", tree.TotalEpics)
	fmt.Fprintf(&out, "| Open issues | %d |\n\n", tree.TotalIssues)

	if len(tree.Roots) == 0 {
		out.WriteString("_No open epics._\n")
		return out.Bytes(), nil
	}
	for _, root := range tree.Roots {
		renderEpic(&out, root, 2)
	}
	return out.Bytes(), nil
}

func renderEpic(out *bytes.Buffer, node *portfolio.EpicNode, level int) {
	epic := node.Epic
	fmt.Fprintf(out, "%s %s %s\n\n", strings.Repeat("#", level), stateIcon(epic.State), escape(epic.Title))
	writeMetadata(out, epic)

	if len(node.Issues) > 0 {
		fmt.Fprintf(out, "**Issues (%d)**\n\n", len(node.Issues))
		out.WriteString("| Status | Issue | Assignees | Labels |\n|:---:|---|---|---|\n")
		for _, issue := range node.Issues {
			fmt.Fprintf(out, "| %s | %s | %s | %s |\n",
				stateIcon(issue.State), itemLink(issue), joinOrDash(issue.Assignees), joinOrDash(issue.Labels))
		}
		out.WriteByte('\n')
	}

	if len(node.Children) > 0 {
		fmt.Fprintf(out, "**Child epics (%d)**\n\n", len(node.Children))
		for _, child := range node.Children {
			fmt.Fprintf(out, "- %s %s", stateIcon(child.Epic.State), itemLink(child.Epic))
			count := recursiveIssueCount(child)
			if count > 0 {
				fmt.Fprintf(out, " — %d issue", count)
				if count != 1 {
					out.WriteByte('s')
				}
			}
			out.WriteByte('\n')
		}
		out.WriteByte('\n')
		for _, child := range node.Children {
			renderEpic(out, child, min(level+1, 6))
		}
	}
}

func writeMetadata(out *bytes.Buffer, item *domain.WorkItem) {
	fields := make([]string, 0, 4)
	if item.Group != "" {
		fields = append(fields, "**Group:** "+escape(item.Group))
	}
	if item.Project != "" {
		fields = append(fields, "**Project:** "+escape(item.Project))
	}
	if len(item.Labels) > 0 {
		fields = append(fields, "**Labels:** "+strings.Join(sorted(item.Labels), ", "))
	}
	if len(item.Assignees) > 0 {
		fields = append(fields, "**Assignees:** "+strings.Join(sorted(item.Assignees), ", "))
	}
	if len(fields) > 0 {
		out.WriteString(strings.Join(fields, " · "))
		out.WriteString("\n\n")
	}
}

func itemLink(item *domain.WorkItem) string {
	title := escape(item.Title)
	if item.Path == "" {
		return title
	}
	return fmt.Sprintf("[%s](%s)", title, filepath.ToSlash(item.Path))
}

func recursiveIssueCount(node *portfolio.EpicNode) int {
	total := len(node.Issues)
	for _, child := range node.Children {
		total += recursiveIssueCount(child)
	}
	return total
}

func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "—"
	}
	return strings.Join(sorted(values), ", ")
}
func sorted(values []string) []string {
	copied := append([]string(nil), values...)
	sort.Strings(copied)
	for i := range copied {
		copied[i] = escape(copied[i])
	}
	return copied
}
func stateIcon(state string) string {
	if strings.EqualFold(state, "closed") {
		return "✅"
	}
	return "🟢"
}
func escape(s string) string { return strings.ReplaceAll(strings.TrimSpace(s), "|", "\\|") }
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
