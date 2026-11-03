package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/authoring"
	"github.com/adejoux/portfolio-cli/internal/llm"
	"github.com/adejoux/tuikit/textutil"
)

type llmAssistantState struct {
	Prompt     textinput.Model
	Mode       int
	Busy       bool
	Proposal   *authoring.Proposal
	Error      string
	UseContext bool
	Context    authoring.ContextResult
	// ContextChecked reports that Context holds the sources for
	// ContextProject, resolved when the assistant opened or the project
	// changed, so they are visible before generating.
	ContextChecked  bool
	ShowContext     bool
	ContextMetadata []authoring.ContextMetadata
	Warnings        []string
	ContextProject  string
	Evidence        string
	Started         time.Time
	Stage           string
	Generated       string
	Bytes           int
	Reasoning       string
	ReasoningBytes  int
	ShowReasoning   bool
	Cancel          context.CancelFunc
	Events          chan tea.Msg
}

type llmProgressMsg struct{ progress llm.Progress }

type llmCancelledMsg struct{}

type llmDraftMsg struct {
	proposal authoring.Proposal
	context  []authoring.ContextMetadata
	warnings []string
	err      error
}

type llmContextMsg struct {
	project string
	result  authoring.ContextResult
	// preview opens the full context (Ctrl+V); otherwise only the sources
	// line of the assistant is refreshed.
	preview bool
}

var llmModes = []authoring.Mode{
	authoring.ModeGenerate, authoring.ModeImprove, authoring.ModeComplete,
	authoring.ModeShorten, authoring.ModeAcceptance,
}

func (m Model) handleLLMAssistantKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.createForm
	if f == nil || f.Assistant == nil {
		return m, nil
	}
	a := f.Assistant
	switch msg.String() {
	case "ctrl+r":
		a.ShowReasoning = !a.ShowReasoning
		return m, nil
	case "ctrl+p":
		if a.Proposal == nil && !a.Busy {
			a.ContextProject = m.nextAuthoringProject(a.ContextProject)
			a.ContextChecked = false
			return m, m.llmContextCmd(a.ContextProject, false)
		}
		return m, nil
	case "ctrl+t":
		if a.Proposal == nil && !a.Busy {
			a.UseContext = !a.UseContext
		}
		return m, nil
	case "ctrl+v":
		if a.Proposal == nil && !a.Busy {
			a.Busy = true
			m.status = "Loading AGENTS.md context…"
			return m, m.llmContextCmd(a.ContextProject, true)
		}
		return m, nil
	case "esc":
		if a.Busy && a.Cancel != nil {
			a.Cancel()
			a.Cancel = nil
			a.Busy = false
			a.Events = nil
			m.busy = false
			m.status = "LLM generation cancelled"
			return m, nil
		}
		if a.ShowContext {
			a.ShowContext = false
			return m, nil
		}
		f.Assistant = nil
		return m, focusCreateField(f)
	case "left":
		if a.Proposal == nil && !a.Busy {
			a.Mode = (a.Mode - 1 + len(llmModes)) % len(llmModes)
		}
		return m, nil
	case "right":
		if a.Proposal == nil && !a.Busy {
			a.Mode = (a.Mode + 1) % len(llmModes)
		}
		return m, nil
	case "1":
		if a.Proposal != nil {
			m.applyLLMProposal(true, false, false)
			return m, nil
		}
	case "2":
		if a.Proposal != nil {
			m.applyLLMProposal(false, true, false)
			return m, nil
		}
	case "3":
		if a.Proposal != nil {
			m.applyLLMProposal(false, false, true)
			return m, nil
		}
	case "enter":
		if a.Proposal != nil {
			m.applyLLMProposal(true, true, true)
			return m, nil
		}
		if a.Busy {
			return m, nil
		}
		if strings.TrimSpace(a.Prompt.Value()) == "" && strings.TrimSpace(f.fieldValue("title")) == "" && strings.TrimSpace(f.Description) == "" && a.Evidence == "" {
			a.Error = "Add an instruction or an existing title first"
			return m, nil
		}
		a.Busy, a.Error, m.busy = true, "", true
		ctx, cancel := context.WithCancel(context.Background())
		a.Cancel = cancel
		a.Events = make(chan tea.Msg, 128)
		a.Started = time.Now()
		a.Stage = "preparing"
		a.Generated = ""
		a.Bytes = 0
		a.Reasoning = ""
		a.ReasoningBytes = 0
		a.ShowReasoning = true
		m.status = "Drafting with writing assistant…"
		return m, tea.Batch(m.llmDraftCmd(*f, llmModes[a.Mode], ctx, a.Events), waitLLMEvent(a.Events))
	}
	if a.Proposal == nil && !a.Busy {
		var cmd tea.Cmd
		a.Prompt, cmd = a.Prompt.Update(msg)
		return m, cmd
	}
	return m, nil
}

