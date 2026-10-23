package markdown

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/portfolio"
)

type DescriptionMode string

const (
	DescriptionInline  DescriptionMode = "inline"
	DescriptionDetails DescriptionMode = "details"
	DescriptionCode    DescriptionMode = "code"
)

type Options struct {
	Title           string
	Milestones      []*domain.Milestone
	GeneratedAt     time.Time
	Full            bool
	DescriptionMode DescriptionMode
}

type Renderer struct{ opts Options }

func New(opts Options) *Renderer {
	if strings.TrimSpace(opts.Title) == "" {
		opts.Title = "Portfolio"
	}
	if opts.GeneratedAt.IsZero() {
		opts.GeneratedAt = time.Now()
	}
	if opts.DescriptionMode == "" {
		opts.DescriptionMode = DescriptionInline
	}
	return &Renderer{opts: opts}
}

func (r *Renderer) Render(tree *portfolio.Tree) ([]byte, error) {
	if tree == nil {
		return nil, fmt.Errorf("portfolio tree is nil")
	}
	if !validDescriptionMode(r.opts.DescriptionMode) {
		return nil, fmt.Errorf("invalid description mode %q: expected inline, details, or code", r.opts.DescriptionMode)
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "# %s\n\n", escape(r.opts.Title))
	fmt.Fprintf(&out, "_Generated on %s_\n\n", r.opts.GeneratedAt.Format("2006-01-02 15:04 MST"))
	fmt.Fprintf(&out, "| Metric | Count |\n|---|---:|\n")
	fmt.Fprintf(&out, "| Open epics | %d |\n", tree.TotalEpics)
	fmt.Fprintf(&out, "| Open issues | %d |\n", tree.TotalIssues)
	fmt.Fprintf(&out, "| Milestones | %d |\n\n", len(r.opts.Milestones))

	r.renderMilestones(&out)

	if len(tree.Roots) == 0 {
		out.WriteString("_No open epics._\n")
		return out.Bytes(), nil
	}
	for _, root := range tree.Roots {
		r.renderEpic(&out, root, 2)
	}
	return out.Bytes(), nil
}

func (r *Renderer) renderMilestones(out *bytes.Buffer) {
	if len(r.opts.Milestones) == 0 {
		return
	}
	out.WriteString("## Milestones\n\n")
	for _, m := range r.opts.Milestones {
		if !r.opts.Full {
			fmt.Fprintf(out, "- %s **%s**", stateIcon(m.State), escape(m.Title))
			if m.StartDate != "" || m.DueDate != "" {
				fmt.Fprintf(out, " — %s → %s", valueOrDash(m.StartDate), valueOrDash(m.DueDate))
			}
			out.WriteByte('\n')
			continue
		}
		fmt.Fprintf(out, "### %s %s\n\n", stateIcon(m.State), escape(m.Title))
		out.WriteString("| Field | Value |\n|---|---|\n")
		writeRow(out, "ID", m.ID)
		writeRow(out, "Slug", m.Slug)
		writeRow(out, "State", m.State)
		writeRow(out, "Start", valueOrDash(m.StartDate))
		writeRow(out, "Due", valueOrDash(m.DueDate))
		if m.Path != "" {
			writeRow(out, "Local file", fmt.Sprintf("[%s](%s)", escape(filepath.Base(m.Path)), filepath.ToSlash(m.Path)))
		}
		for _, name := range sortedMapKeys(m.Remotes) {
			ref := m.Remotes[name]
			value := firstNonEmpty(ref.URL, ref.Reference, ref.ID, "—")
			if ref.URL != "" {
				value = fmt.Sprintf("[%s](%s)", escape(firstNonEmpty(ref.Reference, ref.ID, name)), ref.URL)
			}
			writeRow(out, "Remote "+name, value)
		}
		out.WriteByte('\n')
		if d := strings.TrimSpace(m.Description); d != "" {
			out.WriteString("**Description**\n\n")
			r.writeDescription(out, d, 3)
			out.WriteString("\n\n")
		}
	}
	out.WriteByte('\n')
}

