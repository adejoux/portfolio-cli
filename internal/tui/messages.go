package tui

import (
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	portfoliosync "github.com/adejoux/portfolio-cli/internal/sync"
	"time"
)

type milestoneImportListMsg struct {
	items []milestoneImportEntry
	err   error
}

type milestoneImportedMsg struct {
	id        string
	title     string
	refreshed bool
	err       error
}

type workItemImportListMsg struct {
	kind            domain.Kind
	items           []workItemImportEntry
	hasNextPage     bool
	endCursor       string
	appendPage      bool
	skippedUnmapped int
	err             error
}

type workItemImportedMsg struct {
	id        string
	title     string
	kind      domain.Kind
	refreshed bool
	err       error
}

type workItemsImportedMsg struct {
	kind         domain.Kind
	count        int
	refreshed    int
	failed       int
	firstID      string
	succeeded    []string
	results      []importBatchItemResult
	withChildren bool
	err          error
}

type projectCacheMsg struct {
	projects []gitlabremote.Project
	savedAt  time.Time
	err      error
}

type projectImportedMsg struct {
	id        string
	title     string
	refreshed bool
	err       error
}

type boardStatusesMsg struct {
	statuses []gitlabremote.WorkItemStatus
	err      error
}

type loadedMsg struct {
	epics      []*domain.WorkItem
	issues     []*domain.WorkItem
	projects   []*domain.Project
	milestones []*domain.Milestone
	err        error
}

type syncPlanMsg struct {
	changes     []portfoliosync.Change
	collections []portfoliosync.CollectionChange
	generation  uint64
	full        bool
	candidates  int
	err         error
}

type syncApplyMsg struct {
	result  portfoliosync.ApplyResult
	request syncBatchRequest
	err     error
}

type syncProgressMsg struct {
	// run is the progress dialog the events belong to.
	run     *syncRun
	event   portfoliosync.ProgressEvent
	updates <-chan portfoliosync.ProgressEvent
}

type syncProgressClosedMsg struct{}

type collectionRefreshedMsg struct {
	kind   portfoliosync.CollectionKind
	id     string
	result portfoliosync.ApplyResult
	err    error
}

type editorFinishedMsg struct{ err error }

type browserOpenedMsg struct {
	url string
	err error
}
