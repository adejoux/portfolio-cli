package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	tuiform "github.com/adejoux/tuikit/form"
	"github.com/adejoux/tuikit/fuzzy"
)

func TestCompletionAndPickerRankByFuzzyScore(t *testing.T) {
	options := []createOption{
		{Label: "A product labels and templates", Value: "scattered"},
		{Label: "Z platform API", Value: "consecutive"},
	}
	field := completionOptionsField("project", "Project", "", options, true)
	field.Input.SetValue("plat")
	refreshCompletion(&field)
	if len(field.Suggestions) != 2 || field.Suggestions[0].Value != "consecutive" {
		t.Fatalf("completion suggestions = %#v", field.Suggestions)
	}

	form := &createForm{Form: tuiform.Form{Fields: []createField{pickerField("project", "Project", options, "", false)}}}
	form.Cursor = 0
	_ = prepareCreateForm(form)
	_ = openFieldPicker(form)
	form.Picker.Query.SetValue("plat")
	filterPicker(form)
	if len(form.Picker.Filtered) != 2 || form.Picker.Filtered[0] != 1 {
		t.Fatalf("picker order = %#v", form.Picker.Filtered)
	}
}

func TestFlatRowsRankByFuzzyScore(t *testing.T) {
	m := Model{page: PageIssues}
	rows := []row{
		{ID: "scattered", Kind: domain.KindIssue, Title: "A product labels and templates"},
		{ID: "consecutive", Kind: domain.KindIssue, Title: "Z platform API"},
	}
	got := m.filterRows(rows, FilterSet{}, "plat")
	if len(got) != 2 || got[0].ID != "consecutive" {
		t.Fatalf("ranked rows = %#v", got)
	}
}

func TestHierarchicalRowsRankMatchesWithinTheirParent(t *testing.T) {
	m := Model{page: PagePortfolio}
	rows := []row{
		{ID: "parent", Kind: domain.KindEpic, Title: "Portfolio", Depth: 0},
		{ID: "scattered", Kind: domain.KindIssue, Title: "A product labels and templates", Depth: 1},
		{ID: "consecutive", Kind: domain.KindIssue, Title: "Z platform API", Depth: 1},
	}
	got := m.filterRows(rows, FilterSet{}, "plat")
	if len(got) != 3 || got[0].ID != "parent" || got[1].ID != "consecutive" || got[2].ID != "scattered" {
		t.Fatalf("hierarchical fuzzy ranking = %#v", got)
	}
}

func BenchmarkFuzzyScoreFields(b *testing.B) {
	fields := []fuzzy.Field{
		{Value: "Platform authentication modernization", Weight: 3},
		{Value: "epc_0123456789abcdef", Weight: 2},
		{Value: "platform/api", Weight: 2},
		{Value: "backend", Weight: 2},
		{Value: "alice", Weight: 2},
		{Value: "A longer description used to exercise fuzzy scoring", Weight: 1},
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = fuzzy.ScoreFields("plat auth", fields...)
	}
}
