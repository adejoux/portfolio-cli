package tui

import (
	"sort"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/completion"
	"github.com/adejoux/tuikit/fuzzy"
)

type createFieldKind int

const (
	createText createFieldKind = iota
	createCompletion
	createSelect
	createPicker
)

type createOption struct {
	Label       string
	Value       string
	Description string
	SearchText  string
}

type createField struct {
	Key             string
	Label           string
	Kind            createFieldKind
	Value           string
	Options         []createOption
	Selected        int
	Required        bool
	Hint            string
	Input           textinput.Model
	Candidates      []createOption
	Suggestions     []createOption
	SuggestPos      int
	CompletionWhole bool
}

type pickerState struct {
	FieldIndex int
	Query      textinput.Model
	Filtered   []int
	Cursor     int
}

func yesNoOptions(noLabel, yesLabel string) []createOption {
	return []createOption{
		{Label: noLabel, Value: "false"},
		{Label: yesLabel, Value: "true"},
	}
}

func formBool(form createForm, key string) bool {
	return strings.EqualFold(strings.TrimSpace(form.fieldValue(key)), "true")
}

func completionField(key, label, hint string, candidates []string) createField {
	options := make([]createOption, 0, len(candidates))
	for _, candidate := range candidates {
		options = append(options, createOption{Label: candidate, Value: candidate, SearchText: candidate})
	}
	return completionOptionsField(key, label, hint, options, false)
}

func completionOptionsField(key, label, hint string, candidates []createOption, whole bool) createField {
	return createField{
		Key:             key,
		Label:           label,
		Kind:            createCompletion,
		Hint:            hint,
		Candidates:      candidates,
		CompletionWhole: whole,
	}
}

func pathCompletionField(key, label, hint string, candidates []string) createField {
	options := make([]createOption, 0, len(candidates))
	for _, candidate := range candidates {
		options = append(options, createOption{Label: candidate, Value: candidate, SearchText: candidate})
	}
	return completionOptionsField(key, label, hint, options, true)
}

func completionCreateOptions(options []completion.Option) []createOption {
	out := make([]createOption, 0, len(options))
	for _, option := range options {
		out = append(out, createOption{
			Label: option.Label, Value: option.Value, Description: option.Description, SearchText: option.SearchText,
		})
	}
	return out
}

func sortedCandidateValues(seen map[string]string) []string {
	out := make([]string, 0, len(seen))
	for _, value := range seen {
		out = append(out, value)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i]) < strings.ToLower(out[j])
	})
	return out
}

func refreshCompletion(field *createField) {
	if field == nil || field.Kind != createCompletion {
		return
	}
	value := field.Input.Value()
	token := currentCompletionToken(value)
	if field.CompletionWhole {
		token = strings.TrimSpace(value)
	}
	field.Suggestions = field.Suggestions[:0]
	if token == "" {
		field.SuggestPos = 0
		return
	}

	type ranked struct {
		option createOption
		score  int
	}
	var matches []ranked
	tokenLower := strings.ToLower(token)
	used := completionValuesBeforeCurrent(value)
	if field.CompletionWhole {
		used = map[string]struct{}{}
	}
	for _, candidate := range field.Candidates {
		if _, exists := used[strings.ToLower(candidate.Value)]; exists {
			continue
		}
		searchText := strings.TrimSpace(candidate.SearchText)
		if searchText == "" {
			searchText = candidate.Label + " " + candidate.Value
		}
		score, matched := fuzzy.ScoreFields(tokenLower,
			fuzzy.Field{Value: candidate.Label, Weight: 3},
			fuzzy.Field{Value: candidate.Value, Weight: 2},
			fuzzy.Field{Value: candidate.Description, Weight: 1},
			fuzzy.Field{Value: searchText, Weight: 1},
		)
		if !matched {
			continue
		}
		matches = append(matches, ranked{option: candidate, score: score})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return strings.ToLower(matches[i].option.Label) < strings.ToLower(matches[j].option.Label)
	})
	const maxSuggestions = 6
	for i, match := range matches {
		if i >= maxSuggestions {
			break
		}
		field.Suggestions = append(field.Suggestions, match.option)
	}
	if field.SuggestPos >= len(field.Suggestions) {
		field.SuggestPos = 0
	}
}

func currentCompletionToken(value string) string {
	if i := strings.LastIndex(value, ","); i >= 0 {
		value = value[i+1:]
	}
	return strings.TrimSpace(value)
}

