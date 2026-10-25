package sync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestLocalEpicCollectionSnapshotIncludesRecursiveDescendants(t *testing.T) {
	remote := "gitlab-main"
	items := []*domain.WorkItem{
		{ID: "root", Kind: domain.KindEpic, Title: "Root", Remotes: map[string]domain.RemoteRef{remote: {ID: "gid://work/1", IID: "1"}}},
		{ID: "child", Kind: domain.KindEpic, Title: "Child", Parent: "root", Remotes: map[string]domain.RemoteRef{remote: {ID: "gid://work/2", IID: "2"}}},
		{ID: "nested", Kind: domain.KindIssue, Title: "Nested", Parent: "child", Project: "api", Remotes: map[string]domain.RemoteRef{remote: {ID: "gid://work/3", IID: "3"}}},
		{ID: "other", Kind: domain.KindIssue, Title: "Other", Project: "api", Remotes: map[string]domain.RemoteRef{remote: {ID: "gid://work/4", IID: "4"}}},
	}
	projects := []*domain.Project{{ID: "api", GitLab: domain.ProjectGitLab{Remote: remote, Path: "platform/api"}}}

	snapshot, err := LocalCollectionSnapshot(remote, CollectionEpic, "root", items, projects, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.IncludeClosed || snapshot.RemoteID != "gid://work/1" {
		t.Fatalf("snapshot metadata = %#v", snapshot)
	}
	if len(snapshot.Members) != 2 {
		t.Fatalf("members = %#v", snapshot.Members)
	}
	byID := map[string]CollectionMember{}
	for _, member := range snapshot.Members {
		byID[member.LocalID] = member
	}
	if got := byID["child"].ParentID; got != "gid://work/1" {
		t.Fatalf("child parent = %q", got)
	}
	if got := byID["nested"].ParentID; got != "gid://work/2" {
		t.Fatalf("nested issue parent = %q", got)
	}
	if got := byID["nested"].ProjectPath; got != "platform/api" {
		t.Fatalf("nested issue project = %q", got)
	}
}

func TestRemoteEpicCollectionPlanImportsGroupProjectsAndBlocksOutsideGroup(t *testing.T) {
	const (
		rootID   = "gid://work/1"
		epicID   = "gid://work/2"
		issueID  = "gid://work/3"
		badID    = "gid://work/4"
		newID    = "gid://work/5"
		nestedID = "gid://work/6"
	)
	details := map[string]map[string]any{
		epicID:   epicGraphQLItem(epicID, "2", "Child epic", "Epic", "platform"),
		issueID:  epicGraphQLItem(issueID, "3", "Mapped issue", "Issue", "platform/api"),
		badID:    epicGraphQLItem(badID, "4", "Unmapped issue", "Issue", "outside/app"),
		newID:    epicGraphQLItem(newID, "5", "New project issue", "Issue", "platform/new-api"),
		nestedID: epicGraphQLItem(nestedID, "6", "Nested issue", "Issue", "platform/api"),
	}
	children := map[string][]string{
		rootID:  {epicID, issueID},
		epicID:  {badID, newID},
		issueID: {nestedID},
	}
	var childrenCalls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(request.Query, "WorkItemChildren") {
			childrenCalls.Add(1)
			ids := children[request.Variables["id"].(string)]
			nodes := make([]map[string]string, 0, len(ids))
			for _, id := range ids {
				nodes = append(nodes, map[string]string{"id": id})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"workItem": map[string]any{"widgets": []any{map[string]any{"children": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false}}}}}}})
			return
		}
		data := map[string]any{}
		for index := 0; ; index++ {
			suffix := strconv.Itoa(index)
			id, ok := request.Variables["id"+suffix]
			if !ok {
				break
			}
			item := map[string]any{}
			for k, v := range details[id.(string)] {
				item[k] = v
			}
			// Batched reads return the first page of children, as GitLab does.
			nodes := []map[string]string{}
			for _, child := range children[id.(string)] {
				nodes = append(nodes, map[string]string{"id": child})
			}
			item["widgets"] = []any{map[string]any{"children": map[string]any{"nodes": nodes, "pageInfo": map[string]any{"hasNextPage": false}}}}
			data["w"+suffix] = item
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer api.Close()

	t.Setenv("EPIC_COLLECTION_TOKEN", "secret")
	cfg := config.Default()
	cfg.Remotes = map[string]config.Remote{"gitlab-main": {Type: "gitlab", URL: api.URL, TokenEnv: "EPIC_COLLECTION_TOKEN", GroupPath: "platform"}}
	root := &domain.WorkItem{ID: "root", Kind: domain.KindEpic, Title: "Root", Remotes: map[string]domain.RemoteRef{"gitlab-main": {ID: rootID, IID: "1"}}}
	projects := []*domain.Project{{ID: "api", GitLab: domain.ProjectGitLab{Remote: "gitlab-main", Path: "platform/api"}}}
	tracked := CollectionSnapshot{Key: CollectionKey(CollectionEpic, "root"), Kind: CollectionEpic, LocalID: "root", RemoteID: rootID}

	plan, err := RemoteCollectionPlanWithCollections(context.Background(), cfg, "gitlab-main", []*domain.WorkItem{root}, projects, nil, map[string]CollectionSnapshot{tracked.Key: tracked})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[CollectionAction]int{}
	for _, change := range plan.Changes {
		counts[change.Action]++
	}
	if counts[CollectionImport] != 4 || counts[CollectionBlocked] != 1 {
		t.Fatalf("changes = %#v", plan.Changes)
	}
	for _, change := range plan.Changes {
		if change.Action == CollectionBlocked && (!strings.Contains(change.Reason, "outside configured group") || !strings.Contains(change.BlockedHint, "group_path")) {
			t.Fatalf("blocked change has no actionable explanation: %#v", change)
		}
	}
	current, accepted := plan.Current[tracked.Key]
	if !accepted || len(current.Members) != 4 {
		t.Fatalf("safe members should advance while blocked member is retried: %#v", current)
	}
	foundNewProject := false
	for _, member := range current.Members {
		if member.RemoteID == badID {
			t.Fatal("blocked member must not enter the accepted baseline")
		}
		if member.RemoteID == newID {
			foundNewProject = true
		}
	}
	if !foundNewProject {
		t.Fatal("issue in unmapped project of configured group should be importable")
	}
	// Only the root needs a Children call; deeper levels come from the
	// batched member reads.
	if got := childrenCalls.Load(); got != 1 {
		t.Fatalf("Children calls = %d, want 1", got)
	}
}

func epicGraphQLItem(id, iid, title, kind, namespace string) map[string]any {
	return map[string]any{
		"id": id, "iid": iid, "title": title, "state": "OPEN",
		"namespace":    map[string]any{"fullPath": namespace},
		"workItemType": map[string]any{"name": kind}, "widgets": []any{},
	}
}
