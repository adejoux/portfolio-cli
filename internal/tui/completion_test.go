package tui

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/usercache"
	tuiform "github.com/adejoux/tuikit/form"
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
	_ = prepareCreateForm(&createForm{Form: tuiform.Form{Fields: []createField{field}}})
	// Work with initialized field directly.
	form := &createForm{Form: tuiform.Form{Fields: []createField{field}}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("backend, sec")
	refreshCompletion(f)
	if len(f.Suggestions) != 2 {
		t.Fatalf("suggestions=%#v", f.Suggestions)
	}
	if f.Suggestions[0].Value != "security" {
		t.Fatalf("first suggestion=%#v", f.Suggestions[0])
	}
	if !acceptCompletion(f) {
		t.Fatal("expected completion")
	}
	if got := f.Input.Value(); got != "backend, security" {
		t.Fatalf("value=%q", got)
	}
}

func TestCompletionDoesNotSuggestAlreadyEnteredValue(t *testing.T) {
	form := &createForm{Form: tuiform.Form{Fields: []createField{
		completionField("labels", "Labels", "", []string{"backend", "security"}),
	}}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("backend, back")
	refreshCompletion(f)
	if len(f.Suggestions) != 0 {
		t.Fatalf("already used label suggested: %#v", f.Suggestions)
	}
}

func TestAssigneeCompletionMatchesDisplayNameAndStoresUsername(t *testing.T) {
	root := t.TempDir()
	store := usercache.NewStore(root)
	if err := store.Upsert("gitlab-main", []usercache.User{
		{Username: "jsmith", Name: "John Smith"},
		{Username: "amartin", Name: "Alice Martin"},
	}); err != nil {
		t.Fatal(err)
	}

	m := Model{remote: "gitlab-main"}
	m.cfg.Storage.Root = root
	m.issues = []*domain.WorkItem{{Assignees: []string{"jsmith"}}}

	form := &createForm{Form: tuiform.Form{Fields: []createField{
		completionOptionsField("assignees", "Assignees", "", m.localAssigneeCandidates(), false),
	}}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("John")
	refreshCompletion(f)
	if len(f.Suggestions) == 0 {
		t.Fatal("expected display-name suggestion")
	}
	if got := f.Suggestions[0].Label; got != "John Smith" {
		t.Fatalf("label=%q", got)
	}
	if got := f.Suggestions[0].Description; got != "@jsmith" {
		t.Fatalf("description=%q", got)
	}
	if !acceptCompletion(f) {
		t.Fatal("expected completion")
	}
	if got := f.Input.Value(); got != "jsmith" {
		t.Fatalf("stored value=%q, want username", got)
	}
}

func TestAssigneeCompletionStillMatchesUsername(t *testing.T) {
	root := t.TempDir()
	if err := usercache.NewStore(root).Upsert("gitlab-main", []usercache.User{
		{Username: "jsmith", Name: "John Smith"},
	}); err != nil {
		t.Fatal(err)
	}
	m := Model{remote: "gitlab-main"}
	m.cfg.Storage.Root = root

	form := &createForm{Form: tuiform.Form{Fields: []createField{
		completionOptionsField("assignees", "Assignees", "", m.localAssigneeCandidates(), false),
	}}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]
	f.Input.SetValue("jsm")
	refreshCompletion(f)
	if len(f.Suggestions) == 0 || f.Suggestions[0].Value != "jsmith" {
		t.Fatalf("suggestions=%#v", f.Suggestions)
	}
}

func TestCompletionKeepsTheCaseOfAFullyTypedValue(t *testing.T) {
	form := &createForm{Form: tuiform.Form{Fields: []createField{
		completionField("labels", "Labels", "", []string{"api", "Backend"}),
	}}}
	_ = prepareCreateForm(form)
	f := &form.Fields[0]

	f.Input.SetValue("Backend, API")
	refreshCompletion(f)
	if acceptCompletion(f) {
		t.Fatal("a value typed in full must not be replaced by a suggestion with another case")
	}
	if got := f.Input.Value(); got != "Backend, API" {
		t.Fatalf("value=%q", got)
	}

	f.Input.SetValue("back")
	refreshCompletion(f)
	if !acceptCompletion(f) || f.Input.Value() != "Backend" {
		t.Fatalf("completing a prefix should use the label as written, got %q", f.Input.Value())
	}
}
