package importer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestImportIssueRecursivelyImportsIssueParent(t *testing.T) {
	const (
		parentID = "gid://gitlab/WorkItem/101"
		childID  = "gid://gitlab/WorkItem/102"
	)
	parent := gitLabImportItem(parentID, "1", "Parent issue", "platform/api", "")
	child := gitLabImportItem(childID, "2", "Child issue", "platform/api", parentID)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		if _, byIID := request.Variables["iid"]; byIID {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"namespace": map[string]any{"workItem": child}}})
			return
		}
		if request.Variables["id"] != parentID {
			t.Fatalf("unexpected work item id: %#v", request.Variables["id"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"workItem": parent}})
	}))
	defer server.Close()

	cfg := config.Default()
	cfg.Storage.Root = t.TempDir()
	items := markdown.New(cfg)
	projects := markdown.NewProjectRepository(cfg)
	milestones := markdown.NewMilestoneRepository(cfg)
	now := time.Now().UTC()
	if err := projects.Save(&domain.Project{
		ID: "api", Name: "API", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"}, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	client, err := gitlabremote.NewWithHTTP(server.URL, "token", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	results, err := NewGitLab(client, items, projects, milestones).ImportIssue(context.Background(), "2", GitLabOptions{
		RemoteName: "gitlab-main", GroupPath: "platform", ProjectID: "api", ProjectPath: "platform/api",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("results = %#v", results)
	}

	issues, err := items.List(domain.KindIssue)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 2 {
		t.Fatalf("issues = %#v", issues)
	}
	byRemoteID := map[string]*domain.WorkItem{}
	for _, issue := range issues {
		byRemoteID[issue.Remotes["gitlab-main"].ID] = issue
	}
	if got := byRemoteID[childID].Parent; got != byRemoteID[parentID].ID {
		t.Fatalf("child parent = %q, want %q", got, byRemoteID[parentID].ID)
	}
	if byRemoteID[parentID].Project != "api" || byRemoteID[childID].Project != "api" {
		t.Fatalf("projects: parent=%q child=%q", byRemoteID[parentID].Project, byRemoteID[childID].Project)
	}
}

func gitLabImportItem(id, iid, title, namespace, parentID string) map[string]any {
	widgets := []any{}
	if parentID != "" {
		widgets = append(widgets, map[string]any{"parent": map[string]any{"id": parentID}})
	}
	return map[string]any{
		"id": id, "iid": iid, "title": title, "state": "OPEN",
		"namespace":    map[string]any{"fullPath": namespace},
		"workItemType": map[string]any{"name": "Issue"},
		"widgets":      widgets,
	}
}
