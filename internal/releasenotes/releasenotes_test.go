package releasenotes

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/llm"
)

func fixture() (config.ReleaseNotes, *domain.Milestone, []*domain.WorkItem, []*domain.Project) {
	cfg := config.Default().ReleaseNotes
	milestone := &domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", StartDate: "2026-01-05", DueDate: "2026-03-27"}
	linked := func(ref, url string) map[string]domain.RemoteRef {
		return map[string]domain.RemoteRef{"gl": {ID: "gid", Reference: ref, URL: url}}
	}
	items := []*domain.WorkItem{
		{ID: "epc_1", Slug: "auth", Kind: domain.KindEpic, Title: "Authentication", State: "open"},
		{ID: "iss_1", Kind: domain.KindIssue, Title: "SSO login", State: "closed", Milestone: "mil_1", Parent: "auth", Project: "api",
			Labels: []string{"Type::Feature"}, Description: strings.Repeat("x", 700), Remotes: linked("#12", "https://gitlab.example/acme/api/-/issues/12")},
		{ID: "iss_2", Kind: domain.KindIssue, Title: "Crash on logout", State: "closed", Milestone: "q1", Project: "api",
			Labels: []string{"type::bug"}, Remotes: linked("#13", "")},
		{ID: "iss_3", Kind: domain.KindIssue, Title: "Audit log", State: "opened", Milestone: "Q1", Project: "api", Labels: []string{"priority::high"}},
		{ID: "iss_4", Kind: domain.KindIssue, Title: "Elsewhere", State: "closed", Milestone: "q2"},
		{ID: "iss_5", Kind: domain.KindIssue, Title: "Refactor", State: "closed", Milestone: "q1", Labels: []string{"chore"}},
	}
	projects := []*domain.Project{{ID: "api", Name: "Platform API"}}
	return cfg, milestone, items, projects
}

func TestCollectSortsDeliveredAndNotDelivered(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	cfg.Sections = append(cfg.Sections, config.ReleaseNoteSection{Label: "priority::", Title: "Priorities"})
	e := Collect(cfg, "gl", milestone, items, projects)

	ids := func(list []EvidenceItem) []string {
		out := []string{}
		for _, item := range list {
			out = append(out, item.ID)
		}
		return out
	}
	if got := strings.Join(ids(e.Delivered), ","); got != "iss_2,iss_5,iss_1" {
		t.Fatalf("delivered=%s", got)
	}
	if got := strings.Join(ids(e.NotDelivered), ","); got != "iss_3" {
		t.Fatalf("not delivered=%s", got)
	}
	lookup := e.Lookup()
	sso := lookup["iss_1"]
	if sso.Section != "New features" || sso.Epic != "Authentication" || sso.Project != "Platform API" ||
		sso.Reference != "#12" || sso.URL == "" || len([]rune(sso.Description)) != 601 {
		t.Fatalf("sso=%+v", sso)
	}
	if lookup["iss_2"].Section != "Fixes" || lookup["iss_5"].Section != "Other changes" {
		t.Fatalf("sections: %q %q", lookup["iss_2"].Section, lookup["iss_5"].Section)
	}
	if lookup["iss_3"].Section != "Priorities" {
		t.Fatalf("a label rule ending in :: should match by prefix, got %q", lookup["iss_3"].Section)
	}
	if got := strings.Join(e.Sections, ","); got != "New features,Fixes,Other changes" {
		t.Fatalf("sections=%s", got)
	}
}

func TestValidateKeepsOnlyWhatTheEvidenceSupports(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	e := Collect(cfg, "gl", milestone, items, projects)
	draft := Draft{
		Summary: " Q1 delivered SSO. ",
		Sections: []DraftSection{
			{Title: "New features", Items: []DraftItem{
				{Text: "Sign in with your company account.", Refs: []string{"iss_1", "iss_99"}},
				{Text: "Audit log is available.", Refs: []string{"iss_3"}},
			}},
			{Title: "Empty", Items: []DraftItem{{Text: "No refs", Refs: nil}}},
			{Title: "Fixes", Items: []DraftItem{{Text: "Logout no longer crashes.", Refs: []string{"iss_2"}}}},
		},
		ComingNext: "Audit log.",
	}
	got, warnings := Validate(draft, e, AudienceInternal)
	if len(got.Sections) != 2 || len(got.Sections[0].Items) != 1 || got.Sections[0].Items[0].Refs[0] != "iss_1" || len(got.Sections[0].Items[0].Refs) != 1 {
		t.Fatalf("draft=%+v", got)
	}
	if got.Summary != "Q1 delivered SSO." || got.ComingNext != "" {
		t.Fatalf("summary=%q comingNext=%q", got.Summary, got.ComingNext)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{`"iss_99"`, `"iss_3"`, "Audit log is available", "No refs", `"Refactor" is not mentioned`} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing warning %q in:\n%s", want, joined)
		}
	}
}

