package sync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

// FailedItem is a work item or milestone whose GitLab write was attempted in
// this run and did not complete. The rest of the synchronization carries on.
type FailedItem struct {
	ID        string      `json:"id"`
	Kind      domain.Kind `json:"kind"`
	Title     string      `json:"title"`
	Action    Action      `json:"action"`
	Error     string      `json:"error"`
	Hint      string      `json:"hint,omitempty"`
	Retryable bool        `json:"retryable"`
}

// maxConsecutiveTransientFailures stops a run once GitLab keeps failing:
// past this point every remaining item would wait for the same outage.
const maxConsecutiveTransientFailures = 3

// blockedError marks an item that cannot be applied in this run because of
// its data or dependencies. No GitLab write was attempted for it.
type blockedError struct {
	reason, hint string
}

func (e *blockedError) Error() string { return e.reason }

// itemError carries an item failure with an explicit action, hint or retry
// classification that the error itself cannot convey.
type itemError struct {
	action    Action
	err       error
	hint      string
	retryable bool
}

func (e *itemError) Error() string { return e.err.Error() }
func (e *itemError) Unwrap() error { return e.err }

// localError is a failure to write the local portfolio or synchronization
// state. It is fatal: continuing could lose the record of GitLab writes.
type localError struct{ err error }

func (e *localError) Error() string { return e.err.Error() }
func (e *localError) Unwrap() error { return e.err }

func localWrite(err error) error {
	if err == nil {
		return nil
	}
	return &localError{err: err}
}

// failureTracker decides, for each item failure, whether to record it and
// carry on or to stop the whole run.
type failureTracker struct {
	consecutiveTransient int
}

func (t *failureTracker) success() { t.consecutiveTransient = 0 }

// classify returns whether err should be recorded as an item failure, and a
// non-nil fatal error when the run must stop.
func (t *failureTracker) classify(ctx context.Context, err error) (record bool, fatal error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	var local *localError
	if errors.As(err, &local) {
		return false, err
	}
	if gitlabremote.IsUnauthorized(err) {
		return false, fmt.Errorf("GitLab rejected the access token; check the remote's token_env: %w", err)
	}
	if isRetryable(err) {
		t.consecutiveTransient++
		if t.consecutiveTransient >= maxConsecutiveTransientFailures {
			return true, fmt.Errorf("GitLab appears unavailable after %d consecutive failures; stopping (last error: %w)", t.consecutiveTransient, err)
		}
		return true, nil
	}
	t.consecutiveTransient = 0
	return true, nil
}

func isRetryable(err error) bool {
	var item *itemError
	if errors.As(err, &item) && item.retryable {
		return true
	}
	return gitlabremote.IsTransient(err)
}

func newFailedItem(id string, kind domain.Kind, title string, action Action, err error) FailedItem {
	failed := FailedItem{
		ID: id, Kind: kind, Title: title, Action: action,
		Error: err.Error(), Hint: hintFor(err), Retryable: isRetryable(err),
	}
	var item *itemError
	if errors.As(err, &item) {
		if item.action != "" {
			failed.Action = item.action
		}
		if item.hint != "" {
			failed.Hint = item.hint
		}
	}
	return failed
}

// hintFor suggests how to fix an item failure.
func hintFor(err error) string {
	var notFound *gitlabremote.NotFoundError
	var mutation *gitlabremote.MutationError
	var api *gitlabremote.APIError
	switch {
	case errors.As(err, &notFound):
		switch notFound.Kind {
		case "label":
			if notFound.SimilarName != "" {
				return fmt.Sprintf("Rename the label %q to %q on the item: GitLab label names are case-sensitive.", notFound.Name, notFound.SimilarName)
			}
			return fmt.Sprintf("Create the label %q in GitLab (%s) or remove it from the item.", notFound.Name, notFound.Scope)
		case "user":
			return fmt.Sprintf("Check the GitLab username %q or remove it from the assignees.", notFound.Name)
		case "work item status":
			return fmt.Sprintf("Use a status allowed in GitLab instead of %q, or clear the item's status.", notFound.Name)
		default:
			return "Check the project's GitLab path and that the namespace supports this work item type."
		}
	case errors.As(err, &mutation):
		return "GitLab rejected the change; correct the item and sync again."
	case gitlabremote.IsTransient(err):
		return "Temporary GitLab error; sync again later."
	case errors.As(err, &api) && (api.StatusCode == http.StatusForbidden || api.StatusCode == http.StatusNotFound):
		return "Check that the token can access this project and that the GitLab item still exists."
	}
	return ""
}

// targetError reports a work item that cannot be mapped to a GitLab namespace.
type targetError struct{ err error }

func (e *targetError) Error() string { return e.err.Error() }
func (e *targetError) Unwrap() error { return e.err }

// resolvedItem holds the GitLab identifiers a work item write needs.
type resolvedItem struct {
	target      Target
	typeID      string
	labelIDs    []string
	assigneeIDs []string
	statusID    string
}

