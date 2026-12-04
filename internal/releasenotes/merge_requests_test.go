package releasenotes

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type fakeMergeRequests struct {
	closing    map[string][]gitlabremote.MergeRequest
	closingErr error
	milestone  []gitlabremote.MergeRequest
	gotGroup   string
	gotID      string
}

func (f *fakeMergeRequests) ClosingMergeRequests(_ context.Context, _ []string) (map[string][]gitlabremote.MergeRequest, error) {
	return f.closing, f.closingErr
}

func (f *fakeMergeRequests) GroupMilestoneMergeRequests(_ context.Context, group, id string) ([]gitlabremote.MergeRequest, error) {
	f.gotGroup, f.gotID = group, id
	return f.milestone, nil
}

func mr(project, iid, state string, labels ...string) gitlabremote.MergeRequest {
	return gitlabremote.MergeRequest{IID: iid, ProjectPath: project, Title: "MR " + iid, State: state, Labels: labels,
		WebURL: "https://gitlab.example/" + project + "/-/merge_requests/" + iid}
}

func TestAddMergeRequests(t *testing.T) {
	cfg, milestone, items, projects := fixture()
	items[1].Remotes["gl"] = domain.RemoteRef{ID: "gid://gitlab/WorkItem/1", Reference: "#12"}
	items[3].Remotes = map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/3", Reference: "#14"}}
	projects = append(projects, &domain.Project{ID: "web", Name: "Web App", GitLab: domain.ProjectGitLab{Path: "acme/web"}})
	e := Collect(cfg, "gl", milestone, items, projects)
	source := &fakeMergeRequests{
		closing: map[string][]gitlabremote.MergeRequest{
			"gid://gitlab/WorkItem/1": {mr("acme/api", "42", "merged"), mr("acme/api", "43", "closed")},
			"gid://gitlab/WorkItem/3": {mr("acme/api", "50", "merged")},
		},
		milestone: []gitlabremote.MergeRequest{
			mr("acme/api", "42", "merged"),                 // already attached to an issue
			mr("acme/web", "7", "merged", "type::bug"),     // no work item: delivered on its own
			mr("acme/web", "8", "opened", "type::feature"), // not merged
		},
	}
	got, warnings := AddMergeRequests(context.Background(), source, cfg, e, "acme", "12")
	if len(warnings) != 0 || source.gotGroup != "acme" || source.gotID != "12" {
		t.Fatalf("warnings=%v group=%s id=%s", warnings, source.gotGroup, source.gotID)
	}
	lookup := got.Lookup()
	if mrs := lookup["iss_1"].MergeRequests; len(mrs) != 1 || mrs[0].Reference != "acme/api!42" {
		t.Fatalf("iss_1 merge requests=%+v", mrs)
	}
	if mrs := lookup["iss_3"].MergeRequests; len(mrs) != 1 {
		t.Fatalf("an undelivered item keeps its merged work: %+v", mrs)
	}
	orphan, ok := lookup["mr:acme/web!7"]
	if !ok || orphan.Kind != mergeRequestKind || orphan.Section != "Fixes" || orphan.Reference != "acme/web!7" || orphan.Project != "Web App" {
		t.Fatalf("orphan=%+v ok=%v", orphan, ok)
	}
	if _, ok := lookup["mr:acme/web!8"]; ok {
		t.Fatal("an unmerged merge request is not delivered")
	}
	if len(got.Delivered) != 4 {
		t.Fatalf("delivered=%d", len(got.Delivered))
	}

	draft := Draft{Sections: []DraftSection{{Title: "New features", Items: []DraftItem{{Text: "SSO.", Refs: []string{"iss_1", "mr:acme/web!7"}}}}}}
	draft, _ = Validate(draft, got, AudienceInternal)
	notes := Render(draft, got, AudienceInternal, "en", time.Now())
	if !strings.Contains(notes, "[acme/api!42](https://gitlab.example/acme/api/-/merge_requests/42)") || !strings.Contains(notes, "[acme/web!7](") {
		t.Fatalf("notes=%s", notes)
	}

	source.closingErr = errors.New("development widget unavailable")
	_, warnings = AddMergeRequests(context.Background(), source, cfg, e, "", "")
	if len(warnings) != 1 || !strings.Contains(warnings[0], "development widget unavailable") {
		t.Fatalf("warnings=%v", warnings)
	}
}

func TestPublishedDescription(t *testing.T) {
	if got := PublishedDescription("", "Notes"); got != PublishStart+"\nNotes\n"+PublishEnd+"\n" {
		t.Fatalf("empty=%q", got)
	}
	appended := PublishedDescription("Goal of Q1.\n", "v1")
	if !strings.HasPrefix(appended, "Goal of Q1.\n\n"+PublishStart) {
		t.Fatalf("appended=%q", appended)
	}
	replaced := PublishedDescription(appended+"\nFooter", "v2")
	if strings.Contains(replaced, "v1") || !strings.Contains(replaced, "v2") || !strings.HasPrefix(replaced, "Goal of Q1.") || !strings.HasSuffix(replaced, "Footer") {
		t.Fatalf("replaced=%q", replaced)
	}
	if got := publishableNotes("<!-- generated -->\n\n# Q1 · Release notes\n\n_dates_\n\nSummary."); got != "_dates_\n\nSummary." {
		t.Fatalf("publishable=%q", got)
	}
}

