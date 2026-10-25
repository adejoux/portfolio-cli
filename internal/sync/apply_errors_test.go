package sync

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	gosync "sync"
	"sync/atomic"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func failedItem(result ApplyResult, id string) *FailedItem {
	for i := range result.FailedItems {
		if result.FailedItems[i].ID == id {
			return &result.FailedItems[i]
		}
	}
	return nil
}

func blockedItem(result ApplyResult, id string) *BlockedItem {
	for i := range result.BlockedItems {
		if result.BlockedItems[i].ID == id {
			return &result.BlockedItems[i]
		}
	}
	return nil
}

func TestApplyBlocksUnknownLabelAndSyncsOtherItems(t *testing.T) {
	f := newApplyFixture(t)
	// "A broken" sorts first: before this change it aborted the whole sync and
	// "B fine" was never created.
	bad := f.issue(t, "iss_a", "A broken", "", func(i *domain.WorkItem) { i.Labels = []string{"typo"} })
	good := f.issue(t, "iss_b", "B fine", "", func(i *domain.WorkItem) { i.Labels = []string{"backend"} })

	result, err := f.apply(t, []*domain.WorkItem{bad, good}, ApplyOptions{})
	if err != nil {
		t.Fatalf("one item's problem must not abort the sync: %v", err)
	}
	if result.Created != 1 || f.gitlab.itemByTitle("B fine") == nil {
		t.Fatalf("independent item was not created: %+v", result)
	}
	blocked := blockedItem(result, "iss_a")
	if blocked == nil || !strings.Contains(blocked.Reason, `"typo"`) || blocked.Hint == "" {
		t.Fatalf("expected iss_a blocked on the unknown label with a hint, got %+v", result)
	}
	if f.gitlab.itemByTitle("A broken") != nil {
		t.Fatal("blocked item must not be created")
	}
}