func (a *Applier) resolveItem(ctx context.Context, resolvers *resolverCache, index *PortfolioIndex, remoteName string, item *domain.WorkItem, action Action) (resolvedItem, error) {
	var project *domain.Project
	if item.Kind == domain.KindIssue {
		project = index.Project(item.Project)
	}
	target, err := ResolveTarget(a.cfg, remoteName, item, project)
	if err != nil {
		return resolvedItem{}, &targetError{err: err}
	}
	out := resolvedItem{target: target}
	if out.labelIDs, err = resolvers.ResolveLabels(ctx, string(target.Scope), target.Path, item.Labels); err != nil {
		return resolvedItem{}, fmt.Errorf("resolve labels: %w", err)
	}
	if out.assigneeIDs, err = resolvers.ResolveUsers(ctx, item.Assignees); err != nil {
		return resolvedItem{}, fmt.Errorf("resolve assignees: %w", err)
	}
	if item.Kind == domain.KindIssue && strings.TrimSpace(item.Status) != "" {
		if out.statusID, err = resolvers.ResolveStatus(ctx, item.Status); err != nil {
			return resolvedItem{}, fmt.Errorf("resolve status: %w", err)
		}
	}
	if action == ActionCreate {
		if out.typeID, err = resolvers.WorkItemTypeID(ctx, target.Path, item.Kind); err != nil {
			return resolvedItem{}, fmt.Errorf("resolve work item type: %w", err)
		}
	}
	return out, nil
}

// cloneWorkItem returns a deep copy of item.
func cloneWorkItem(item *domain.WorkItem) *domain.WorkItem {
	clone := *item
	clone.Weight = cloneWeight(item.Weight)
	clone.Labels = append([]string(nil), item.Labels...)
	clone.Assignees = append([]string(nil), item.Assignees...)
	clone.DependsOn = append([]string(nil), item.DependsOn...)
	if item.Remotes != nil {
		clone.Remotes = make(map[string]domain.RemoteRef, len(item.Remotes))
		for name, ref := range item.Remotes {
			clone.Remotes[name] = ref
		}
	}
	return &clone
}

// writeConcurrency is how many GitLab writes an apply runs at once. GitLab
// mutations take a few hundred milliseconds each; running a handful together
// cuts the wall time of large syncs without approaching rate limits, and the
// client already retries HTTP 429.
const writeConcurrency = 4

// The sync state file is written after every stateFlushItems baselines or
// stateFlushInterval, whichever comes first, and at the end of the run.
const (
	stateFlushItems    = 50
	stateFlushInterval = 2 * time.Second
)

// incrementalScanMinItems is the selection size from which apply reads the
// group's feed of recent updates instead of a summary of every selected item
// (summary reads hold up to 50 items per request).
const incrementalScanMinItems = 50

// itemOutcome is the result of one work item in an apply run.
type itemOutcome struct {
	synced  bool
	blocked *BlockedItem
	failed  *FailedItem
}

// assembleItemOutcomes adds the per-item outcomes to result in dependency
// order, so the report does not depend on which concurrent write finished
// first. Items without an outcome were not reached.
func assembleItemOutcomes(result ApplyResult, order []*domain.WorkItem, outcomes map[string]itemOutcome) ApplyResult {
	for _, item := range order {
		outcome, ok := outcomes[item.ID]
		if !ok {
			continue
		}
		switch {
		case outcome.synced:
			result.SyncedIDs = append(result.SyncedIDs, item.ID)
		case outcome.blocked != nil:
			result.Blocked++
			result.BlockedItems = append(result.BlockedItems, *outcome.blocked)
		case outcome.failed != nil:
			result.addFailure(*outcome.failed)
		}
	}
	return result
}

// prefetchItemMetadata resolves, concurrently, the labels and assignees of
// every item about to be written.
func (a *Applier) prefetchItemMetadata(ctx context.Context, resolvers *resolverCache, index *PortfolioIndex, remoteName string, items []*domain.WorkItem, opts ApplyOptions, changes map[string]Change, blocked map[string]BlockedItem) {
	var labels []labelLookup
	var users []string
	for _, item := range items {
		if !opts.selected(item.ID) {
			continue
		}
		if _, isBlocked := blocked[item.ID]; isBlocked {
			continue
		}
		switch changes[item.ID].Action {
		case ActionCreate, ActionUpdate, ActionClose:
		default:
			continue
		}
		var project *domain.Project
		if item.Kind == domain.KindIssue {
			project = index.Project(item.Project)
		}
		target, err := ResolveTarget(a.cfg, remoteName, item, project)
		if err != nil {
			continue
		}
		for _, name := range item.Labels {
			labels = append(labels, labelLookup{scope: string(target.Scope), path: target.Path, name: name})
		}
		users = append(users, item.Assignees...)
	}
	resolvers.Prefetch(ctx, labels, users)
}
