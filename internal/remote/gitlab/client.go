package gitlab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

type Client struct {
	baseURL  string
	token    string
	http     *http.Client
	debug    bool
	debugOut io.Writer

	requestSeq uint64
	debugMu    sync.Mutex
}

var (
	defaultDebugMu  sync.RWMutex
	defaultDebug    bool
	defaultDebugOut io.Writer = io.Discard
)

// SetDefaultDebug configures request/response tracing for subsequently created
// GitLab clients. It is intended for TUI diagnostics so clients created inside
// sync/import layers inherit the same log destination.
func SetDefaultDebug(enabled bool, out io.Writer) {
	defaultDebugMu.Lock()
	defer defaultDebugMu.Unlock()
	defaultDebug = enabled
	if out == nil {
		defaultDebugOut = io.Discard
	} else {
		defaultDebugOut = out
	}
}

type Assignee struct {
	Username string
	Name     string
}

type WorkItem struct {
	ID              string
	IID             string
	Kind            domain.Kind
	Title           string
	Description     string
	State           string
	StatusID        string
	Status          string
	Weight          *int
	CreatedAt       time.Time
	UpdatedAt       time.Time
	WebURL          string
	LabelIDs        []string
	Labels          []string
	Assignees       []string
	AssigneeDetails []Assignee
	ParentID        string
	MilestoneID     string
	MilestoneTitle  string
	NamespacePath   string
	ChildrenIDs     []string
	// ChildrenHasMore reports that ChildrenIDs holds only the first page;
	// Children returns them all.
	ChildrenHasMore bool
}

func New(remote config.Remote) (*Client, error) {
	token := strings.TrimSpace(os.Getenv(remote.TokenEnv))
	if remote.TokenEnv == "" {
		return nil, fmt.Errorf("gitlab remote token_env is not configured")
	}
	if token == "" {
		return nil, fmt.Errorf("environment variable %s is empty", remote.TokenEnv)
	}
	return NewWithHTTP(remote.URL, token, newHTTPClient())
}

func NewWithHTTP(baseURL, token string, hc *http.Client) (*Client, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil, fmt.Errorf("gitlab remote url is required")
	}
	if _, err := url.ParseRequestURI(baseURL); err != nil {
		return nil, fmt.Errorf("invalid gitlab url: %w", err)
	}
	if hc == nil {
		hc = newHTTPClient()
	}
	defaultDebugMu.RLock()
	debug, debugOut := defaultDebug, defaultDebugOut
	defaultDebugMu.RUnlock()
	return &Client{baseURL: baseURL, token: token, http: hc, debug: debug, debugOut: debugOut}, nil
}

// SetGraphQLDebug enables GraphQL request/response logging. Authentication
// headers are never included in the debug output.
func (c *Client) SetGraphQLDebug(enabled bool, out io.Writer) {
	c.debug = enabled
	if out != nil {
		c.debugOut = out
	}
}

type gqlRequest struct {
	Query     string `json:"query"`
	Variables any    `json:"variables,omitempty"`
}

