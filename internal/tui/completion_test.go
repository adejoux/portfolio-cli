package tui

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestLocalCompletionCandidatesAreDeduplicated(t *testing.T) {
	m := Model{
		issues: []*domain.WorkItem{
			{Labels: []string{"backend", "security"}, Assignees: []string{"alice"}},
			{Labels: []string{"Backend", "api"}, Assignees: []string{"Alice", "bob"}},
		},
		epics: []*domain.WorkItem{
			{Labels: []string{"platform"}, Assignees: []string{"carol"}},
		},
	}
	labels := m.localLabelCandidates()
	if len(labels) != 4 {
		t.Fatalf("labels=%#v, want 4 unique values", labels)
	}
	assignees := m.localAssigneeCandidates()
	if len(assignees) != 3 {
		t.Fatalf("assignees=%#v, want 3 unique values", assignees)
	}
}

func TestCompletionUsesCurrentCommaSeparatedToken(t *testing.T) {
	field := completionField("labels", "Labels", "", []string{
		"backend", "security", "security-review", "frontend",
	})
	_ = prepareCreateForm(&createForm{Fields: []createField{field}})
	// Work with initialized field directly.
	form := &createForm{Fields: []createField{field}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("backend, sec")
	refreshCompletion(f)
	if len(f.Suggestions) != 2 {
		t.Fatalf("suggestions=%#v", f.Suggestions)
	}
	if f.Suggestions[0] != "security" {
		t.Fatalf("first suggestion=%q", f.Suggestions[0])
	}
	if !acceptCompletion(f) {
		t.Fatal("expected completion")
	}
	if got := f.Input.Value(); got != "backend, security" {
		t.Fatalf("value=%q", got)
	}
}

func TestCompletionDoesNotSuggestAlreadyEnteredValue(t *testing.T) {
	form := &createForm{Fields: []createField{
		completionField("labels", "Labels", "", []string{"backend", "security"}),
	}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("backend, back")
	refreshCompletion(f)
	if len(f.Suggestions) != 0 {
		t.Fatalf("already used label suggested: %#v", f.Suggestions)
	}
}