func (r *Renderer) renderEpic(out *bytes.Buffer, node *portfolio.EpicNode, level int) {
	epic := node.Epic
	fmt.Fprintf(out, "%s %s %s\n\n", strings.Repeat("#", level), stateIcon(epic.State), escape(epic.Title))
	if r.opts.Full {
		r.writeFullItem(out, epic, level)
	} else {
		writeMetadata(out, epic)
	}

	if len(node.Issues) > 0 {
		fmt.Fprintf(out, "**Issues (%d)**\n\n", len(node.Issues))
		if r.opts.Full {
			for _, issue := range node.Issues {
				r.renderFullIssue(out, issue, min(level+1, 6))
			}
		} else {
			out.WriteString("| Status | Issue | Weight | Assignees | Labels |\n|:---:|---|---:|---|---|\n")
			for _, issue := range node.Issues {
				fmt.Fprintf(out, "| %s | %s | %s | %s | %s |\n",
					stateIcon(issue.State), itemLink(issue), weightOrDash(issue.Weight), joinOrDash(issue.Assignees), joinOrDash(issue.Labels))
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

func (r *Renderer) renderFullIssue(out *bytes.Buffer, item *domain.WorkItem, level int) {
	fmt.Fprintf(out, "%s %s %s\n\n", strings.Repeat("#", level), stateIcon(item.State), itemLink(item))
	r.writeFullItem(out, item, level)
}

func writeMetadata(out *bytes.Buffer, item *domain.WorkItem) {
	fields := make([]string, 0, 5)
	if item.Project != "" {
		fields = append(fields, "**Project:** "+escape(item.Project))
	}
	if item.Milestone != "" {
		fields = append(fields, "**Milestone:** "+escape(item.Milestone))
	}
	if len(item.Labels) > 0 {
		fields = append(fields, "**Labels:** "+strings.Join(sorted(item.Labels), ", "))
	}
	if len(item.Assignees) > 0 {
		fields = append(fields, "**Assignees:** "+strings.Join(sorted(item.Assignees), ", "))
	}
	if item.Weight != nil {
		fields = append(fields, "**Weight:** "+strconv.Itoa(*item.Weight))
	}
	if len(fields) > 0 {
		out.WriteString(strings.Join(fields, " · "))
		out.WriteString("\n\n")
	}
}

func (r *Renderer) writeFullItem(out *bytes.Buffer, item *domain.WorkItem, itemLevel int) {
	out.WriteString("| Field | Value |\n|---|---|\n")
	writeRow(out, "Type", string(item.Kind))
	writeRow(out, "State", valueOrDash(item.State))
	writeRow(out, "ID", valueOrDash(item.ID))
	writeRow(out, "Slug", valueOrDash(item.Slug))
	writeRow(out, "Project", valueOrDash(item.Project))
	writeRow(out, "Parent", valueOrDash(item.Parent))
	writeRow(out, "Milestone", valueOrDash(item.Milestone))
	writeRow(out, "Template", valueOrDash(item.Template))
	writeRow(out, "Labels", joinOrDash(item.Labels))
	writeRow(out, "Assignees", joinOrDash(item.Assignees))
	if item.Weight != nil {
		writeRow(out, "Weight", strconv.Itoa(*item.Weight))
	}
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
		r.writeDescription(out, description, itemLevel)
		out.WriteString("\n\n")
	}
}

func validDescriptionMode(mode DescriptionMode) bool {
	switch mode {
	case DescriptionInline, DescriptionDetails, DescriptionCode:
		return true
	default:
		return false
	}
}

func (r *Renderer) writeDescription(out *bytes.Buffer, description string, itemLevel int) {
	switch r.opts.DescriptionMode {
	case DescriptionDetails:
		out.WriteString("<details open>\n\n<summary>Description</summary>\n\n")
		out.WriteString(description)
		out.WriteString("\n\n</details>")
	case DescriptionCode:
		fence := codeFence(description)
		fmt.Fprintf(out, "%smarkdown\n%s\n%s", fence, description, fence)
	default:
		out.WriteString(rebaseHeadings(description, min(itemLevel+1, 6)))
	}
}

func rebaseHeadings(markdown string, targetLevel int) string {
	lines := strings.Split(markdown, "\n")
	minimum := 7
	inFence := false
	fenceChar := byte(0)
	fenceLength := 0

	for _, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if char, length, ok := fenceMarker(trimmed); ok {
			if !inFence {
				inFence, fenceChar, fenceLength = true, char, length
			} else if char == fenceChar && length >= fenceLength {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		if level := headingLevel(line); level > 0 && level < minimum {
			minimum = level
		}
	}
	if minimum == 7 {
		return markdown
	}

	delta := targetLevel - minimum
	inFence, fenceChar, fenceLength = false, 0, 0
	for index, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if char, length, ok := fenceMarker(trimmed); ok {
			if !inFence {
				inFence, fenceChar, fenceLength = true, char, length
			} else if char == fenceChar && length >= fenceLength {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}
		level := headingLevel(line)
		if level == 0 {
			continue
		}
		newLevel := level + delta
		if newLevel < 1 {
			newLevel = 1
		}
		if newLevel > 6 {
			newLevel = 6
		}
		prefixLength := len(line) - len(strings.TrimLeft(line, " \t"))
		lines[index] = line[:prefixLength] + strings.Repeat("#", newLevel) + line[prefixLength+level:]
	}
	return strings.Join(lines, "\n")
}

func headingLevel(line string) int {
	trimmed := strings.TrimLeft(line, " \t")
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || level >= len(trimmed) || (trimmed[level] != ' ' && trimmed[level] != '\t') {
		return 0
	}
	return level
}

func fenceMarker(line string) (byte, int, bool) {
	if len(line) < 3 || (line[0] != '`' && line[0] != '~') {
		return 0, 0, false
	}
	char := line[0]
	length := 0
	for length < len(line) && line[length] == char {
		length++
	}
	return char, length, length >= 3
}

func codeFence(content string) string {
	longest := 2
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		count := 0
		for count < len(trimmed) && trimmed[count] == '`' {
			count++
		}
		if count > longest {
			longest = count
		}
	}
	return strings.Repeat("`", longest+1)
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
func weightOrDash(weight *int) string {
	if weight == nil {
		return "—"
	}
	return strconv.Itoa(*weight)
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