func TestRenderInternalAndCustomers(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	e := Collect(cfg, "gl", milestone, items, projects)
	draft := Draft{Summary: "Q1 delivered SSO.", Sections: []DraftSection{
		{Title: "New features", Items: []DraftItem{{Text: "SSO.", Refs: []string{"iss_1", "iss_2"}}}},
	}, ComingNext: "An audit log."}
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)

	internal := Render(draft, e, AudienceInternal, "en", now)
	for _, want := range []string{
		"for milestone mil_1 (internal)", "# Q1 · Release notes", "_2026-01-05 → 2026-03-27_",
		"- **Platform API** · SSO. ([#12](https://gitlab.example/acme/api/-/issues/12), #13)",
		"## Not delivered", "- **Platform API** · Audit log (iss_3)",
	} {
		if !strings.Contains(internal, want) {
			t.Fatalf("internal notes miss %q:\n%s", want, internal)
		}
	}
	if strings.Contains(internal, "Coming next") {
		t.Fatalf("internal notes have no coming next:\n%s", internal)
	}

	customers := Render(draft, e, AudienceCustomers, "fr-FR", now)
	for _, want := range []string{"# Q1 · Notes de version", "- **Platform API** · SSO.\n", "## Prochainement\n\nAn audit log."} {
		if !strings.Contains(customers, want) {
			t.Fatalf("customer notes miss %q:\n%s", want, customers)
		}
	}
	for _, unwanted := range []string{"#12", "gitlab.example", "Non livré", "iss_3"} {
		if strings.Contains(customers, unwanted) {
			t.Fatalf("customer notes must not contain %q:\n%s", unwanted, customers)
		}
	}
}

type fakeGenerator struct {
	requests []llm.GenerateRequest
	answer   string
	err      error
}

func (f *fakeGenerator) Generate(_ context.Context, req llm.GenerateRequest) (string, error) {
	f.requests = append(f.requests, req)
	return f.answer, f.err
}

func TestGenerateSendsAudienceEvidenceAndRenders(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	off := false
	cfg.CustomersComingNext = &off
	cfg.CustomersDetail = "summary"
	e := Collect(cfg, "gl", milestone, items, projects)
	gen := &fakeGenerator{answer: "```json\n" + `{"summary":"Done.","sections":[{"title":"Fixes","items":[{"text":"Fixed logout.","refs":["iss_2"]}]}],"comingNext":"Later."}` + "\n```"}

	result, err := Generate(context.Background(), gen, Request{Audience: AudienceCustomers, Evidence: e, Config: cfg,
		Context: []Context{{Path: "AGENTS.md", Content: "Say 'workspace'."}}})
	if err != nil {
		t.Fatal(err)
	}
	req := gen.requests[0]
	if req.MinOutputTokens != cfg.MaxOutputTokens {
		t.Fatalf("min output tokens=%d", req.MinOutputTokens)
	}
	if !strings.Contains(req.System, "customers") || !strings.Contains(req.System, "authoringContext") || !strings.Contains(req.System, `comingNext is ""`) {
		t.Fatalf("system prompt=%s", req.System)
	}
	var sent struct {
		Audience string   `json:"audience"`
		Evidence Evidence `json:"evidence"`
	}
	if err := json.Unmarshal([]byte(req.User), &sent); err != nil {
		t.Fatal(err)
	}
	if sent.Audience != "customers" || len(sent.Evidence.NotDelivered) != 0 || len(sent.Evidence.Delivered) != 3 {
		t.Fatalf("sent=%+v", sent)
	}
	if strings.Contains(req.User, "gitlab.example") {
		t.Fatal("URLs are never sent to the LLM")
	}
	if !strings.Contains(result.Markdown, "- **Platform API** · Fixed logout.") || strings.Contains(result.Markdown, "Later.") {
		t.Fatalf("markdown=%s", result.Markdown)
	}

	gen.err = errors.New("boom")
	if _, err := Generate(context.Background(), gen, Request{Audience: AudienceInternal, Evidence: e, Config: cfg}); err == nil {
		t.Fatal("expected the generator error")
	}
	if _, err := Generate(context.Background(), gen, Request{Audience: AudienceInternal, Evidence: Evidence{}, Config: cfg}); err == nil {
		t.Fatal("a milestone without work items has nothing to write")
	}
}

