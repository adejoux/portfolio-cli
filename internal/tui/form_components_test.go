package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/adejoux/portfolio-cli/internal/domain"
	tuiform "github.com/adejoux/tuikit/form"
	"github.com/adejoux/tuikit/fuzzy"
	"github.com/charmbracelet/x/ansi"
)

func TestIssueFormUsesPickersForLargeCollections(t *testing.T) {
	m := Model{
		projects: []*domain.Project{{ID: "api", Name: "API"}},
		epics: []*domain.WorkItem{
			{ID: "epc_1", Kind: domain.KindEpic, Title: "Authentication", Slug: "authentication"},
		},
		milestones: []*domain.Milestone{{ID: "mil_1", Title: "Q3", Slug: "q3"}},
	}
	form := m.newIssueForm("api", "", "")
	byKey := map[string]createFieldKind{}
	for _, field := range form.Fields {
		byKey[field.Key] = field.Kind
	}
	for _, key := range []string{"project", "parent", "milestone"} {
		if byKey[key] != createPicker {
			t.Fatalf("%s kind=%v, want picker", key, byKey[key])
		}
	}
	if byKey["status"] != createSelect {
		t.Fatalf("status should remain compact select")
	}
}

func TestFuzzyContainsSupportsSubsequence(t *testing.T) {
	if !fuzzy.Contains("authentication platform epic", "auth") {
		t.Fatal("expected direct match")
	}
	if !fuzzy.Contains("authentication platform epic", "atpf") {
		t.Fatal("expected subsequence match")
	}
	if fuzzy.Contains("authentication", "xyz") {
		t.Fatal("unexpected fuzzy match")
	}
}

func TestPickerFilterSearchesIDAndTitle(t *testing.T) {
	form := &createForm{Form: tuiform.Form{Fields: []createField{
		pickerField("parent", "Parent epic", []createOption{
			{Label: "Authentication", Value: "epc_auth", SearchText: "epc_auth authentication"},
			{Label: "Billing", Value: "epc_bill", SearchText: "epc_bill billing"},
		}, "", false),
	}}}
	form.Cursor = 0
	_ = prepareCreateForm(form)
	_ = openFieldPicker(form)
	form.Picker.Query.SetValue("epc_bill")
	filterPicker(form)
	if len(form.Picker.Filtered) != 1 || form.Picker.Filtered[0] != 1 {
		t.Fatalf("unexpected filtered indices: %#v", form.Picker.Filtered)
	}
}

func TestTextFieldsUseBubblesTextInput(t *testing.T) {
	form := &createForm{Form: tuiform.Form{Fields: []createField{{Key: "title", Label: "Title", Kind: createText, Value: "hello"}}}}
	_ = prepareCreateForm(form)
	if got := form.Fields[0].Input.Value(); got != "hello" {
		t.Fatalf("text input value=%q", got)
	}
	if !form.Fields[0].Input.Focused() {
		t.Fatal("active text field should be focused so cursor is visible")
	}
}

func TestIssueAndEpicFormsExposeWeight(t *testing.T) {
	m := Model{projects: []*domain.Project{{ID: "api", Name: "API"}}}
	for _, form := range []*createForm{m.newIssueForm("api", "", ""), m.newEpicForm("", "")} {
		found := false
		for _, field := range form.Fields {
			if field.Key == "weight" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("weight field missing from %s form", form.Kind)
		}
	}
}

func TestParseWeight(t *testing.T) {
	weight, err := parseWeight("0")
	if err != nil || weight == nil || *weight != 0 {
		t.Fatalf("zero weight: weight=%v err=%v", weight, err)
	}
	if weight, err := parseWeight(""); err != nil || weight != nil {
		t.Fatalf("empty weight: weight=%v err=%v", weight, err)
	}
	if _, err := parseWeight("-1"); err == nil {
		t.Fatal("negative weight should fail")
	}
}

func TestCreateFormKeysGoThroughTuikitForm(t *testing.T) {
	m := Model{
		projects: []*domain.Project{{ID: "api", Name: "API"}, {ID: "web", Name: "Web"}},
		styles:   stylesFor(themeByName("dark")),
	}
	m.createForm = m.newIssueForm("api", "", "")
	_ = prepareCreateForm(m.createForm)
	if m.createForm.SubmitLabel != "create" {
		t.Fatalf("submit label = %q", m.createForm.SubmitLabel)
	}
	press := func(msg tea.KeyPressMsg) {
		next, _ := m.handleCreateKey(msg)
		m = next.(Model)
	}
	for _, r := range "Login" {
		press(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := m.createForm.fieldValue("title"); got != "Login" {
		t.Fatalf("title = %q", got)
	}
	// title → weight → project, then open the project picker and choose Web.
	press(tea.KeyPressMsg{Code: tea.KeyTab})
	press(tea.KeyPressMsg{Code: tea.KeyTab})
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.createForm.Picker == nil || m.helpContext() != "picker" {
		t.Fatal("enter on the project field must open its picker")
	}
	for _, r := range "web" {
		press(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.createForm.Picker != nil || m.createForm.fieldValue("project") != "web" {
		t.Fatalf("project = %q", m.createForm.fieldValue("project"))
	}
	if !strings.Contains(ansi.Strip(m.renderCreateForm(100, 30)), "ctrl+g assist") {
		t.Fatal("issue forms must show the assistant hint")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.createForm != nil || m.status != "Form cancelled" {
		t.Fatal("esc must cancel the form")
	}
}