type gqlEnvelope struct {
	Data   json.RawMessage `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (c *Client) graphql(ctx context.Context, query string, variables any, out any) error {
	body, err := json.Marshal(gqlRequest{Query: query, Variables: variables})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("PRIVATE-TOKEN", c.token)
	resp, err := c.do(req, body, "graphql")
	if err != nil {
		return fmt.Errorf("gitlab graphql: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitlab graphql: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}
	var env gqlEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("decode gitlab graphql response: %w", err)
	}
	if len(env.Errors) > 0 {
		msgs := make([]string, 0, len(env.Errors))
		for _, e := range env.Errors {
			msgs = append(msgs, e.Message)
		}
		return fmt.Errorf("gitlab graphql: %w", &APIError{StatusCode: resp.StatusCode, GraphQL: true, Message: strings.Join(msgs, "; ")})
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode gitlab graphql data: %w", err)
		}
	}
	return nil
}

func (c *Client) do(req *http.Request, payload []byte, transport string) (*http.Response, error) {
	requestID := atomic.AddUint64(&c.requestSeq, 1)
	if c.debug {
		c.debugWireRequest(requestID, transport, req, payload)
	}

	resp, err := c.http.Do(req)
	for attempt := 0; attempt < maxRateLimitRetries && rateLimited(resp, err) && replayable(req); attempt++ {
		delay := retryAfter(resp, attempt, time.Now())
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorDetailBytes))
		_ = resp.Body.Close()
		timer := time.NewTimer(delay)
		select {
		case <-req.Context().Done():
			timer.Stop()
			return nil, req.Context().Err()
		case <-timer.C:
		}
		retry := req.Clone(req.Context())
		if req.GetBody != nil {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, bodyErr
			}
			retry.Body = body
		}
		if c.debug {
			c.debugWireRequest(requestID, transport, retry, payload)
		}
		resp, err = c.http.Do(retry)
	}
	if err != nil {
		if c.debug {
			c.debugWireError(requestID, transport, req, err)
		}
		return nil, err
	}
	resp.Body = limitResponseBody(resp.Body)

	if !c.debug {
		return resp, nil
	}

	raw, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		c.debugWireError(requestID, transport, req, readErr)
		return nil, readErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	c.debugWireResponse(requestID, transport, req, resp.StatusCode, raw)
	return resp, nil
}

func (c *Client) debugWireRequest(requestID uint64, transport string, req *http.Request, payload []byte) {
	out := c.debugOut
	if out == nil {
		out = io.Discard
	}

	var block bytes.Buffer
	fmt.Fprintf(&block, "level=DEBUG component=gitlab event=request_begin request_id=%d transport=%s method=%s url=%q\n",
		requestID, transport, req.Method, req.URL.String())
	if len(payload) == 0 {
		block.WriteString("payload: <empty>\n")
	} else {
		block.WriteString("payload:\n")
		var pretty bytes.Buffer
		if json.Indent(&pretty, payload, "", "  ") == nil {
			block.Write(pretty.Bytes())
			block.WriteByte('\n')
		} else {
			block.Write(payload)
			block.WriteByte('\n')
		}
	}
	fmt.Fprintf(&block, "level=DEBUG component=gitlab event=request_end request_id=%d\n", requestID)

	c.debugMu.Lock()
	_, _ = out.Write(block.Bytes())
	c.debugMu.Unlock()
}

func (c *Client) debugWireResponse(requestID uint64, transport string, req *http.Request, status int, payload []byte) {
	out := c.debugOut
	if out == nil {
		out = io.Discard
	}

	var block bytes.Buffer
	fmt.Fprintf(&block, "level=DEBUG component=gitlab event=response_begin request_id=%d transport=%s method=%s url=%q http_status=%d\n",
		requestID, transport, req.Method, req.URL.String(), status)
	if len(payload) == 0 {
		block.WriteString("payload: <empty>\n")
	} else {
		block.WriteString("payload:\n")
		var pretty bytes.Buffer
		if json.Indent(&pretty, payload, "", "  ") == nil {
			block.Write(pretty.Bytes())
			block.WriteByte('\n')
		} else {
			block.Write(payload)
			block.WriteByte('\n')
		}
	}
	fmt.Fprintf(&block, "level=DEBUG component=gitlab event=response_end request_id=%d http_status=%d\n", requestID, status)

	c.debugMu.Lock()
	_, _ = out.Write(block.Bytes())
	c.debugMu.Unlock()
}

func (c *Client) debugWireError(requestID uint64, transport string, req *http.Request, err error) {
	out := c.debugOut
	if out == nil {
		out = io.Discard
	}
	var block bytes.Buffer
	fmt.Fprintf(&block, "level=DEBUG component=gitlab event=transport_error request_id=%d transport=%s method=%s url=%q error=%q\n",
		requestID, transport, req.Method, req.URL.String(), err.Error())
	c.debugMu.Lock()
	_, _ = out.Write(block.Bytes())
	c.debugMu.Unlock()
}

func (c *Client) debugGraphQLRequest(query string, variables any, payload []byte) {
	out := c.debugOut
	if out == nil {
		out = io.Discard
	}
	fmt.Fprintln(out, "\nlevel=DEBUG component=gitlab transport=graphql direction=request")
	fmt.Fprintln(out, "payload:")
	var pretty bytes.Buffer
	if json.Indent(&pretty, payload, "", "  ") == nil {
		fmt.Fprintln(out, pretty.String())
	} else {
		fmt.Fprintln(out, string(payload))
	}
	fmt.Fprintln(out, "query:")
	fmt.Fprintln(out, strings.TrimSpace(query))
	if variables != nil {
		if raw, err := json.MarshalIndent(variables, "", "  "); err == nil {
			fmt.Fprintln(out, "variables:")
			fmt.Fprintln(out, string(raw))
		}
	}
	fmt.Fprintln(out, "level=DEBUG component=gitlab transport=graphql direction=request_end")
}

func (c *Client) debugGraphQLResponse(status int, raw []byte) {
	out := c.debugOut
	if out == nil {
		out = os.Stderr
	}
	fmt.Fprintf(out, "level=DEBUG component=gitlab transport=graphql direction=response http_status=%d\n", status)
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		fmt.Fprintln(out, pretty.String())
	} else {
		fmt.Fprintln(out, strings.TrimSpace(string(raw)))
	}
	fmt.Fprintln(out, "level=DEBUG component=gitlab transport=graphql direction=response_end")
}

func (c *Client) WorkItemTypeID(ctx context.Context, namespacePath string, kind domain.Kind) (string, error) {
	q := operationDocument(OpWorkItemTypes)
	var data struct {
		Namespace *struct {
			WorkItemTypes struct {
				Nodes []struct{ ID, Name string } `json:"nodes"`
			} `json:"workItemTypes"`
		} `json:"namespace"`
	}
	if err := c.graphql(ctx, q, map[string]any{"path": namespacePath}, &data); err != nil {
		return "", err
	}
	if data.Namespace == nil {
		return "", &NotFoundError{Kind: "namespace", Name: namespacePath}
	}
	want := "Issue"
	if kind == domain.KindEpic {
		want = "Epic"
	}
	for _, n := range data.Namespace.WorkItemTypes.Nodes {
		if strings.EqualFold(n.Name, want) {
			return n.ID, nil
		}
	}
	return "", &NotFoundError{Kind: "work item type", Name: want, Scope: fmt.Sprintf("namespace %q", namespacePath)}
}

func (c *Client) Get(ctx context.Context, id string) (WorkItem, error) {
	q := operationDocument(OpWorkItem)
	var data struct {
		WorkItem *gqlWorkItem `json:"workItem"`
	}
	if err := c.graphql(ctx, q, map[string]any{"id": id}, &data); err != nil {
		return WorkItem{}, err
	}
	if data.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("gitlab work item %q not found", id)
	}
	return convertWorkItem(data.WorkItem), nil
}

const (
	workItemSummaryBatchMaxItems = 50
	workItemDetailBatchMaxItems  = 4
	// Member reads have one connection (children) instead of the three of a
	// detail read, so they fit more items per query; GitLab complexity
	// errors still split a batch automatically.
	workItemMemberBatchMaxItems = 20
	workItemBatchMaxQuery       = 48 * 1024
	workItemBatchConcurrency    = 4
)

const workItemSummaryGraphQLFields = `
        id iid title state updatedAt webUrl
        namespace { fullPath }
        workItemType { name }
        widgets {
          ... on WorkItemWidgetStatus { status { id name } }
        }`

// workItemMemberGraphQLFields is what tracked collection discovery needs:
// identity, kind, state and the first page of children, so a hierarchy can
// be walked one level per batch instead of one request per work item.
const workItemMemberGraphQLFields = `
        id iid title state updatedAt webUrl
        namespace { fullPath }
        workItemType { name }
        widgets {
          ... on WorkItemWidgetHierarchy { children(first: 100) { pageInfo { hasNextPage } nodes { id } } }
        }`

const workItemGraphQLFields = `
        id iid title state createdAt updatedAt webUrl
        namespace { fullPath }
        workItemType { name }
        widgets {
          ... on WorkItemWidgetDescription { description }
          ... on WorkItemWidgetLabels { labels { nodes { id title } } }
          ... on WorkItemWidgetAssignees { assignees { nodes { username name } } }
          ... on WorkItemWidgetHierarchy { parent { id } children { nodes { id } } }
          ... on WorkItemWidgetMilestone { milestone { id title } }
          ... on WorkItemWidgetStatus { status { id name } }
          ... on WorkItemWidgetWeight { weight }
        }`

func buildWorkItemBatchQuery(ids []string, fields string) (string, map[string]any) {
	var query strings.Builder
	query.WriteString("query ")
	query.WriteString(string(batchOperationName(fields)))
	query.WriteString("(")
	variables := make(map[string]any, len(ids))
	for i, id := range ids {
		if i > 0 {
			query.WriteString(", ")
		}
		name := "id" + strconv.Itoa(i)
		query.WriteString("$")
		query.WriteString(name)
		query.WriteString(": WorkItemID!")
		variables[name] = id
	}
	query.WriteString(") {")
	for i := range ids {
		alias := "w" + strconv.Itoa(i)
		name := "id" + strconv.Itoa(i)
		query.WriteString("\n  ")
		query.WriteString(alias)
		query.WriteString(": workItem(id: $")
		query.WriteString(name)
		query.WriteString(") {")
		query.WriteString(fields)
		query.WriteString("\n  }")
	}
	query.WriteString("\n}")
	return query.String(), variables
}

func workItemBatchChunks(ids []string, fields string, maxItems int) [][]string {
	var chunks [][]string
	for start := 0; start < len(ids); {
		end := start
		for end < len(ids) && end-start < maxItems {
			query, _ := buildWorkItemBatchQuery(ids[start:end+1], fields)
			if len(query) > workItemBatchMaxQuery && end > start {
				break
			}
			end++
		}
		if end == start {
			end++
		}
		chunks = append(chunks, ids[start:end])
		start = end
	}
	return chunks
}

func isBatchLimitError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "query too large") || strings.Contains(msg, "http 422") {
		return true
	}
	return strings.Contains(msg, "complexity") &&
		(strings.Contains(msg, "exceed") || strings.Contains(msg, "maximum") || strings.Contains(msg, "max complexity") || strings.Contains(msg, "limit"))
}

// IsMissingWorkItemError reports GitLab's specific inaccessible/missing work-item response.
// It does not prove deletion: permission changes can produce the same response.
func IsMissingWorkItemError(err error) bool {
	return isMissingWorkItemError(err)
}

func isMissingWorkItemError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "resource that you are attempting to access does not exist") ||
		strings.Contains(msg, "work item does not exist")
}

func uniqueWorkItemIDs(ids []string) []string {
	unique := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	return unique
}

func (c *Client) getManyWithFields(ctx context.Context, ids []string, fields string, maxItems int) (map[string]WorkItem, error) {
	unique := uniqueWorkItemIDs(ids)
	result := make(map[string]WorkItem, len(unique))
	if len(unique) == 0 {
		return result, nil
	}

	var fetch func([]string) (map[string]WorkItem, error)
	fetch = func(chunk []string) (map[string]WorkItem, error) {
		query, variables := buildWorkItemBatchQuery(chunk, fields)
		var raw map[string]json.RawMessage
		if err := c.graphql(ctx, query, variables, &raw); err != nil {
			if (isBatchLimitError(err) || isMissingWorkItemError(err)) && len(chunk) > 1 {
				mid := len(chunk) / 2
				left, leftErr := fetch(chunk[:mid])
				if leftErr != nil {
					return nil, leftErr
				}
				right, rightErr := fetch(chunk[mid:])
				if rightErr != nil {
					return nil, rightErr
				}
				for id, item := range right {
					left[id] = item
				}
				return left, nil
			}
			if isMissingWorkItemError(err) && len(chunk) == 1 {
				// GitLab reports a missing or inaccessible aliased work item as a
				// top-level GraphQL error. Treat the isolated item like a null result
				// so callers can mark only its local counterpart as blocked.
				return map[string]WorkItem{}, nil
			}
			return nil, fmt.Errorf("batch read GitLab work items (%d items, %d-byte query): %w", len(chunk), len(query), err)
		}

		out := make(map[string]WorkItem, len(chunk))
		for i, requestedID := range chunk {
			alias := "w" + strconv.Itoa(i)
			payload, ok := raw[alias]
			if !ok || string(payload) == "null" {
				continue
			}
			var item gqlWorkItem
			if err := json.Unmarshal(payload, &item); err != nil {
				return nil, fmt.Errorf("decode batched work item %s: %w", requestedID, err)
			}
			out[requestedID] = convertWorkItem(&item)
		}
		return out, nil
	}

	chunks := workItemBatchChunks(unique, fields, maxItems)
	type chunkResult struct {
		items map[string]WorkItem
		size  int
		err   error
	}
	jobs := make(chan []string)
	results := make(chan chunkResult, len(chunks))
	workers := workItemBatchConcurrency
	if workers > len(chunks) {
		workers = len(chunks)
	}
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for chunk := range jobs {
				items, err := fetch(chunk)
				results <- chunkResult{items: items, size: len(chunk), err: err}
			}
		}()
	}
	go func() {
		for _, chunk := range chunks {
			jobs <- chunk
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()

	progress := batchProgress(ctx)
	done := 0
	for r := range results {
		if r.err != nil {
			return nil, r.err
		}
		for id, item := range r.items {
			result[id] = item
		}
		done += r.size
		if progress != nil {
			progress(done, len(unique))
		}
	}
	return result, nil
}

// GetManySummary performs a low-complexity read suitable for checking whether
// a linked item changed remotely. Expensive connection widgets are omitted.
func (c *Client) GetManySummary(ctx context.Context, ids []string) (map[string]WorkItem, error) {
	return c.getManyWithFields(ctx, ids, workItemSummaryGraphQLFields, workItemSummaryBatchMaxItems)
}

// GetManyMembers loads what collection discovery needs for each work item,
// including the first page of its children (see ChildrenHasMore).
func (c *Client) GetManyMembers(ctx context.Context, ids []string) (map[string]WorkItem, error) {
	return c.getManyWithFields(ctx, ids, workItemMemberGraphQLFields, workItemMemberBatchMaxItems)
}

// GetManyDetails loads full reconciliation fields only for candidate items that
// actually need a diff, pull, conflict resolution or update.
func (c *Client) GetManyDetails(ctx context.Context, ids []string) (map[string]WorkItem, error) {
	return c.getManyWithFields(ctx, ids, workItemGraphQLFields, workItemDetailBatchMaxItems)
}

// GetMany remains as the full-detail compatibility entry point.
func (c *Client) GetMany(ctx context.Context, ids []string) (map[string]WorkItem, error) {
	return c.GetManyDetails(ctx, ids)
}

// GetByIID loads a work item from a namespace by its IID. For epics the
// namespace is the configured group_path; for issues it is the GitLab project
// full path.
func (c *Client) GetByIID(ctx context.Context, namespacePath, iid string) (WorkItem, error) {
	q := operationDocument(OpWorkItemByIID)
	var data struct {
		Namespace *struct {
			WorkItem *gqlWorkItem `json:"workItem"`
		} `json:"namespace"`
	}
	if err := c.graphql(ctx, q, map[string]any{"path": namespacePath, "iid": iid}, &data); err != nil {
		return WorkItem{}, err
	}
	if data.Namespace == nil {
		return WorkItem{}, fmt.Errorf("gitlab namespace %q not found", namespacePath)
	}
	if data.Namespace.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("gitlab work item !%s not found in namespace %q", iid, namespacePath)
	}
	return convertWorkItem(data.Namespace.WorkItem), nil
}

type gqlWorkItem struct {
	ID, IID, Title, State, CreatedAt, UpdatedAt, WebURL string
	Namespace                                           struct {
		FullPath string `json:"fullPath"`
	} `json:"namespace"`
	WorkItemType struct {
		Name string `json:"name"`
	} `json:"workItemType"`
	Widgets []struct {
		Description *string `json:"description"`
		Labels      *struct {
			Nodes []struct{ ID, Title string } `json:"nodes"`
		} `json:"labels"`
		Assignees *struct {
			Nodes []struct {
				Username string `json:"username"`
				Name     string `json:"name"`
			} `json:"nodes"`
		} `json:"assignees"`
		Parent *struct {
			ID string `json:"id"`
		} `json:"parent"`
		Children *struct {
			Nodes []struct {
				ID string `json:"id"`
			} `json:"nodes"`
			PageInfo struct {
				HasNextPage bool `json:"hasNextPage"`
			} `json:"pageInfo"`
		} `json:"children"`
		Milestone *struct{ ID, Title string } `json:"milestone"`
		Status    *struct{ ID, Name string }  `json:"status"`
		Weight    *int                        `json:"weight"`
	} `json:"widgets"`
}

func convertWorkItem(raw *gqlWorkItem) WorkItem {
	created, _ := time.Parse(time.RFC3339, raw.CreatedAt)
	updated, _ := time.Parse(time.RFC3339, raw.UpdatedAt)
	kind := domain.KindIssue
	if strings.EqualFold(raw.WorkItemType.Name, "Epic") {
		kind = domain.KindEpic
	}
	wi := WorkItem{
		ID: raw.ID, IID: raw.IID, Kind: kind, Title: raw.Title,
		State: raw.State, CreatedAt: created, UpdatedAt: updated, WebURL: raw.WebURL, NamespacePath: raw.Namespace.FullPath,
	}
	for _, w := range raw.Widgets {
		if w.Description != nil {
			wi.Description = *w.Description
		}
		if w.Labels != nil {
			for _, n := range w.Labels.Nodes {
				wi.LabelIDs = append(wi.LabelIDs, n.ID)
				wi.Labels = append(wi.Labels, n.Title)
			}
		}
		if w.Assignees != nil {
			for _, n := range w.Assignees.Nodes {
				wi.Assignees = append(wi.Assignees, n.Username)
				wi.AssigneeDetails = append(wi.AssigneeDetails, Assignee{Username: n.Username, Name: n.Name})
			}
		}
		if w.Parent != nil {
			wi.ParentID = w.Parent.ID
		}
		if w.Children != nil {
			for _, child := range w.Children.Nodes {
				wi.ChildrenIDs = append(wi.ChildrenIDs, child.ID)
			}
			wi.ChildrenHasMore = w.Children.PageInfo.HasNextPage
		}
		if w.Milestone != nil {
			wi.MilestoneID = w.Milestone.ID
			wi.MilestoneTitle = w.Milestone.Title
		}
		if w.Status != nil {
			wi.StatusID = w.Status.ID
			wi.Status = w.Status.Name
		}
		if w.Weight != nil {
			weight := *w.Weight
			wi.Weight = &weight
		}
	}
	sort.Strings(wi.Labels)
	sort.Strings(wi.Assignees)
	sort.Slice(wi.AssigneeDetails, func(i, j int) bool {
		return strings.ToLower(wi.AssigneeDetails[i].Username) < strings.ToLower(wi.AssigneeDetails[j].Username)
	})
	return wi
}

// Children returns all direct child work item IDs, following the GraphQL
// connection pagination used by the hierarchy widget.
func (c *Client) Children(ctx context.Context, id string) ([]string, error) {
	q := operationDocument(OpWorkItemChildren)
	var out []string
	var after any
	for {
		var data struct {
			WorkItem *struct {
				Widgets []struct {
					Children *struct {
						Nodes    []struct{ ID string } `json:"nodes"`
						PageInfo struct {
							HasNextPage bool    `json:"hasNextPage"`
							EndCursor   *string `json:"endCursor"`
						} `json:"pageInfo"`
					} `json:"children"`
				} `json:"widgets"`
			} `json:"workItem"`
		}
		if err := c.graphql(ctx, q, map[string]any{"id": id, "after": after}, &data); err != nil {
			return nil, err
		}
		if data.WorkItem == nil {
			return nil, fmt.Errorf("gitlab work item %q not found", id)
		}
		hasNext := false
		var endCursor *string
		for _, widget := range data.WorkItem.Widgets {
			if widget.Children == nil {
				continue
			}
			for _, child := range widget.Children.Nodes {
				out = append(out, child.ID)
			}
			hasNext = widget.Children.PageInfo.HasNextPage
			endCursor = widget.Children.PageInfo.EndCursor
		}
		if !hasNext {
			break
		}
		if endCursor == nil || *endCursor == "" {
			return nil, fmt.Errorf("GitLab hierarchy pagination returned hasNextPage without endCursor for %s", id)
		}
		after = *endCursor
	}
	return out, nil
}

type CreateInput struct {
	NamespacePath string
	TypeID        string
	Item          *domain.WorkItem
	ParentID      string
	LabelIDs      []string
	AssigneeIDs   []string
	MilestoneID   string
}

func buildWorkItemCreateInput(in CreateInput) map[string]any {
	input := map[string]any{
		"namespacePath":  in.NamespacePath,
		"workItemTypeId": in.TypeID,
		"title":          in.Item.Title,
	}
	input["descriptionWidget"] = map[string]any{"description": in.Item.Description}
	if in.ParentID != "" {
		input["hierarchyWidget"] = map[string]any{"parentId": in.ParentID}
	}
	if len(in.LabelIDs) > 0 {
		input["labelsWidget"] = map[string]any{"labelIds": in.LabelIDs}
	}
	if len(in.AssigneeIDs) > 0 {
		input["assigneesWidget"] = map[string]any{"assigneeIds": in.AssigneeIDs}
	}
	if in.MilestoneID != "" {
		input["milestoneWidget"] = map[string]any{"milestoneId": in.MilestoneID}
	}
	if in.Item.Weight != nil {
		input["weightWidget"] = map[string]any{"weight": *in.Item.Weight}
	}
	return input
}

func (c *Client) Create(ctx context.Context, in CreateInput) (WorkItem, error) {
	q := operationDocument(OpCreateWorkItem)
	input := buildWorkItemCreateInput(in)

	var data struct {
		WorkItemCreate struct {
			WorkItem *gqlWorkItem `json:"workItem"`
			Errors   []string     `json:"errors"`
		} `json:"workItemCreate"`
	}
	if err := c.graphql(ctx, q, map[string]any{"input": input}, &data); err != nil {
		return WorkItem{}, err
	}
	if len(data.WorkItemCreate.Errors) > 0 {
		return WorkItem{}, &MutationError{Operation: "create work item", Messages: data.WorkItemCreate.Errors}
	}
	if data.WorkItemCreate.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("create work item: GitLab returned no work item")
	}
	return convertWorkItem(data.WorkItemCreate.WorkItem), nil
}

type UpdateInput struct {
	Title       *string
	Description *string

	ParentID       *string
	AddLabelIDs    []string
	RemoveLabelIDs []string

	AssigneeIDs  []string
	SetAssignees bool

	StateEvent  string
	MilestoneID *string
	StatusID    *string
	Weight      *int
	SetWeight   bool
}

func buildWorkItemUpdateInput(remoteID string, in UpdateInput) map[string]any {
	input := map[string]any{"id": remoteID}

	if in.Title != nil {
		input["title"] = *in.Title
	}
	if in.Description != nil {
		input["descriptionWidget"] = map[string]any{"description": *in.Description}
	}
	// GitLab rejects updates that combine stateEvent and statusWidget. A custom
	// status already carries the lifecycle category that determines open/closed,
	// so prefer it when both local fields changed during the same sync.
	if in.StateEvent != "" && (in.StatusID == nil || strings.TrimSpace(*in.StatusID) == "") {
		input["stateEvent"] = in.StateEvent
	}
	if in.ParentID != nil {
		if *in.ParentID == "" {
			input["hierarchyWidget"] = map[string]any{"parentId": nil}
		} else {
			input["hierarchyWidget"] = map[string]any{"parentId": *in.ParentID}
		}
	}
	if len(in.AddLabelIDs) > 0 || len(in.RemoveLabelIDs) > 0 {
		labels := map[string]any{}
		if len(in.AddLabelIDs) > 0 {
			labels["addLabelIds"] = in.AddLabelIDs
		}
		if len(in.RemoveLabelIDs) > 0 {
			labels["removeLabelIds"] = in.RemoveLabelIDs
		}
		input["labelsWidget"] = labels
	}
	if in.SetAssignees {
		input["assigneesWidget"] = map[string]any{"assigneeIds": in.AssigneeIDs}
	}
	if in.MilestoneID != nil {
		if *in.MilestoneID == "" {
			input["milestoneWidget"] = map[string]any{"milestoneId": nil}
		} else {
			input["milestoneWidget"] = map[string]any{"milestoneId": *in.MilestoneID}
		}
	}
	if in.SetWeight {
		var weight any
		if in.Weight != nil {
			weight = *in.Weight
		}
		input["weightWidget"] = map[string]any{"weight": weight}
	}
	return input
}

func (c *Client) buildStatusWidgetInput(ctx context.Context, statusID string) (map[string]any, error) {
	return map[string]any{"status": statusID}, nil
}

type statusInputField struct {
	Name string `json:"name"`
}

func chooseStatusInputField(fields []statusInputField) string {
	present := map[string]bool{}
	for _, field := range fields {
		present[field.Name] = true
	}
	for _, candidate := range []string{"status", "statusId", "name"} {
		if present[candidate] {
			return candidate
		}
	}
	return ""
}

func (c *Client) Update(ctx context.Context, remoteID string, in UpdateInput) (WorkItem, error) {
	q := operationDocument(OpUpdateWorkItem)

	input := buildWorkItemUpdateInput(remoteID, in)
	if in.StatusID != nil && strings.TrimSpace(*in.StatusID) != "" {
		widget, err := c.buildStatusWidgetInput(ctx, *in.StatusID)
		if err != nil {
			return WorkItem{}, err
		}
		input["statusWidget"] = widget
	}

	var data struct {
		WorkItemUpdate struct {
			WorkItem *gqlWorkItem `json:"workItem"`
			Errors   []string     `json:"errors"`
		} `json:"workItemUpdate"`
	}
	if err := c.graphql(ctx, q, map[string]any{"input": input}, &data); err != nil {
		return WorkItem{}, err
	}
	if len(data.WorkItemUpdate.Errors) > 0 {
		return WorkItem{}, &MutationError{Operation: "update work item", Messages: data.WorkItemUpdate.Errors}
	}
	if data.WorkItemUpdate.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("update work item: GitLab returned no work item")
	}
	return convertWorkItem(data.WorkItemUpdate.WorkItem), nil
}

type WorkItemStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

func (c *Client) AllowedStatuses(ctx context.Context) ([]WorkItemStatus, error) {
	q := operationDocument(OpAllowedStatuses)
	var data struct {
		Statuses struct {
			Nodes []WorkItemStatus `json:"nodes"`
		} `json:"workItemAllowedStatuses"`
	}
	if err := c.graphql(ctx, q, nil, &data); err != nil {
		return nil, err
	}
	return data.Statuses.Nodes, nil
}

func (c *Client) ResolveStatus(ctx context.Context, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", nil
	}
	statuses, err := c.AllowedStatuses(ctx)
	if err != nil {
		return "", err
	}
	for _, status := range statuses {
		if strings.EqualFold(status.Name, name) {
			return status.ID, nil
		}
	}
	return "", &NotFoundError{Kind: "work item status", Name: name}
}

const lookupUsersBatchSize = 100

// LookupUsers resolves display metadata for a set of canonical GitLab usernames.
// It intentionally does not change the identity model: callers still persist and
// synchronize usernames, while Name is display-only metadata.
func (c *Client) LookupUsers(ctx context.Context, usernames []string) ([]Assignee, error) {
	unique := make([]string, 0, len(usernames))
	seen := make(map[string]bool, len(usernames))
	for _, username := range usernames {
		username = strings.TrimSpace(username)
		key := strings.ToLower(username)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, username)
	}

	const query = `query PortfolioUsers($usernames: [String!]!) {
	  users(usernames: $usernames, first: 100) {
	    nodes { username name }
	  }
	}`
	byUsername := make(map[string]Assignee, len(unique))
	for start := 0; start < len(unique); start += lookupUsersBatchSize {
		end := start + lookupUsersBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		var data struct {
			Users struct {
				Nodes []struct {
					Username string `json:"username"`
					Name     string `json:"name"`
				} `json:"nodes"`
			} `json:"users"`
		}
		if err := c.graphql(ctx, query, map[string]any{"usernames": unique[start:end]}, &data); err != nil {
			return nil, err
		}
		for _, user := range data.Users.Nodes {
			username := strings.TrimSpace(user.Username)
			if username == "" {
				continue
			}
			byUsername[strings.ToLower(username)] = Assignee{Username: username, Name: strings.TrimSpace(user.Name)}
		}
	}

	out := make([]Assignee, 0, len(byUsername))
	for _, username := range unique {
		if user, ok := byUsername[strings.ToLower(username)]; ok {
			out = append(out, user)
		}
	}
	return out, nil
}

func (c *Client) ResolveUsers(ctx context.Context, usernames []string) ([]string, error) {
	ids := make([]string, 0, len(usernames))
	seen := make(map[string]struct{}, len(usernames))
	for _, u := range usernames {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		key := strings.ToLower(u)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		id, err := c.resolveUser(ctx, u)
		if err != nil {
			return nil, err
		}
		ids = append(ids, "gid://gitlab/User/"+id)
	}
	return ids, nil
}
func (c *Client) resolveUser(ctx context.Context, username string) (string, error) {
	var users []struct {
		ID       int    `json:"id"`
		Username string `json:"username"`
	}
	path := "/api/v4/users?username=" + url.QueryEscape(username)
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &users); err != nil {
		return "", err
	}
	for _, u := range users {
		if strings.EqualFold(u.Username, username) {
			return fmt.Sprint(u.ID), nil
		}
	}
	return "", &NotFoundError{Kind: "user", Name: username}
}

func (c *Client) ResolveLabels(ctx context.Context, targetScope, targetPath string, names []string) ([]string, error) {
	ids := make([]string, 0, len(names))
	for _, name := range names {
		id, err := c.resolveLabel(ctx, targetScope, targetPath, name)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (c *Client) resolveLabel(ctx context.Context, targetScope, targetPath, name string) (string, error) {
	apiScope := "projects"
	if targetScope == "group" {
		apiScope = "groups"
	}
	// search matches substrings, so a short label such as "api" can sit past
	// the first page among "api-gateway", "public-api" and so on.
	base := fmt.Sprintf("/api/v4/%s/%s/labels?search=%s&per_page=100", apiScope, url.PathEscape(targetPath), url.QueryEscape(name))
	// GitLab's search ignores case but label names do not: only an exact
	// match is used. A match differing only by case is reported in the error,
	// since it is almost always the label that was meant.
	similar := ""
	for page, pages := 1, 0; page > 0 && pages < maxLabelSearchPages; pages++ {
		var labels []struct {
			ID    int    `json:"id"`
			Name  string `json:"name"`
			Title string `json:"title"`
		}
		header, err := c.restJSONWithHeader(ctx, http.MethodGet, base+"&page="+strconv.Itoa(page), nil, &labels)
		if err != nil {
			return "", err
		}
		for _, l := range labels {
			n := l.Name
			if n == "" {
				n = l.Title
			}
			if n == name {
				prefix := "ProjectLabel"
				if targetScope == "group" {
					prefix = "GroupLabel"
				}
				return fmt.Sprintf("gid://gitlab/%s/%d", prefix, l.ID), nil
			}
			if similar == "" && strings.EqualFold(n, name) {
				similar = n
			}
		}
		page, _ = strconv.Atoi(strings.TrimSpace(header.Get("X-Next-Page")))
	}
	return "", &NotFoundError{Kind: "label", Name: name, Scope: fmt.Sprintf("%s %q", targetScope, targetPath), SimilarName: similar}
}

// maxLabelSearchPages bounds the label search to 1,000 candidates.
const maxLabelSearchPages = 10

// ListGroupLabels returns the names of the labels usable by the work items of
// a group: its own labels and those of its parent groups.
func (c *Client) ListGroupLabels(ctx context.Context, groupPath string) ([]string, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return nil, fmt.Errorf("GitLab group path is required")
	}
	const perPage = 100
	var names []string
	for page := 1; ; page++ {
		var batch []struct {
			Name string `json:"name"`
		}
		path := fmt.Sprintf("/api/v4/groups/%s/labels?per_page=%d&page=%d", url.PathEscape(groupPath), perPage, page)
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for _, label := range batch {
			names = append(names, label.Name)
		}
		if len(batch) < perPage {
			return names, nil
		}
	}
}

func (c *Client) restJSON(ctx context.Context, method, path string, body any, out any) error {
	_, err := c.restJSONWithHeader(ctx, method, path, body, out)
	return err
}

// restJSONWithHeader is restJSON that also returns the response headers, for
// endpoints paginated with X-Next-Page.
func (c *Client) restJSONWithHeader(ctx context.Context, method, path string, body any, out any) (http.Header, error) {
	var r io.Reader
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = b
		r = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.do(req, payload, "rest")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("gitlab REST: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, err
		}
	}
	return resp.Header, nil
}

type RecentIssue struct {
	ID        int       `json:"id"`
	IID       int       `json:"iid"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	WebURL    string    `json:"web_url"`
	CreatedAt time.Time `json:"created_at"`
}

