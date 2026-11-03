package tui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/completion"
	tuiform "github.com/adejoux/tuikit/form"
)

// Form building blocks come from tuikit; these names keep portfolio's
// vocabulary.
type (
	createFieldKind = tuiform.Kind
	createOption    = tuiform.Option
	createField     = tuiform.Field
)

const (
	createText       = tuiform.Text
	createCompletion = tuiform.Completion
	createSelect     = tuiform.Select
	createPicker     = tuiform.Picker
)

func yesNoOptions(noLabel, yesLabel string) []createOption {
	return tuiform.YesNo(noLabel, yesLabel)
}

func formBool(form createForm, key string) bool {
	return form.Bool(key)
}

func completionField(key, label, hint string, candidates []string) createField {
	return tuiform.CompletionField(key, label, hint, tuiform.Strings(candidates), false)
}

func completionOptionsField(key, label, hint string, candidates []createOption, whole bool) createField {
	return tuiform.CompletionField(key, label, hint, candidates, whole)
}

func pathCompletionField(key, label, hint string, candidates []string) createField {
	return tuiform.CompletionField(key, label, hint, tuiform.Strings(candidates), true)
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
	if field != nil {
		field.RefreshSuggestions()
	}
}

func acceptCompletion(field *createField) bool {
	return field != nil && field.AcceptSuggestion()
}

func selectField(key, label string, options []createOption, value string, required bool) createField {
	return tuiform.SelectField(key, label, options, value, required)
}

func pickerField(key, label string, options []createOption, value string, required bool) createField {
	return tuiform.PickerField(key, label, options, value, required)
}

// prepareCreateForm sets up the text inputs of a form built as a literal and
// focuses the field under its cursor.
func prepareCreateForm(f *createForm) tea.Cmd {
	if f == nil || len(f.Fields) == 0 {
		return nil
	}
	prepared, _ := tuiform.New(f.Title, f.Fields...)
	prepared.Context = f.Context
	prepared.SubmitLabel = f.submitLabel()
	prepared.Cursor = min(max(0, f.Cursor), len(f.Fields)-1)
	f.Form = *prepared
	return f.Focus()
}

func (f *createForm) submitLabel() string {
	switch {
	case f.Import:
		return "import"
	case f.Editing:
		return "save"
	default:
		return "create"
	}
}

func focusCreateField(f *createForm) tea.Cmd {
	if f == nil {
		return nil
	}
	return f.Focus()
}

func openFieldPicker(f *createForm) tea.Cmd {
	if f == nil {
		return nil
	}
	return f.OpenPicker()
}

// filterPicker reapplies the picker query, for callers that set it directly.
func filterPicker(f *createForm) {
	if f == nil || f.Picker == nil {
		return
	}
	ps := f.Picker
	ps.Filtered = tuiform.Rank(f.Fields[ps.FieldIndex].Options, ps.Query.Value())
	if ps.Cursor >= len(ps.Filtered) {
		ps.Cursor = max(0, len(ps.Filtered)-1)
	}
}