func TestWriteRefusesToReplaceWithoutForce(t *testing.T) {
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	path := Path(cfg, &domain.Milestone{ID: "mil_1", Slug: "q1"}, AudienceCustomers)
	if want := filepath.Join(cfg.Storage.Root, "portfolio", "release-notes", "q1", "customers.md"); path != want {
		t.Fatalf("path=%s", path)
	}
	if err := CheckNew(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("CheckNew must not create anything")
	}
	if err := Write(path, "v1", false); err != nil {
		t.Fatal(err)
	}
	if err := Write(path, "v2", false); !errors.Is(err, ErrExists) {
		t.Fatalf("err=%v", err)
	}
	if err := Write(path, "v2", true); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != "v2" {
		t.Fatalf("content=%q", data)
	}
}

func TestParseAudience(t *testing.T) {
	if got, _ := ParseAudience(""); len(got) != 2 {
		t.Fatalf("default=%v", got)
	}
	if got, _ := ParseAudience("Customers"); len(got) != 1 || got[0] != AudienceCustomers {
		t.Fatalf("customers=%v", got)
	}
	if _, err := ParseAudience("press"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestRenderProjectLabels(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	items = append(items, &domain.WorkItem{ID: "iss_6", Kind: domain.KindIssue, Title: "Web login page", State: "closed", Milestone: "q1", Project: "web",
		Remotes: map[string]domain.RemoteRef{"gl": {Reference: "#3"}}})
	projects = append(projects, &domain.Project{ID: "web", Name: "Web App"})
	e := Collect(cfg, "gl", milestone, items, projects)
	draft := Draft{Sections: []DraftSection{{Title: "New features", Items: []DraftItem{{Text: "SSO everywhere.", Refs: []string{"iss_1", "iss_6"}}}}}}
	now := time.Now()

	mixed := RenderWith(draft, e, AudienceInternal, RenderOptions{ShowProjects: true, Now: now})
	if !strings.Contains(mixed, "- **Platform API, Web App** · SSO everywhere. ([Platform API #12](") || !strings.Contains(mixed, "Web App #3)") {
		t.Fatalf("an entry over two projects names both and keeps full references:\n%s", mixed)
	}
	plain := RenderWith(draft, e, AudienceInternal, RenderOptions{ShowProjects: false, Now: now})
	if strings.Contains(plain, "**") || !strings.Contains(plain, "- SSO everywhere. ([Platform API #12](") {
		t.Fatalf("without labels, references name the project:\n%s", plain)
	}

	for value, want := range map[string][2]bool{"": {true, true}, "all": {true, true}, "internal": {true, false}, "none": {false, false}} {
		cfg.ShowProjects = value
		if got := [2]bool{showProjects(cfg, AudienceInternal), showProjects(cfg, AudienceCustomers)}; got != want {
			t.Fatalf("show_projects=%q: got %v, want %v", value, got, want)
		}
	}
}

func TestDetailedCustomerNotesUseTheInternalPrompt(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	e := Collect(cfg, "gl", milestone, items, projects)
	gen := &fakeGenerator{answer: `{"summary":"Done.","sections":[{"title":"Fixes","items":[{"text":"Logout no longer crashes when the session expired.","refs":["iss_2"]}]}],"comingNext":"Ignored."}`}
	result, err := Generate(context.Background(), gen, Request{Audience: AudienceCustomers, Evidence: e, Config: cfg})
	if err != nil {
		t.Fatal(err)
	}
	req := gen.requests[0]
	if !strings.Contains(req.System, "internal team") || !strings.Contains(req.User, `"audience":"internal"`) || !strings.Contains(req.User, "Audit log") {
		t.Fatalf("detailed customer notes are written like internal ones: system=%s", req.System)
	}
	for _, want := range []string{"- **Platform API** · Logout no longer crashes when the session expired.\n", "## Not delivered", "- **Platform API** · Audit log\n"} {
		if !strings.Contains(result.Markdown, want) {
			t.Fatalf("missing %q:\n%s", want, result.Markdown)
		}
	}
	for _, unwanted := range []string{"#13", "](", "Ignored.", "iss_3"} {
		if strings.Contains(result.Markdown, unwanted) {
			t.Fatalf("unexpected %q:\n%s", unwanted, result.Markdown)
		}
	}
}