type RecentEpic struct {
	ID         int       `json:"id"`
	WorkItemID int       `json:"work_item_id"`
	IID        int       `json:"iid"`
	Title      string    `json:"title"`
	State      string    `json:"state"`
	WebURL     string    `json:"web_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// RecentIssues returns the newest issues of one mapped project. The REST list
// endpoint is intentionally used here because the import browser only needs
// summary metadata; the selected item is still imported through WorkItem
// GraphQL so the canonical work-item widgets are preserved.
// RecentWorkItem is the lightweight summary used by the TUI import browser.
// Listing intentionally avoids widgets to keep GraphQL complexity low.
type RecentWorkItem struct {
	ID            string
	IID           string
	Title         string
	State         string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	WebURL        string
	NamespacePath string
	Type          string
}

type RecentIssueSummary struct {
	ID          string
	IID         string
	Title       string
	State       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	WebURL      string
	Labels      []string
	ProjectPath string
	ProjectName string
}

type RecentIssuePage struct {
	Items       []RecentIssueSummary
	HasNextPage bool
	EndCursor   string
}

func (c *Client) RecentGroupIssuesPage(ctx context.Context, groupPath string, limit int, after string) (RecentIssuePage, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return RecentIssuePage{}, fmt.Errorf("GitLab group path is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	pageNumber := 1
	if cursor := strings.TrimSpace(after); cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 1 {
			return RecentIssuePage{}, fmt.Errorf("invalid group issue page cursor %q", after)
		}
		pageNumber = n
	}

	type restIssue struct {
		ID         int64     `json:"id"`
		IID        int       `json:"iid"`
		Title      string    `json:"title"`
		State      string    `json:"state"`
		CreatedAt  time.Time `json:"created_at"`
		UpdatedAt  time.Time `json:"updated_at"`
		WebURL     string    `json:"web_url"`
		Labels     []string  `json:"labels"`
		References struct {
			Full string `json:"full"`
		} `json:"references"`
	}

	path := fmt.Sprintf(
		"/api/v4/groups/%s/issues?order_by=created_at&sort=desc&per_page=%d&page=%d",
		url.PathEscape(groupPath), limit, pageNumber,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return RecentIssuePage{}, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)

	resp, err := c.do(req, nil, "rest")
	if err != nil {
		return RecentIssuePage{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return RecentIssuePage{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RecentIssuePage{}, fmt.Errorf("gitlab REST group issues: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}

	var batch []restIssue
	if err := json.Unmarshal(raw, &batch); err != nil {
		return RecentIssuePage{}, fmt.Errorf("decode GitLab group issues: %w", err)
	}

	result := RecentIssuePage{
		Items: make([]RecentIssueSummary, 0, len(batch)),
	}
	nextPage := strings.TrimSpace(resp.Header.Get("X-Next-Page"))
	if nextPage != "" {
		result.HasNextPage = true
		result.EndCursor = nextPage
	} else if len(batch) == limit {
		// Some reverse proxies strip GitLab's pagination headers. In that case
		// allow one additional page probe instead of silently truncating the
		// browser at exactly one full page.
		result.HasNextPage = true
		result.EndCursor = strconv.Itoa(pageNumber + 1)
	}

	for _, issue := range batch {
		projectPath := projectPathFromIssueReference(issue.References.Full)
		if projectPath == "" {
			projectPath = projectPathFromIssueWebURL(c.baseURL, issue.WebURL)
		}
		projectName := projectPath
		if slash := strings.LastIndex(projectName, "/"); slash >= 0 {
			projectName = projectName[slash+1:]
		}
		result.Items = append(result.Items, RecentIssueSummary{
			ID:          strconv.FormatInt(issue.ID, 10),
			IID:         strconv.Itoa(issue.IID),
			Title:       issue.Title,
			State:       issue.State,
			CreatedAt:   issue.CreatedAt,
			UpdatedAt:   issue.UpdatedAt,
			WebURL:      issue.WebURL,
			Labels:      append([]string(nil), issue.Labels...),
			ProjectPath: projectPath,
			ProjectName: projectName,
		})
	}
	return result, nil
}

func (c *Client) ListProjectIssues(ctx context.Context, projectPath string, includeClosed bool) ([]RecentIssueSummary, error) {
	projectPath = strings.TrimSpace(projectPath)
	if projectPath == "" {
		return nil, fmt.Errorf("GitLab project path is required")
	}
	state := "opened"
	if includeClosed {
		state = "all"
	}
	const perPage = 100
	var all []RecentIssueSummary
	for page := 1; ; page++ {
		path := fmt.Sprintf(
			"/api/v4/projects/%s/issues?state=%s&order_by=created_at&sort=asc&per_page=%d&page=%d",
			url.PathEscape(projectPath), state, perPage, page,
		)
		var batch []struct {
			ID        int64     `json:"id"`
			IID       int       `json:"iid"`
			Title     string    `json:"title"`
			State     string    `json:"state"`
			CreatedAt time.Time `json:"created_at"`
			UpdatedAt time.Time `json:"updated_at"`
		}
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for _, issue := range batch {
			all = append(all, RecentIssueSummary{
				ID:          strconv.FormatInt(issue.ID, 10),
				IID:         strconv.Itoa(issue.IID),
				Title:       issue.Title,
				State:       issue.State,
				CreatedAt:   issue.CreatedAt,
				UpdatedAt:   issue.UpdatedAt,
				ProjectPath: projectPath,
				ProjectName: pathBase(projectPath),
			})
		}
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

func (c *Client) ListGroupMilestoneIssues(ctx context.Context, groupPath, milestoneTitle string, includeClosed bool) ([]RecentIssueSummary, error) {
	groupPath = strings.TrimSpace(groupPath)
	milestoneTitle = strings.TrimSpace(milestoneTitle)
	if groupPath == "" {
		return nil, fmt.Errorf("GitLab group path is required")
	}
	if milestoneTitle == "" {
		return nil, fmt.Errorf("GitLab milestone title is required")
	}
	state := "opened"
	if includeClosed {
		state = "all"
	}
	const perPage = 100
	var all []RecentIssueSummary
	for page := 1; ; page++ {
		path := fmt.Sprintf(
			"/api/v4/groups/%s/issues?state=%s&milestone=%s&order_by=created_at&sort=asc&per_page=%d&page=%d",
			url.PathEscape(groupPath), state, url.QueryEscape(milestoneTitle), perPage, page,
		)
		var batch []struct {
			ID         int64     `json:"id"`
			IID        int       `json:"iid"`
			Title      string    `json:"title"`
			State      string    `json:"state"`
			CreatedAt  time.Time `json:"created_at"`
			UpdatedAt  time.Time `json:"updated_at"`
			WebURL     string    `json:"web_url"`
			References struct {
				Full string `json:"full"`
			} `json:"references"`
		}
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for _, issue := range batch {
			projectPath := projectPathFromIssueReference(issue.References.Full)
			if projectPath == "" {
				projectPath = projectPathFromIssueWebURL(c.baseURL, issue.WebURL)
			}
			all = append(all, RecentIssueSummary{
				ID:          strconv.FormatInt(issue.ID, 10),
				IID:         strconv.Itoa(issue.IID),
				Title:       issue.Title,
				State:       issue.State,
				CreatedAt:   issue.CreatedAt,
				UpdatedAt:   issue.UpdatedAt,
				ProjectPath: projectPath,
				ProjectName: pathBase(projectPath),
			})
		}
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

func pathBase(path string) string {
	path = strings.Trim(strings.TrimSpace(path), "/")
	if idx := strings.LastIndex(path, "/"); idx >= 0 {
		return path[idx+1:]
	}
	return path
}

func projectPathFromIssueReference(full string) string {
	full = strings.TrimSpace(full)
	if full == "" {
		return ""
	}
	idx := strings.LastIndex(full, "#")
	if idx <= 0 {
		return ""
	}
	return strings.TrimSpace(full[:idx])
}

func projectPathFromIssueWebURL(baseURL, webURL string) string {
	webURL = strings.TrimSpace(webURL)
	if webURL == "" {
		return ""
	}
	u, err := url.Parse(webURL)
	if err != nil {
		return ""
	}
	path := strings.Trim(u.Path, "/")
	if base, err := url.Parse(baseURL); err == nil {
		basePath := strings.Trim(base.Path, "/")
		if basePath != "" {
			path = strings.TrimPrefix(path, basePath+"/")
		}
	}
	for _, marker := range []string{"/-/issues/", "/issues/"} {
		if idx := strings.LastIndex(path, marker); idx > 0 {
			return strings.Trim(path[:idx], "/")
		}
	}
	return ""
}

type RecentWorkItemPage struct {
	Items       []RecentWorkItem
	HasNextPage bool
	EndCursor   string
}

func (c *Client) groupWorkItemsPage(ctx context.Context, operation OperationName, groupPath string, types []string, limit int, after string) (RecentWorkItemPage, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return RecentWorkItemPage{}, fmt.Errorf("GitLab group path is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if len(types) == 0 {
		return RecentWorkItemPage{}, fmt.Errorf("at least one work item type is required")
	}
	for i, itemType := range types {
		itemType = strings.ToUpper(strings.TrimSpace(itemType))
		if itemType != "ISSUE" && itemType != "EPIC" {
			return RecentWorkItemPage{}, fmt.Errorf("unsupported recent work item type %q", types[i])
		}
		types[i] = itemType
	}

	var data struct {
		Group *struct {
			WorkItems struct {
				Nodes []struct {
					ID           string    `json:"id"`
					IID          string    `json:"iid"`
					Title        string    `json:"title"`
					State        string    `json:"state"`
					CreatedAt    time.Time `json:"createdAt"`
					UpdatedAt    time.Time `json:"updatedAt"`
					WebURL       string    `json:"webUrl"`
					WorkItemType *struct {
						Name string `json:"name"`
					} `json:"workItemType"`
					Namespace *struct {
						FullPath string `json:"fullPath"`
					} `json:"namespace"`
				} `json:"nodes"`
				PageInfo struct {
					HasNextPage bool    `json:"hasNextPage"`
					EndCursor   *string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"workItems"`
		} `json:"group"`
	}
	var afterValue any
	if strings.TrimSpace(after) != "" {
		afterValue = after
	}
	vars := map[string]any{
		"groupPath": groupPath,
		"types":     types,
		"first":     limit,
		"after":     afterValue,
	}
	if err := c.graphql(ctx, operationDocument(operation), vars, &data); err != nil {
		return RecentWorkItemPage{}, err
	}
	if data.Group == nil {
		return RecentWorkItemPage{}, fmt.Errorf("GitLab group %q was not found or is not accessible", groupPath)
	}

	page := RecentWorkItemPage{HasNextPage: data.Group.WorkItems.PageInfo.HasNextPage}
	if data.Group.WorkItems.PageInfo.EndCursor != nil {
		page.EndCursor = *data.Group.WorkItems.PageInfo.EndCursor
	}
	page.Items = make([]RecentWorkItem, 0, len(data.Group.WorkItems.Nodes))
	for _, node := range data.Group.WorkItems.Nodes {
		item := RecentWorkItem{
			ID: node.ID, IID: node.IID, Title: node.Title, State: node.State,
			CreatedAt: node.CreatedAt, UpdatedAt: node.UpdatedAt, WebURL: node.WebURL,
		}
		if node.WorkItemType != nil {
			item.Type = node.WorkItemType.Name
		}
		if node.Namespace != nil {
			item.NamespacePath = node.Namespace.FullPath
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

func (c *Client) RecentGroupWorkItemsPage(ctx context.Context, groupPath, kind string, limit int, after string) (RecentWorkItemPage, error) {
	workItemType := strings.ToUpper(strings.TrimSpace(kind))
	if workItemType != "ISSUE" && workItemType != "EPIC" {
		return RecentWorkItemPage{}, fmt.Errorf("unsupported recent work item type %q", kind)
	}
	page, err := c.groupWorkItemsPage(ctx, OpRecentGroupWorkItems, groupPath, []string{workItemType}, limit, after)
	if err != nil {
		return RecentWorkItemPage{}, err
	}
	for i := range page.Items {
		if strings.TrimSpace(page.Items[i].Type) == "" {
			page.Items[i].Type = workItemType
		}
	}
	return page, nil
}

// UpdatedGroupWorkItemsSince returns issues and epics updated at or after the
// supplied watermark. GitLab sorts the connection by updatedAt descending, so
// pagination stops as soon as a page reaches entries older than the watermark.
func (c *Client) UpdatedGroupWorkItemsSince(ctx context.Context, groupPath string, since time.Time) ([]RecentWorkItem, error) {
	const pageSize = 100
	after := ""
	var items []RecentWorkItem
	for {
		page, err := c.groupWorkItemsPage(ctx, OpUpdatedGroupWorkItems, groupPath, []string{"ISSUE", "EPIC"}, pageSize, after)
		if err != nil {
			return nil, err
		}
		reachedWatermark := false
		for _, item := range page.Items {
			if !since.IsZero() && !item.UpdatedAt.IsZero() && item.UpdatedAt.Before(since) {
				reachedWatermark = true
				continue
			}
			items = append(items, item)
		}
		if reachedWatermark || !page.HasNextPage || strings.TrimSpace(page.EndCursor) == "" {
			break
		}
		after = page.EndCursor
	}
	return items, nil
}

func (c *Client) RecentGroupWorkItems(ctx context.Context, groupPath, kind string, limit int) ([]RecentWorkItem, error) {
	page, err := c.RecentGroupWorkItemsPage(ctx, groupPath, kind, limit, "")
	if err != nil {
		return nil, err
	}
	return page.Items, nil
}

// RecentIssues and RecentEpics are retained as small compatibility wrappers for
// callers outside the TUI. Discovery itself is now GraphQL-first.
func (c *Client) RecentIssues(ctx context.Context, groupPath string, limit int) ([]RecentIssue, error) {
	items, err := c.RecentGroupWorkItems(ctx, groupPath, "ISSUE", limit)
	if err != nil {
		return nil, err
	}
	out := make([]RecentIssue, 0, len(items))
	for _, item := range items {
		iid, _ := strconv.Atoi(item.IID)
		out = append(out, RecentIssue{IID: iid, Title: item.Title, State: item.State, CreatedAt: item.CreatedAt})
	}
	return out, nil
}

func (c *Client) RecentEpics(ctx context.Context, groupPath string, limit int) ([]RecentEpic, error) {
	items, err := c.RecentGroupWorkItems(ctx, groupPath, "EPIC", limit)
	if err != nil {
		return nil, err
	}
	out := make([]RecentEpic, 0, len(items))
	for _, item := range items {
		iid, _ := strconv.Atoi(item.IID)
		out = append(out, RecentEpic{IID: iid, Title: item.Title, State: item.State, CreatedAt: item.CreatedAt})
	}
	return out, nil
}

type Project struct {
	ID                int       `json:"id"`
	Name              string    `json:"name"`
	Path              string    `json:"path"`
	PathWithNamespace string    `json:"path_with_namespace"`
	Description       string    `json:"description"`
	WebURL            string    `json:"web_url"`
	LastActivityAt    time.Time `json:"last_activity_at"`
}

// RepositoryFile reads a raw repository file. HEAD resolves to the project's
// default branch on GitLab and avoids persisting branch discovery state.
func (c *Client) RepositoryFile(ctx context.Context, projectPath, filePath, ref string, maxBytes int64) ([]byte, string, error) {
	projectPath = strings.TrimSpace(projectPath)
	filePath = strings.Trim(strings.TrimSpace(filePath), "/")
	if projectPath == "" || filePath == "" {
		return nil, "", fmt.Errorf("GitLab project path and repository file path are required")
	}
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}
	path := "/api/v4/projects/" + url.PathEscape(projectPath) + "/repository/files/" + url.PathEscape(filePath) + "/raw?ref=" + url.QueryEscape(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	resp, err := c.do(req, nil, "rest")
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if maxBytes <= 0 {
		maxBytes = 64 * 1024
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("gitlab repository file: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}
	revision := strings.TrimSpace(resp.Header.Get("X-Gitlab-Last-Commit-Id"))
	if revision == "" {
		revision = strings.TrimSpace(resp.Header.Get("Etag"))
	}
	return raw, revision, nil
}

// ListGroupProjects returns all projects below a group, including projects in
// descendant subgroups. The group-project endpoint is used here because it is
// the GitLab API that provides recursive namespace enumeration directly.
func (c *Client) ListGroupProjects(ctx context.Context, groupPath string) ([]Project, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return nil, fmt.Errorf("GitLab group path is required")
	}
	const perPage = 100
	var all []Project
	for page := 1; ; page++ {
		path := fmt.Sprintf(
			"/api/v4/groups/%s/projects?include_subgroups=true&with_shared=false&order_by=path&sort=asc&per_page=%d&page=%d",
			url.PathEscape(groupPath), perPage, page,
		)
		var batch []Project
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

type ProjectPage struct {
	Items       []Project
	HasNextPage bool
	EndCursor   string
}

func (c *Client) ListGroupProjectsPage(ctx context.Context, groupPath string, limit int, after string) (ProjectPage, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return ProjectPage{}, fmt.Errorf("GitLab group path is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	pageNumber := 1
	if cursor := strings.TrimSpace(after); cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 1 {
			return ProjectPage{}, fmt.Errorf("invalid group project page cursor %q", after)
		}
		pageNumber = n
	}

	path := fmt.Sprintf(
		"/api/v4/groups/%s/projects?include_subgroups=true&with_shared=false&order_by=path&sort=asc&per_page=%d&page=%d",
		url.PathEscape(groupPath), limit, pageNumber,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return ProjectPage{}, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	resp, err := c.do(req, nil, "rest")
	if err != nil {
		return ProjectPage{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return ProjectPage{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProjectPage{}, fmt.Errorf("gitlab REST group projects: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}
	var batch []Project
	if err := json.Unmarshal(raw, &batch); err != nil {
		return ProjectPage{}, fmt.Errorf("decode GitLab group projects: %w", err)
	}
	result := ProjectPage{Items: batch}
	if next := strings.TrimSpace(resp.Header.Get("X-Next-Page")); next != "" {
		result.HasNextPage = true
		result.EndCursor = next
	} else if len(batch) == limit {
		result.HasNextPage = true
		result.EndCursor = strconv.Itoa(pageNumber + 1)
	}
	return result, nil
}

func (c *Client) GetProject(ctx context.Context, projectPath string) (Project, error) {
	projectPath = strings.TrimSpace(projectPath)
	if projectPath == "" {
		return Project{}, fmt.Errorf("GitLab project path is required")
	}
	var out Project
	path := "/api/v4/projects/" + url.PathEscape(projectPath)
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return Project{}, err
	}
	if strings.TrimSpace(out.PathWithNamespace) == "" {
		return Project{}, fmt.Errorf("GitLab project %q returned no path_with_namespace", projectPath)
	}
	return out, nil
}

type Milestone struct {
	ID          int    `json:"id"`
	IID         int    `json:"iid"`
	Title       string `json:"title"`
	Description string `json:"description"`
	State       string `json:"state"`
	StartDate   string `json:"start_date"`
	DueDate     string `json:"due_date"`
	WebURL      string `json:"web_url"`
	UpdatedAt   string `json:"updated_at"`
}

type MilestoneInput struct {
	Title, Description, StartDate, DueDate, StateEvent string
}

func (c *Client) ListGroupMilestones(ctx context.Context, groupPath string) ([]Milestone, error) {
	const perPage = 100
	var all []Milestone
	for page := 1; ; page++ {
		var batch []Milestone
		path := fmt.Sprintf(
			"/api/v4/groups/%s/milestones?state=all&per_page=%d&page=%d",
			url.PathEscape(groupPath), perPage, page,
		)
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}

type MilestonePage struct {
	Items       []Milestone
	HasNextPage bool
	EndCursor   string
}

func (c *Client) ListGroupMilestonesPage(ctx context.Context, groupPath string, limit int, after string) (MilestonePage, error) {
	groupPath = strings.TrimSpace(groupPath)
	if groupPath == "" {
		return MilestonePage{}, fmt.Errorf("GitLab group path is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	pageNumber := 1
	if cursor := strings.TrimSpace(after); cursor != "" {
		n, err := strconv.Atoi(cursor)
		if err != nil || n < 1 {
			return MilestonePage{}, fmt.Errorf("invalid group milestone page cursor %q", after)
		}
		pageNumber = n
	}

	path := fmt.Sprintf(
		"/api/v4/groups/%s/milestones?state=all&per_page=%d&page=%d",
		url.PathEscape(groupPath), limit, pageNumber,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return MilestonePage{}, err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	resp, err := c.do(req, nil, "rest")
	if err != nil {
		return MilestonePage{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return MilestonePage{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MilestonePage{}, fmt.Errorf("gitlab REST group milestones: %w", &APIError{StatusCode: resp.StatusCode, Message: errorDetail(raw)})
	}
	var batch []Milestone
	if err := json.Unmarshal(raw, &batch); err != nil {
		return MilestonePage{}, fmt.Errorf("decode GitLab group milestones: %w", err)
	}
	result := MilestonePage{Items: batch}
	if next := strings.TrimSpace(resp.Header.Get("X-Next-Page")); next != "" {
		result.HasNextPage = true
		result.EndCursor = next
	} else if len(batch) == limit {
		result.HasNextPage = true
		result.EndCursor = strconv.Itoa(pageNumber + 1)
	}
	return result, nil
}

func (c *Client) CreateGroupMilestone(ctx context.Context, groupPath string, in MilestoneInput) (Milestone, error) {
	var out Milestone
	path := fmt.Sprintf("/api/v4/groups/%s/milestones", url.PathEscape(groupPath))
	body := map[string]any{"title": in.Title}
	if in.Description != "" {
		body["description"] = in.Description
	}
	if in.StartDate != "" {
		body["start_date"] = in.StartDate
	}
	if in.DueDate != "" {
		body["due_date"] = in.DueDate
	}
	if err := c.restJSON(ctx, http.MethodPost, path, body, &out); err != nil {
		return Milestone{}, err
	}
	return out, nil
}

func (c *Client) UpdateGroupMilestone(ctx context.Context, groupPath, milestoneID string, in MilestoneInput) (Milestone, error) {
	var out Milestone
	path := fmt.Sprintf("/api/v4/groups/%s/milestones/%s", url.PathEscape(groupPath), url.PathEscape(milestoneID))
	body := map[string]any{"title": in.Title, "description": in.Description}
	if in.StartDate != "" {
		body["start_date"] = in.StartDate
	}
	if in.DueDate != "" {
		body["due_date"] = in.DueDate
	}
	if in.StateEvent != "" {
		body["state_event"] = in.StateEvent
	}
	if err := c.restJSON(ctx, http.MethodPut, path, body, &out); err != nil {
		return Milestone{}, err
	}
	return out, nil
}

func (c *Client) GetGroupMilestone(ctx context.Context, groupPath, milestoneID string) (Milestone, error) {
	var out Milestone
	path := fmt.Sprintf("/api/v4/groups/%s/milestones/%s", url.PathEscape(groupPath), url.PathEscape(milestoneID))
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return Milestone{}, err
	}
	return out, nil
}

// RepositoryEntry is one file or directory of a repository tree.
type RepositoryEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"` // "blob" or "tree"
}

// RepositoryTree lists the entries of one directory of a repository ("" is
// the root). It reads at most the first 100 entries, which is enough to find
// a documentation file next to a project's sources.
func (c *Client) RepositoryTree(ctx context.Context, projectPath, dir, ref string) ([]RepositoryEntry, error) {
	projectPath = strings.TrimSpace(projectPath)
	if projectPath == "" {
		return nil, fmt.Errorf("GitLab project path is required")
	}
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}
	path := "/api/v4/projects/" + url.PathEscape(projectPath) + "/repository/tree?per_page=100&ref=" + url.QueryEscape(ref)
	if dir = strings.Trim(strings.TrimSpace(dir), "/"); dir != "" {
		path += "&path=" + url.QueryEscape(dir)
	}
	var entries []RepositoryEntry
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &entries); err != nil {
		return nil, fmt.Errorf("gitlab repository tree: %w", err)
	}
	return entries, nil
}

// SearchGroupProjects returns up to limit projects below a group, including
// subgroups, whose name or path matches query, most recently active first.
func (c *Client) SearchGroupProjects(ctx context.Context, groupPath, query string, limit int) ([]Project, error) {
	groupPath, query = strings.TrimSpace(groupPath), strings.TrimSpace(query)
	if groupPath == "" {
		return nil, fmt.Errorf("GitLab group path is required")
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	path := fmt.Sprintf(
		"/api/v4/groups/%s/projects?include_subgroups=true&with_shared=false&order_by=last_activity_at&sort=desc&per_page=%d&search=%s",
		url.PathEscape(groupPath), limit, url.QueryEscape(query),
	)
	var projects []Project
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &projects); err != nil {
		return nil, err
	}
	return projects, nil
}
