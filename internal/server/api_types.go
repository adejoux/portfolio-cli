package server

import (
	"encoding/json"
	"time"

	"github.com/example/portfolio-cli/internal/authoring"
	"github.com/example/portfolio-cli/internal/domain"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

type LLMDraftRequest struct {
	Mode             authoring.Mode `json:"mode,omitempty"`
	Kind             domain.Kind    `json:"kind"`
	Instruction      string         `json:"instruction"`
	Title            string         `json:"title,omitempty"`
	Description      string         `json:"description,omitempty"`
	Project          string         `json:"project,omitempty"`
	Parent           string         `json:"parent,omitempty"`
	Milestone        string         `json:"milestone,omitempty"`
	Template         string         `json:"template,omitempty"`
	Labels           []string       `json:"labels,omitempty"`
	UseAgentsContext *bool          `json:"useAgentsContext,omitempty"`
	ContextProject   string         `json:"contextProject,omitempty"`
}

type CreateWorkItemRequest struct {
	Title       string   `json:"title"`
	Project     string   `json:"project,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	Milestone   string   `json:"milestone,omitempty"`
	Template    string   `json:"template,omitempty"`
	Description string   `json:"description,omitempty"`
	Status      string   `json:"status,omitempty"`
	Weight      *int     `json:"weight,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Assignees   []string `json:"assignees,omitempty"`
	DependsOn   []string `json:"dependsOn,omitempty"`
}

type PatchWorkItemRequest struct {
	Title       *string     `json:"title,omitempty"`
	Project     *string     `json:"project,omitempty"`
	Parent      *string     `json:"parent,omitempty"`
	Milestone   *string     `json:"milestone,omitempty"`
	Description *string     `json:"description,omitempty"`
	State       *string     `json:"state,omitempty"`
	Status      *string     `json:"status,omitempty"`
	Weight      OptionalInt `json:"weight"`
	Labels      *[]string   `json:"labels,omitempty"`
	Assignees   *[]string   `json:"assignees,omitempty"`
	DependsOn   *[]string   `json:"dependsOn,omitempty"`
}

// OptionalInt preserves the distinction between an omitted property and an
// explicit JSON null, which clears a work item's weight.
type OptionalInt struct {
	Value *int
	Set   bool
}

func (o *OptionalInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.Value = nil
		return nil
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

type CreateProjectRequest struct {
	ID            string   `json:"id,omitempty"`
	Name          string   `json:"name"`
	Description   string   `json:"description,omitempty"`
	Remote        string   `json:"remote,omitempty"`
	GitLabPath    string   `json:"gitlabPath,omitempty"`
	IssueTemplate string   `json:"issueTemplate,omitempty"`
	Labels        []string `json:"labels,omitempty"`
	Owners        []string `json:"owners,omitempty"`
	Assignees     []string `json:"assignees,omitempty"`
	Workspace     string   `json:"workspace,omitempty"`
	AgentsFile    string   `json:"agentsFile,omitempty"`
	AuthoringRef  string   `json:"authoringRef,omitempty"`
}

type PatchProjectRequest struct {
	Name          *string   `json:"name,omitempty"`
	Description   *string   `json:"description,omitempty"`
	Remote        *string   `json:"remote,omitempty"`
	GitLabPath    *string   `json:"gitlabPath,omitempty"`
	IssueTemplate *string   `json:"issueTemplate,omitempty"`
	Labels        *[]string `json:"labels,omitempty"`
	Owners        *[]string `json:"owners,omitempty"`
	Assignees     *[]string `json:"assignees,omitempty"`
	Workspace     *string   `json:"workspace,omitempty"`
	AgentsFile    *string   `json:"agentsFile,omitempty"`
	AuthoringRef  *string   `json:"authoringRef,omitempty"`
}

type CreateMilestoneRequest struct {
	ID          string `json:"id,omitempty"`
	Slug        string `json:"slug,omitempty"`
	Title       string `json:"title"`
	State       string `json:"state,omitempty"`
	StartDate   string `json:"startDate,omitempty"`
	DueDate     string `json:"dueDate,omitempty"`
	Description string `json:"description,omitempty"`
}

type PatchMilestoneRequest struct {
	Slug        *string `json:"slug,omitempty"`
	Title       *string `json:"title,omitempty"`
	State       *string `json:"state,omitempty"`
	StartDate   *string `json:"startDate,omitempty"`
	DueDate     *string `json:"dueDate,omitempty"`
	Description *string `json:"description,omitempty"`
}

type SyncPlanRequest struct {
	Remote  string `json:"remote,omitempty"`
	Offline bool   `json:"offline,omitempty"`
	Full    bool   `json:"full,omitempty"`
}

type SyncPlanResponse struct {
	Revision    uint64                           `json:"revision"`
	Remote      string                           `json:"remote"`
	Plan        portfoliosync.Plan               `json:"plan"`
	Milestones  []portfoliosync.Change           `json:"milestones"`
	Collections []portfoliosync.CollectionChange `json:"collections,omitempty"`
}

type SyncApplyRequest struct {
	Remote                string                                        `json:"remote,omitempty"`
	ConflictPolicy        portfoliosync.ConflictPolicy                  `json:"conflictPolicy,omitempty"`
	ConflictOverrides     map[string]portfoliosync.ConflictPolicy       `json:"conflictOverrides,omitempty"`
	Source                portfoliosync.SyncSource                      `json:"source,omitempty"`
	SourceOverrides       map[string]portfoliosync.SyncSource           `json:"sourceOverrides,omitempty"`
	DependencyResolutions map[string]portfoliosync.DependencyResolution `json:"dependencyResolutions,omitempty"`
	ItemIDs               []string                                      `json:"itemIds,omitempty"`
}

type ImportIssueRef struct {
	Project string `json:"project"`
	IID     string `json:"iid"`
}

type ImportIssuesRequest struct {
	Remote string           `json:"remote,omitempty"`
	Update *bool            `json:"update,omitempty"`
	Items  []ImportIssueRef `json:"items"`
}

type ImportEpicRef struct {
	IID string `json:"iid"`
}

type ImportEpicsRequest struct {
	Remote       string          `json:"remote,omitempty"`
	Update       *bool           `json:"update,omitempty"`
	WithChildren bool            `json:"withChildren,omitempty"`
	Items        []ImportEpicRef `json:"items"`
}

type ImportProjectRef struct {
	Path string `json:"path"`
}

type ImportProjectsRequest struct {
	Remote              string             `json:"remote,omitempty"`
	Update              *bool              `json:"update,omitempty"`
	ImportIssues        *bool              `json:"importIssues,omitempty"`
	RefreshIssues       *bool              `json:"refreshIssues,omitempty"`
	IncludeClosedIssues *bool              `json:"includeClosedIssues,omitempty"`
	Items               []ImportProjectRef `json:"items"`
}

type ImportMilestoneRef struct {
	IID string `json:"iid"`
}

type ImportMilestonesRequest struct {
	Remote              string               `json:"remote,omitempty"`
	Update              *bool                `json:"update,omitempty"`
	ImportIssues        *bool                `json:"importIssues,omitempty"`
	RefreshIssues       *bool                `json:"refreshIssues,omitempty"`
	IncludeClosedIssues *bool                `json:"includeClosedIssues,omitempty"`
	Items               []ImportMilestoneRef `json:"items"`
}

type ImportBatchResult struct {
	Imported int               `json:"imported"`
	Updated  int               `json:"updated"`
	Skipped  int               `json:"skipped"`
	Failed   int               `json:"failed"`
	Items    []ImportResultDTO `json:"items,omitempty"`
	Errors   []ImportErrorDTO  `json:"errors,omitempty"`
}

type ImportResultDTO struct {
	Kind     domain.Kind `json:"kind"`
	Action   string      `json:"action"`
	RemoteID string      `json:"remoteId,omitempty"`
	LocalID  string      `json:"localId,omitempty"`
	Title    string      `json:"title"`
	Path     string      `json:"path,omitempty"`
}

type ImportErrorDTO struct {
	Reference string `json:"reference"`
	Error     string `json:"error"`
}

type ImportFieldDiffDTO struct {
	Field  string `json:"field"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

type RemoteDTO struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	URL       string `json:"url,omitempty"`
	GroupPath string `json:"groupPath,omitempty"`
	Active    bool   `json:"active"`
}

type RemoteIssueDTO struct {
	ID            string               `json:"id"`
	IID           string               `json:"iid"`
	Title         string               `json:"title"`
	State         string               `json:"state"`
	CreatedAt     time.Time            `json:"createdAt"`
	UpdatedAt     time.Time            `json:"updatedAt"`
	WebURL        string               `json:"webUrl,omitempty"`
	Labels        []string             `json:"labels,omitempty"`
	ProjectPath   string               `json:"projectPath"`
	ProjectName   string               `json:"projectName,omitempty"`
	ProjectID     string               `json:"projectId,omitempty"`
	Mapped        bool                 `json:"mapped"`
	Imported      bool                 `json:"imported"`
	LocalID       string               `json:"localId,omitempty"`
	ImportStatus  string               `json:"importStatus"`
	BlockedReason string               `json:"blockedReason,omitempty"`
	Diffs         []ImportFieldDiffDTO `json:"diffs,omitempty"`
}

type RemoteEpicDTO struct {
	ID           string               `json:"id"`
	IID          string               `json:"iid"`
	Title        string               `json:"title"`
	State        string               `json:"state"`
	CreatedAt    time.Time            `json:"createdAt"`
	UpdatedAt    time.Time            `json:"updatedAt"`
	WebURL       string               `json:"webUrl,omitempty"`
	Imported     bool                 `json:"imported"`
	LocalID      string               `json:"localId,omitempty"`
	ImportStatus string               `json:"importStatus"`
	Diffs        []ImportFieldDiffDTO `json:"diffs,omitempty"`
}

type RemoteProjectDTO struct {
	ID                int                  `json:"id"`
	Name              string               `json:"name"`
	Path              string               `json:"path"`
	PathWithNamespace string               `json:"pathWithNamespace"`
	Description       string               `json:"description,omitempty"`
	WebURL            string               `json:"webUrl,omitempty"`
	LastActivityAt    time.Time            `json:"lastActivityAt,omitempty"`
	Imported          bool                 `json:"imported"`
	LocalID           string               `json:"localId,omitempty"`
	ImportStatus      string               `json:"importStatus"`
	Diffs             []ImportFieldDiffDTO `json:"diffs,omitempty"`
}

type RemoteMilestoneDTO struct {
	ID           int                  `json:"id"`
	IID          int                  `json:"iid"`
	Title        string               `json:"title"`
	Description  string               `json:"description,omitempty"`
	State        string               `json:"state"`
	StartDate    string               `json:"startDate,omitempty"`
	DueDate      string               `json:"dueDate,omitempty"`
	WebURL       string               `json:"webUrl,omitempty"`
	UpdatedAt    string               `json:"updatedAt,omitempty"`
	Imported     bool                 `json:"imported"`
	LocalID      string               `json:"localId,omitempty"`
	ImportStatus string               `json:"importStatus"`
	Diffs        []ImportFieldDiffDTO `json:"diffs,omitempty"`
}

type RemoteListResponse[T any] struct {
	Items       []T    `json:"items"`
	HasNextPage bool   `json:"hasNextPage"`
	EndCursor   string `json:"endCursor,omitempty"`
}