func TestApplyResolvesAMissingLabelOnlyOnce(t *testing.T) {
	f := newApplyFixture(t)
	a := f.issue(t, "iss_a", "A", "", func(i *domain.WorkItem) { i.Labels = []string{"typo"} })
	b := f.issue(t, "iss_b", "B", "", func(i *domain.WorkItem) { i.Labels = []string{"typo"} })

	result, err := f.apply(t, []*domain.WorkItem{a, b}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Blocked != 2 {
		t.Fatalf("result=%+v", result)
	}
	if calls := f.gitlab.count("labels"); calls != 1 {
		t.Fatalf("label lookups=%d, want 1", calls)
	}
}

func TestApplyContinuesAfterRejectedCreateAndBlocksChildren(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.createErrors["Broken epic"] = "Title is too long"
	epic := f.issue(t, "epc_a", "Broken epic", "", func(i *domain.WorkItem) { i.Kind = domain.KindEpic; i.Project = "" })
	child := f.issue(t, "iss_child", "Child", "", func(i *domain.WorkItem) { i.Parent = "epc_a" })
	other := f.issue(t, "iss_other", "Other", "")

	result, err := f.apply(t, []*domain.WorkItem{epic, child, other}, ApplyOptions{})
	if err != nil {
		t.Fatalf("a rejected create must not abort the sync: %v", err)
	}
	failed := failedItem(result, "epc_a")
	if failed == nil || failed.Action != ActionCreate || !strings.Contains(failed.Error, "Title is too long") {
		t.Fatalf("expected epc_a failed with GitLab's message, got %+v", result)
	}
	if failed.Retryable {
		t.Fatal("a validation error is not retryable as is")
	}
	if b := blockedItem(result, "iss_child"); b == nil || !strings.Contains(b.Reason, "epc_a") {
		t.Fatalf("expected the child blocked by its failed parent, got %+v", result)
	}
	if f.gitlab.itemByTitle("Child") != nil {
		t.Fatal("child must not be created without its parent")
	}
	if result.Created != 1 || f.gitlab.itemByTitle("Other") == nil {
		t.Fatalf("independent item was not created: %+v", result)
	}
	if result.Failed != 1 || result.Blocked != 1 {
		t.Fatalf("counts: %+v", result)
	}
}

func TestApplyUpdateFailureDoesNotStopOtherUpdates(t *testing.T) {
	f := newApplyFixture(t)
	remoteA := f.gitlab.addRemote("Issue", "A", "OPEN")
	remoteB := f.gitlab.addRemote("Issue", "B", "OPEN")
	a := f.issue(t, "iss_a", "A", remoteA)
	b := f.issue(t, "iss_b", "B", remoteB)
	f.baseline(t, a, b)
	a.Title, b.Title = "A renamed", "B renamed"
	for _, item := range []*domain.WorkItem{a, b} {
		if err := f.repo.Save(item); err != nil {
			t.Fatal(err)
		}
	}
	f.gitlab.updateErrors[remoteA] = "Parent is not allowed"

	result, err := f.apply(t, []*domain.WorkItem{a, b}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || f.gitlab.item(remoteB).Title != "B renamed" {
		t.Fatalf("B was not updated: %+v", result)
	}
	if failed := failedItem(result, "iss_a"); failed == nil || failed.Action != ActionUpdate {
		t.Fatalf("expected iss_a failed, got %+v", result)
	}

	// The failed item keeps its local change and is retried next time.
	delete(f.gitlab.updateErrors, remoteA)
	result, err = f.apply(t, []*domain.WorkItem{a, b}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Updated != 1 || f.gitlab.item(remoteA).Title != "A renamed" {
		t.Fatalf("retry did not update A: %+v", result)
	}
}

func TestApplyConflictBlocksOnlyThatItem(t *testing.T) {
	f := newApplyFixture(t)
	remoteA := f.gitlab.addRemote("Issue", "A", "OPEN")
	a := f.issue(t, "iss_a", "A", remoteA)
	f.baseline(t, a)
	a.Title = "A local"
	if err := f.repo.Save(a); err != nil {
		t.Fatal(err)
	}
	remote := f.gitlab.item(remoteA)
	remote.Title = "A remote"
	remote.UpdatedAt = remote.UpdatedAt.Add(30 * 60e9)
	other := f.issue(t, "iss_new", "New", "")

	result, err := f.apply(t, []*domain.WorkItem{a, other}, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatalf("a conflict must not abort the sync: %v", err)
	}
	if b := blockedItem(result, "iss_a"); b == nil || !strings.Contains(b.Reason, "changed") || !strings.Contains(b.Hint, "--conflict") {
		t.Fatalf("expected iss_a blocked as a conflict, got %+v", result)
	}
	if f.gitlab.item(remoteA).Title != "A remote" {
		t.Fatal("conflicting item must not be overwritten")
	}
	if result.Created != 1 {
		t.Fatalf("independent item was not created: %+v", result)
	}
}

func TestApplyFinalizeFailureIsRetriedWithoutConflict(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.finalizeErrors["Done already"] = "State event is invalid"
	item := f.issue(t, "iss_done", "Done already", "", func(i *domain.WorkItem) { i.State = "closed" })

	result, err := f.apply(t, []*domain.WorkItem{item}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	remote := f.gitlab.itemByTitle("Done already")
	if remote == nil || result.Created != 1 {
		t.Fatalf("item was not created: %+v", result)
	}
	if failed := failedItem(result, "iss_done"); failed == nil || !failed.Retryable {
		t.Fatalf("expected a retryable finalize failure, got %+v", result)
	}

	// Next run: no duplicate, no conflict, the close is applied.
	delete(f.gitlab.finalizeErrors, "Done already")
	reloaded, err := f.repo.Find(domain.KindIssue, "iss_done")
	if err != nil {
		t.Fatal(err)
	}
	result, err = f.apply(t, []*domain.WorkItem{reloaded}, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatalf("retry must not report a conflict: %v", err)
	}
	if result.Created != 0 || result.Closed != 1 || len(result.BlockedItems) != 0 {
		t.Fatalf("retry result: %+v", result)
	}
	if remote.State != "CLOSED" {
		t.Fatalf("remote state=%s", remote.State)
	}
	if f.gitlab.count("CreateWorkItem") != 1 {
		t.Fatalf("item was created %d times", f.gitlab.count("CreateWorkItem"))
	}
}

func TestApplyPullFailureLeavesLocalItemUntouched(t *testing.T) {
	f := newApplyFixture(t)
	remoteA := f.gitlab.addRemote("Issue", "A", "OPEN")
	a := f.issue(t, "iss_a", "A", remoteA)
	f.baseline(t, a)
	before, err := os.ReadFile(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	remote := f.gitlab.item(remoteA)
	remote.Title = "A remote"
	remote.ParentID = "gid://gitlab/WorkItem/999" // not mapped locally
	remote.UpdatedAt = remote.UpdatedAt.Add(30 * 60e9)

	result, err := f.apply(t, []*domain.WorkItem{a}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if failed := failedItem(result, "iss_a"); failed == nil || failed.Action != ActionPull {
		t.Fatalf("expected a failed pull, got %+v", result)
	}
	if a.Title != "A" {
		t.Fatalf("in-memory item was modified by a failed pull: %q", a.Title)
	}
	after, err := os.ReadFile(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("local file was modified by a failed pull")
	}
}

func TestApplyStopsOnAuthenticationFailure(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.httpStatus["CreateWorkItem"] = http.StatusUnauthorized
	var items []*domain.WorkItem
	for i := 0; i < 3*writeConcurrency; i++ {
		items = append(items, f.issue(t, fmt.Sprintf("iss_%02d", i), fmt.Sprintf("Item %02d", i), ""))
	}

	_, err := f.apply(t, items, ApplyOptions{})
	if err == nil {
		t.Fatal("expected the sync to stop on 401")
	}
	// Writes already in flight finish; no new write starts after the 401.
	if got := f.gitlab.count("CreateWorkItem"); got > writeConcurrency {
		t.Fatalf("create attempts=%d, want at most %d", got, writeConcurrency)
	}
}

func TestApplyStopsWhenGitLabKeepsFailing(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.httpStatus["CreateWorkItem"] = http.StatusBadGateway
	var items []*domain.WorkItem
	for i := 0; i < 5*writeConcurrency; i++ {
		items = append(items, f.issue(t, fmt.Sprintf("iss_%02d", i), fmt.Sprintf("Item %02d", i), ""))
	}

	result, err := f.apply(t, items, ApplyOptions{})
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("expected the sync to stop after repeated GitLab errors, got %v", err)
	}
	attempts := f.gitlab.count("CreateWorkItem")
	if attempts < maxConsecutiveTransientFailures || attempts >= maxConsecutiveTransientFailures+writeConcurrency {
		t.Fatalf("create attempts=%d, want between %d and %d", attempts, maxConsecutiveTransientFailures, maxConsecutiveTransientFailures+writeConcurrency-1)
	}
	if result.Failed < maxConsecutiveTransientFailures || result.Failed > attempts {
		t.Fatalf("failed=%d attempts=%d", result.Failed, attempts)
	}
	for _, failed := range result.FailedItems {
		if !failed.Retryable {
			t.Fatalf("server errors are retryable: %+v", failed)
		}
	}
}

func TestApplyReturnsPartialResultWithFatalError(t *testing.T) {
	f := newApplyFixture(t)
	a := f.issue(t, "iss_a", "A", "")
	b := f.issue(t, "iss_b", "B", "")
	// Fail the second create with 401 after the first one succeeds.
	var calls atomic.Int32
	orig := f.gitlab.server.Config.Handler
	f.gitlab.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/graphql" {
			body, _ := io.ReadAll(r.Body)
			_ = r.Body.Close()
			if strings.Contains(string(body), "CreateWorkItem") {
				if calls.Add(1) == 2 {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
			}
			r.Body = io.NopCloser(strings.NewReader(string(body)))
		}
		orig.ServeHTTP(w, r)
	})

	result, err := f.apply(t, []*domain.WorkItem{a, b}, ApplyOptions{})
	if err == nil {
		t.Fatal("expected a fatal error")
	}
	if result.Created != 1 {
		t.Fatalf("partial result lost: %+v", result)
	}
}

func TestApplyMilestoneFailureBlocksOnlyItsItems(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.milestoneCreateStatus["Q1"] = http.StatusBadRequest
	f.milestone(t, "mil_q1", "Q1", "active")
	withMilestone := f.issue(t, "iss_q1", "In Q1", "", func(i *domain.WorkItem) { i.Milestone = "mil_q1" })
	other := f.issue(t, "iss_other", "Other", "")

	result, err := f.apply(t, []*domain.WorkItem{withMilestone, other}, ApplyOptions{})
	if err != nil {
		t.Fatalf("a milestone failure must not abort the sync: %v", err)
	}
	if failed := failedItem(result, "mil_q1"); failed == nil || failed.Kind != domain.KindMilestone {
		t.Fatalf("expected the milestone failure to be recorded, got %+v", result)
	}
	if blockedItem(result, "iss_q1") == nil {
		t.Fatalf("expected the item in that milestone to be blocked, got %+v", result)
	}
	if f.gitlab.itemByTitle("Other") == nil {
		t.Fatal("independent item was not created")
	}
}

func TestApplyClosedMilestoneIsNotDuplicatedWhenCloseFails(t *testing.T) {
	f := newApplyFixture(t)
	f.gitlab.milestoneCloseStatus["Q0"] = http.StatusInternalServerError
	f.milestone(t, "mil_q0", "Q0", "closed")

	result, err := f.apply(t, nil, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if failed := failedItem(result, "mil_q0"); failed == nil || !failed.Retryable {
		t.Fatalf("expected a retryable close failure, got %+v", result)
	}

	delete(f.gitlab.milestoneCloseStatus, "Q0")
	result, err = f.apply(t, nil, ApplyOptions{ConflictPolicy: ConflictFail})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.gitlab.count("milestones.create"); got != 1 {
		t.Fatalf("milestone created %d times", got)
	}
	if m := f.gitlab.milestoneByTitle("Q0"); m == nil || m.State != "closed" {
		t.Fatalf("milestone not closed on retry: %+v / %+v", m, result)
	}
	if len(result.BlockedItems) != 0 || result.Failed != 0 {
		t.Fatalf("retry result: %+v", result)
	}
}

func TestApplyReportsEachItemOutcomeInProgress(t *testing.T) {
	f := newApplyFixture(t)
	remoteID := f.gitlab.addRemote("Issue", "Linked", "OPEN")
	linked := f.issue(t, "iss_linked", "", remoteID)
	f.baseline(t, linked)
	linked.Title = "Linked (edited)"
	if err := f.repo.Save(linked); err != nil {
		t.Fatal(err)
	}
	created := f.issue(t, "iss_new", "New", "")
	blocked := f.issue(t, "iss_bad", "Bad", "", func(i *domain.WorkItem) { i.Labels = []string{"typo"} })

	var mu gosync.Mutex
	outcomes := map[string]ItemOutcome{}
	_, err := f.apply(t, []*domain.WorkItem{linked, created, blocked}, ApplyOptions{Progress: func(event ProgressEvent) {
		if event.Outcome != "" {
			mu.Lock()
			outcomes[event.ItemID] = event.Outcome
			mu.Unlock()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ItemOutcome{"iss_linked": OutcomeUpdated, "iss_new": OutcomeCreated, "iss_bad": OutcomeBlocked}
	for id, outcome := range want {
		if outcomes[id] != outcome {
			t.Fatalf("outcomes = %v, want %v", outcomes, want)
		}
	}
}