func waitLLMEvent(events <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-events
		if !ok {
			return llmCancelledMsg{}
		}
		return msg
	}
}

func (m Model) llmDraftCmd(form createForm, mode authoring.Mode, ctx context.Context, events chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		if form.Assistant.Evidence != "" {
			mode = authoring.ModeSynthesize
		}
		useContext := form.Assistant.UseContext
		report := func(p llm.Progress) {
			select {
			case events <- llmProgressMsg{progress: p}:
			default:
			}
		}
		ctx = llm.WithProgress(ctx, report)
		result, err := m.authoring.DraftResult(ctx, authoring.Request{
			Mode: mode, Kind: form.Kind, Instruction: form.Assistant.Prompt.Value(), Evidence: form.Assistant.Evidence,
			Title: form.fieldValue("title"), Description: form.Description,
			Project: form.fieldValue("project"), Parent: form.fieldValue("parent"),
			Milestone: form.fieldValue("milestone"), Template: form.fieldValue("template"),
			Labels: splitCSV(form.fieldValue("labels")), AllowedLabels: m.localLabelCandidates(),
			UseAgentsContext: &useContext, ContextProject: form.Assistant.ContextProject,
		})
		select {
		case events <- llmDraftMsg{proposal: result.Proposal, context: result.Context, warnings: result.Warnings, err: err}:
		case <-ctx.Done():
		}
		close(events)
		return llmCancelledMsg{}
	}
}

func (m Model) nextAuthoringProject(current string) string {
	values := []string{""}
	for _, project := range m.projects {
		values = append(values, project.ID)
	}
	for i, value := range values {
		if value == current {
			return values[(i+1)%len(values)]
		}
	}
	return values[0]
}

func (m Model) llmContextCmd(project string, preview bool) tea.Cmd {
	return func() tea.Msg {
		return llmContextMsg{project: project, preview: preview, result: m.authoring.Context(context.Background(), project)}
	}
}

// llmContextSummary is the assistant's context line: which AGENTS.md files
// will be sent, or why none will.
func (m Model) llmContextSummary(a *llmAssistantState) (string, []string) {
	const keys = "  [Ctrl+T toggle, Ctrl+V preview]"
	switch {
	case !a.UseContext:
		return "Context disabled" + keys, nil
	case !a.ContextChecked:
		return "Context checking AGENTS.md…" + keys, nil
	case a.Context.Disabled:
		return "Context off in configuration" + keys, []string{authoring.DisabledWarning}
	}
	sources := make([]string, 0, len(a.Context.Documents))
	for _, doc := range a.Context.Documents {
		source := doc.Scope + " " + doc.Path + " (" + doc.Source + ")"
		if doc.Truncated {
			source += " truncated"
		}
		sources = append(sources, source)
	}
	if len(sources) == 0 {
		return "Context no AGENTS.md found" + keys, a.Context.Warnings
	}
	return "Context " + strings.Join(sources, " · ") + keys, a.Context.Warnings
}

func (m *Model) applyLLMProposal(title, description, labels bool) {
	f := m.createForm
	if f == nil || f.Assistant == nil || f.Assistant.Proposal == nil {
		return
	}
	p := f.Assistant.Proposal
	if title && p.Title != "" && f.Assistant.Evidence == "" {
		setPreparedFormValue(f, "title", p.Title)
	}
	if description && p.Description != "" {
		f.Description = p.Description
	}
	if labels && f.Assistant.Evidence == "" {
		setPreparedFormValue(f, "labels", strings.Join(p.Labels, ", "))
	}
	f.Assistant = nil
	m.err = nil
	m.status = "Writing proposal applied; review before saving"
}

func setPreparedFormValue(f *createForm, key, value string) {
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Key != key {
			continue
		}
		field.Value = value
		if field.Kind == createText || field.Kind == createCompletion {
			field.Input.SetValue(value)
			if field.Kind == createCompletion {
				refreshCompletion(field)
			}
		}
		return
	}
}

// llmTailPreview wraps and displays the latest text, not the first lines,
// so reasoning remains useful while the model is still thinking.
func llmTailPreview(value string, width, maxRows int) string {
	if width <= 0 || maxRows <= 0 {
		return ""
	}
	rows := make([]string, 0, 32)
	for _, line := range strings.Split(value, "\n") {
		current := make([]rune, 0, width)
		for _, r := range line {
			if r == '\t' {
				r = ' '
			}
			if r < 32 || r == 127 {
				continue
			}
			current = append(current, r)
			if len(current) == width {
				rows = append(rows, string(current))
				current = current[:0]
			}
		}
		rows = append(rows, string(current))
	}
	if len(rows) > maxRows {
		rows = rows[len(rows)-maxRows:]
	}
	return strings.Join(rows, "\n")
}

