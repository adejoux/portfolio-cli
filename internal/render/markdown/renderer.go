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
	Full        bool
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
		r.renderEpic(&out, root, 2)
	}
	return out.Bytes(), nil
}

func (r *Renderer) renderEpic(out *bytes.Buffer, node *portfolio.EpicNode, level int) {
	epic := node.Epic
	fmt.Fprintf(out, "%s %s %s\n\n", strings.Repeat("#", level), stateIcon(epic.State), escape(epic.Title))
	if r.opts.Full {
		writeFullItem(out, epic)
	} else {
		writeMetadata(out, epic)
	}

	if len(node.Issues) > 0 {
		fmt.Fprintf(out, "**Issues (%d)**\n\n", len(node.Issues))
		if r.opts.Full {
			for _, issue := range node.Issues {
				renderFullIssue(out, issue, min(level+1, 6))
			}
		} else {
			out.WriteString("| Status | Issue | Assignees | Labels |\n|:---:|---|---|---|\n")
			for _, issue := range node.Issues {
				fmt.Fprintf(out, "| %s | %s | %s | %s |\n",
					stateIcon(issue.State), itemLink(issue), joinOrDash(issue.Assignees), joinOrDash(issue.Labels))
			}
			out.WriteByte('\n')
		}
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
			r.renderEpic(out, child, min(level+1, 6))
		}
	}
}

func renderFullIssue(out *bytes.Buffer, item *domain.WorkItem, level int) {
	fmt.Fprintf(out, "%s %s %s\n\n", strings.Repeat("#", level), stateIcon(item.State), itemLink(item))
	writeFullItem(out, item)
}

func writeMetadata(out *bytes.Buffer, item *domain.WorkItem) {
	fields := make([]string, 0, 4)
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

func writeFullItem(out *bytes.Buffer, item *domain.WorkItem) {
	out.WriteString("| Field | Value |\n|---|---|\n")
	writeRow(out, "Type", string(item.Kind))
	writeRow(out, "State", valueOrDash(item.State))
	writeRow(out, "ID", valueOrDash(item.ID))
	writeRow(out, "Slug", valueOrDash(item.Slug))
	writeRow(out, "Project", valueOrDash(item.Project))
	writeRow(out, "Parent", valueOrDash(item.Parent))
	writeRow(out, "Template", valueOrDash(item.Template))
	writeRow(out, "Labels", joinOrDash(item.Labels))
	writeRow(out, "Assignees", joinOrDash(item.Assignees))
	writeRow(out, "Depends on", joinOrDash(item.DependsOn))
	if !item.CreatedAt.IsZero() {
		writeRow(out, "Created", item.CreatedAt.Format(time.RFC3339))
	}
	if !item.UpdatedAt.IsZero() {
		writeRow(out, "Updated", item.UpdatedAt.Format(time.RFC3339))
	}
	if item.Path != "" {
		writeRow(out, "Local file", fmt.Sprintf("[%s](%s)", escape(filepath.Base(item.Path)), filepath.ToSlash(item.Path)))
	}
	if len(item.Remotes) > 0 {
		for _, name := range sortedMapKeys(item.Remotes) {
			ref := item.Remotes[name]
			value := firstNonEmpty(ref.URL, ref.Reference, ref.ID, "—")
			if ref.URL != "" {
				value = fmt.Sprintf("[%s](%s)", escape(firstNonEmpty(ref.Reference, ref.ID, name)), ref.URL)
			}
			writeRow(out, "Remote "+name, value)
		}
	}
	out.WriteByte('\n')

	description := strings.TrimSpace(item.Description)
	if description != "" {
		out.WriteString("**Description**\n\n")
		out.WriteString(description)
		out.WriteString("\n\n")
	}
}

func writeRow(out *bytes.Buffer, field, value string) {
	fmt.Fprintf(out, "| %s | %s |\n", escape(field), tableValue(value))
}

func tableValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "—"
	}
	value = strings.ReplaceAll(value, "\n", "<br>")
	return strings.ReplaceAll(value, "|", "\\|")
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
func sortedMapKeys(values map[string]domain.RemoteRef) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return value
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