func completionValuesBeforeCurrent(value string) map[string]struct{} {
	used := map[string]struct{}{}
	parts := strings.Split(value, ",")
	if len(parts) <= 1 {
		return used
	}
	for _, part := range parts[:len(parts)-1] {
		part = strings.TrimSpace(strings.TrimPrefix(part, "@"))
		if part != "" {
			used[strings.ToLower(part)] = struct{}{}
		}
	}
	return used
}

func acceptCompletion(field *createField) bool {
	if field == nil || len(field.Suggestions) == 0 {
		return false
	}
	selected := field.Suggestions[field.SuggestPos].Value
	value := field.Input.Value()
	token := currentCompletionToken(value)
	if field.CompletionWhole {
		token = strings.TrimSpace(value)
	}
	if token != selected && strings.EqualFold(token, selected) {
		// The value is already typed in full, with another case: keep it as
		// typed. Label names are case-sensitive in GitLab.
		field.Suggestions = nil
		field.SuggestPos = 0
		return false
	}
	prefix := ""
	if !field.CompletionWhole {
		if i := strings.LastIndex(value, ","); i >= 0 {
			prefix = strings.TrimSpace(value[:i+1])
			if prefix != "" {
				prefix += " "
			}
		}
	}
	field.Input.SetValue(prefix + selected)
	field.Input.CursorEnd()
	field.Value = field.Input.Value()
	field.Suggestions = nil
	field.SuggestPos = 0
	return true
}

func selectField(key, label string, options []createOption, value string, required bool) createField {
	f := createField{Key: key, Label: label, Kind: createSelect, Options: options, Required: required}
	for i, o := range options {
		if o.Value == value {
			f.Selected = i
			return f
		}
	}
	if len(options) > 0 {
		f.Selected = 0
	}
	return f
}

func pickerField(key, label string, options []createOption, value string, required bool) createField {
	f := createField{Key: key, Label: label, Kind: createPicker, Options: options, Required: required}
	for i, o := range options {
		if o.Value == value {
			f.Selected = i
			return f
		}
	}
	if len(options) > 0 {
		f.Selected = 0
	}
	return f
}

func prepareCreateForm(f *createForm) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Kind != createText && field.Kind != createCompletion {
			continue
		}
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = field.Hint
		ti.SetValue(field.Value)
		ti.CharLimit = 0
		ti.SetWidth(48)
		field.Input = ti
	}
	cmd := focusCreateField(f)
	if cmd != nil {
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

func focusCreateField(f *createForm) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for i := range f.Fields {
		field := &f.Fields[i]
		if field.Kind != createText && field.Kind != createCompletion {
			continue
		}
		if i == f.Cursor && f.Picker == nil {
			cmds = append(cmds, field.Input.Focus())
		} else {
			field.Input.Blur()
		}
	}
	return tea.Batch(cmds...)
}

func moveCreateCursor(f *createForm, delta int) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	f.Cursor = (f.Cursor + delta + len(f.Fields)) % len(f.Fields)
	return focusCreateField(f)
}

func openFieldPicker(f *createForm) tea.Cmd {
	if f == nil || f.Cursor < 0 || f.Cursor >= len(f.Fields) {
		return nil
	}
	field := &f.Fields[f.Cursor]
	if field.Kind != createPicker {
		return nil
	}
	q := textinput.New()
	q.Prompt = ""
	q.Placeholder = "type to filter…"
	q.CharLimit = 0
	q.SetWidth(52)
	ps := &pickerState{FieldIndex: f.Cursor, Query: q}
	f.Picker = ps
	filterPicker(f)
	return ps.Query.Focus()
}

func filterPicker(f *createForm) {
	if f == nil || f.Picker == nil {
		return
	}
	ps := f.Picker
	field := &f.Fields[ps.FieldIndex]
	query := strings.ToLower(strings.TrimSpace(ps.Query.Value()))
	ps.Filtered = ps.Filtered[:0]
	type rankedOption struct{ index, score int }
	ranked := make([]rankedOption, 0, len(field.Options))
	for i, option := range field.Options {
		score, matched := fuzzy.ScoreFields(query,
			fuzzy.Field{Value: option.Label, Weight: 3},
			fuzzy.Field{Value: option.Value, Weight: 2},
			fuzzy.Field{Value: option.Description, Weight: 1},
			fuzzy.Field{Value: option.SearchText, Weight: 1},
		)
		if matched {
			ranked = append(ranked, rankedOption{index: i, score: score})
		}
	}
	if query != "" {
		sort.SliceStable(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	}
	for _, option := range ranked {
		ps.Filtered = append(ps.Filtered, option.index)
	}
	if ps.Cursor >= len(ps.Filtered) {
		ps.Cursor = max(0, len(ps.Filtered)-1)
	}
}