func (m Model) renderLLMAssistant(width, height int) string {
	f := m.createForm
	if f == nil || f.Assistant == nil {
		return ""
	}
	a := f.Assistant
	contentW := max(28, min(88, width-8))
	lines := []string{m.styles.Title.Render("Writing assistant"), m.styles.Muted.Render("A proposal only; nothing is saved automatically."), ""}
	if a.ShowContext {
		lines = append(lines, m.styles.Title.Render("AGENTS.md context"), "")
		for _, doc := range a.Context.Documents {
			lines = append(lines, m.styles.Muted.Render(doc.Scope+" · "+doc.Source+" · "+doc.Path), textutil.CropLines(doc.Content, 0, max(2, height-len(lines)-6)), "")
		}
		if len(a.Context.Documents) == 0 {
			lines = append(lines, "No AGENTS.md context found.")
		}
		for _, warning := range a.Context.Warnings {
			lines = append(lines, m.styles.Error.Render(warning))
		}
		lines = append(lines, "", m.hints(width, "esc", "back"))
		return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
	}
	if a.Proposal == nil {
		if a.Evidence != "" {
			lines = append(lines, m.styles.Muted.Render("Epic synthesis: local issues and projects; title and labels preserved."))
		}
		a.Prompt.SetWidth(max(20, contentW-14))
		contextLine, contextWarnings := m.llmContextSummary(a)
		lines = append(lines,
			"Mode    ‹ "+string(llmModes[a.Mode])+" ›  [←/→]",
			fmt.Sprintf("Project %s  [Ctrl+P change]", map[bool]string{true: "global only", false: a.ContextProject}[a.ContextProject == ""]),
			textutil.Truncate(contextLine, contentW),
		)
		if a.UseContext {
			for _, warning := range contextWarnings {
				lines = append(lines, m.styles.Error.Render("        "+wrapIndented(warning, contentW-8, "        ")))
			}
		}
		lines = append(lines, "Prompt  "+a.Prompt.View(), "")
		if a.Busy {
			elapsed := time.Since(a.Started).Round(time.Second)
			lines = append(lines, fmt.Sprintf("LLM: %s · %s · %d answer bytes · %d reasoning bytes", a.Stage, elapsed, a.Bytes, a.ReasoningBytes))
		}
		if a.ReasoningBytes > 0 {
			action := "show"
			if a.ShowReasoning {
				action = "hide"
			}
			lines = append(lines, "", m.styles.Muted.Render(fmt.Sprintf("Model reasoning (%d bytes)  [Ctrl+R %s]", a.ReasoningBytes, action)))
			if a.ShowReasoning {
				lines = append(lines, llmTailPreview(a.Reasoning, contentW, max(2, min(7, height/4))))
			}
		} else if a.Busy {
			lines = append(lines, m.styles.Muted.Render("No reasoning received from server yet  [Ctrl+R toggle]"))
		}
		if a.Generated != "" {
			lines = append(lines, "", m.styles.Title.Render("Answer"), llmTailPreview(a.Generated, contentW, max(2, min(6, height/5))))
		}
		if a.Busy {
			lines = append(lines, "", m.hints(width, "esc", "cancel generation"))
		} else {
			lines = append(lines, "", m.hints(width, "enter", "generate", "esc", "cancel"))
		}
	} else {
		p := a.Proposal
		if a.ReasoningBytes > 0 {
			action := "show"
			if a.ShowReasoning {
				action = "hide"
			}
			lines = append(lines, m.styles.Muted.Render(fmt.Sprintf("Model reasoning (%d bytes)  [Ctrl+R %s]", a.ReasoningBytes, action)))
			if a.ShowReasoning {
				lines = append(lines, llmTailPreview(a.Reasoning, contentW, max(2, min(5, height/5))))
			}
			lines = append(lines, "")
		}
		lines = append(lines, m.styles.Title.Render(p.Title), "", textutil.CropLines(p.Description, 0, max(4, height-11)))
		if len(p.Labels) > 0 {
			lines = append(lines, "", m.styles.Muted.Render("Labels: "+strings.Join(p.Labels, ", ")))
		}
		if len(a.ContextMetadata) > 0 {
			for _, source := range a.ContextMetadata {
				lines = append(lines, m.styles.Muted.Render("Context: "+source.Scope+" · "+source.Source+" · "+source.Path))
			}
		}
		for _, warning := range a.Warnings {
			lines = append(lines, m.styles.Error.Render(warning))
		}
		lines = append(lines, "", m.hints(width, "1", "title", "2", "description", "3", "labels", "enter", "apply all", "esc", "discard"))
	}
	if a.Error != "" {
		lines = append(lines, "", m.styles.Error.Render(a.Error))
	}
	return textutil.CropLines(strings.Join(lines, "\n"), 0, height)
}
