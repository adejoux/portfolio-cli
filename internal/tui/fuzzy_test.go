package tui

import (
	"reflect"
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestFuzzyScoreRewardsConsecutiveCharacters(t *testing.T) {
	consecutive, ok := fuzzyMatchValue("Platform API", "plat")
	if !ok {
		t.Fatal("expected consecutive match")
	}
	scattered, ok := fuzzyMatchValue("Product labels and templates", "plat")
	if !ok {
		t.Fatal("expected scattered subsequence match")
	}
	if consecutive.Score <= scattered.Score {
		t.Fatalf("consecutive score %d should exceed scattered score %d", consecutive.Score, scattered.Score)
	}
}

func TestFuzzyScoreChoosesLaterConsecutiveRunOverEarlyScatteredMatch(t *testing.T) {
	match, ok := fuzzyMatchValue("aqqqbqqqc abc", "abc")
	if !ok {
		t.Fatal("expected fuzzy match")
	}
	if want := []int{10, 11, 12}; !reflect.DeepEqual(match.Positions, want) {
		t.Fatalf("positions = %v, want optimal consecutive run %v", match.Positions, want)
	}
}

func TestFuzzyFieldsAllowTokensAcrossFieldsAndWeightTitle(t *testing.T) {
	score, ok := fuzzyScoreFields("platform api",
		fuzzyField{Value: "Platform", Weight: 3},
		fuzzyField{Value: "api", Weight: 2},
	)
	if !ok || score <= 0 {
		t.Fatalf("multi-field score = %d, matched = %v", score, ok)
	}
	if _, ok := fuzzyScoreFields("platform missing", fuzzyField{Value: "Platform API", Weight: 3}); ok {
		t.Fatal("every query token should be required")
	}
}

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

	form := &createForm{Fields: []createField{pickerField("project", "Project", options, "", false)}}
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

func TestHierarchicalRowsKeepTreeOrderDuringFuzzySearch(t *testing.T) {
	m := Model{page: PagePortfolio}
	rows := []row{
		{ID: "parent", Kind: domain.KindEpic, Title: "Portfolio", Depth: 0},
		{ID: "scattered", Kind: domain.KindIssue, Title: "A product labels and templates", Depth: 1},
		{ID: "consecutive", Kind: domain.KindIssue, Title: "Z platform API", Depth: 1},
	}
	got := m.filterRows(rows, FilterSet{}, "plat")
	if len(got) != 3 || got[0].ID != "parent" || got[1].ID != "scattered" || got[2].ID != "consecutive" {
		t.Fatalf("hierarchical order changed: %#v", got)
	}
}

func BenchmarkFuzzyScoreFields(b *testing.B) {
	fields := []fuzzyField{
		{Value: "Platform authentication modernization", Weight: 3},
		{Value: "epc_0123456789abcdef", Weight: 2},
		{Value: "platform/api", Weight: 2},
		{Value: "backend", Weight: 2},
		{Value: "alice", Weight: 2},
		{Value: "A longer description used to exercise fuzzy scoring", Weight: 1},
	}
	b.ReportAllocs()
	for b.Loop() {
		_, _ = fuzzyScoreFields("plat auth", fields...)
	}
}