func runFixture(t *testing.T) (config.Config, *markdown.MilestoneRepository) {
	t.Helper()
	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	cfg.Remotes = map[string]config.Remote{"gl": {Type: "gitlab", URL: "https://gitlab.example", GroupPath: "acme"}}
	milestones := markdown.NewMilestoneRepository(cfg)
	now := time.Now().UTC()
	if err := milestones.Save(&domain.Milestone{ID: "mil_1", Slug: "q1", Title: "Q1", State: "active", Description: "Goal.",
		Remotes: map[string]domain.RemoteRef{"gl": {ID: "12"}}, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	repo := markdown.New(cfg)
	for _, item := range []*domain.WorkItem{
		{ID: "iss_1", Slug: "sso", Kind: domain.KindIssue, Title: "SSO", State: "closed", Milestone: "q1", Project: "api",
			Remotes: map[string]domain.RemoteRef{"gl": {ID: "gid://gitlab/WorkItem/1", Reference: "#12"}}},
		{ID: "iss_2", Slug: "audit", Kind: domain.KindIssue, Title: "Audit", State: "open", Milestone: "q1", Project: "api"},
	} {
		item.CreatedAt, item.UpdatedAt = now, now
		if err := repo.Save(item); err != nil {
			t.Fatal(err)
		}
	}
	return cfg, milestones
}

func TestRunSavesBothAudiencesAndPublishes(t *testing.T) {
	cfg, milestones := runFixture(t)
	gen := &fakeGenerator{answer: `{"summary":"Q1 shipped SSO.","sections":[{"title":"Other changes","items":[{"text":"Single sign-on.","refs":["iss_1"]}]}],"comingNext":"Audit trail."}`}
	source := &fakeMergeRequests{closing: map[string][]gitlabremote.MergeRequest{"gid://gitlab/WorkItem/1": {mr("acme/api", "42", "merged")}}}
	var progress []string
	opts := Options{Config: cfg, Milestone: "q1", Save: true, NoAgentsContext: true, MergeRequests: source,
		Progress: func(line string) { progress = append(progress, line) }}

	outcome, err := Run(context.Background(), gen, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(gen.requests) != 1 || len(outcome.Paths) != 2 || source.gotID != "12" || len(progress) != 2 {
		t.Fatalf("requests=%d paths=%v milestone id=%q progress=%v", len(gen.requests), outcome.Paths, source.gotID, progress)
	}
	internal, _ := os.ReadFile(outcome.Paths[AudienceInternal])
	if !strings.Contains(string(internal), "acme/api!42") || !strings.Contains(string(internal), "- **api** · Audit (iss_2)") {
		t.Fatalf("internal=%s", internal)
	}

	customers, _ := os.ReadFile(outcome.Paths[AudienceCustomers])
	for _, want := range []string{"Q1 shipped SSO.", "- **api** · Single sign-on.\n", "## Not delivered", "- **api** · Audit\n"} {
		if !strings.Contains(string(customers), want) {
			t.Fatalf("customer notes miss %q:\n%s", want, customers)
		}
	}
	for _, unwanted := range []string{"](", "acme/api!42", "#12", "iss_2", "Coming next"} {
		if strings.Contains(string(customers), unwanted) {
			t.Fatalf("customer notes must not contain %q:\n%s", unwanted, customers)
		}
	}

	if _, err := Run(context.Background(), gen, opts); !errors.Is(err, ErrExists) || len(gen.requests) != 1 {
		t.Fatalf("a second run must stop before the LLM: err=%v requests=%d", err, len(gen.requests))
	}
	opts.Force = true
	if _, err := Run(context.Background(), gen, opts); err != nil {
		t.Fatal(err)
	}

	if _, err := Publish(cfg, "q1"); err != nil {
		t.Fatal(err)
	}
	milestone, _ := milestones.Find("q1")
	if !strings.HasPrefix(milestone.Description, "Goal.\n\n"+PublishStart) || !strings.Contains(milestone.Description, "Single sign-on.") ||
		!strings.Contains(milestone.Description, "Audit") || strings.Contains(milestone.Description, "<!-- Generated") {
		t.Fatalf("description=%q", milestone.Description)
	}

	local := Options{Config: cfg, Milestone: "q1", NoRemote: true, MergeRequests: source}
	source.gotID = ""
	if _, err := Prepare(context.Background(), local); err != nil || source.gotID != "" {
		t.Fatalf("NoRemote must not read GitLab: err=%v", err)
	}
}

func TestPublishNeedsCustomerNotes(t *testing.T) {
	cfg, _ := runFixture(t)
	if _, err := Publish(cfg, "q1"); err == nil || !strings.Contains(err.Error(), "no customer release notes") {
		t.Fatalf("err=%v", err)
	}
}
