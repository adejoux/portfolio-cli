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
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
)

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

type WorkItem struct {
	ID        string
	IID       string
	Title     string
	State     string
	UpdatedAt time.Time
	WebURL    string
	LabelIDs  []string
}

func New(remote config.Remote) (*Client, error) {
	token := strings.TrimSpace(os.Getenv(remote.TokenEnv))
	if remote.TokenEnv == "" {
		return nil, fmt.Errorf("gitlab remote token_env is not configured")
	}
	if token == "" {
		return nil, fmt.Errorf("environment variable %s is empty", remote.TokenEnv)
	}
	return NewWithHTTP(remote.URL, token, http.DefaultClient)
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
		hc = http.DefaultClient
	}
	return &Client{baseURL: baseURL, token: token, http: hc}, nil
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
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("gitlab graphql: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitlab graphql: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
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
		return fmt.Errorf("gitlab graphql: %s", strings.Join(msgs, "; "))
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("decode gitlab graphql data: %w", err)
		}
	}
	return nil
}

func (c *Client) WorkItemTypeID(ctx context.Context, namespacePath string, kind domain.Kind) (string, error) {
	const q = `query WorkItemTypes($path: ID!) { namespace(fullPath: $path) { workItemTypes { nodes { id name } } } }`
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
		return "", fmt.Errorf("gitlab namespace %q not found", namespacePath)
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
	return "", fmt.Errorf("work item type %q is not available in namespace %q", want, namespacePath)
}

func (c *Client) Get(ctx context.Context, id string) (WorkItem, error) {
	const q = `query WorkItem($id: WorkItemID!) {
      workItem(id: $id) {
        id iid title state updatedAt
        widgets { ... on WorkItemWidgetLabels { labels { nodes { id } } } }
      }
    }`
	var data struct {
		WorkItem *struct {
			ID, IID, Title, State, UpdatedAt string
			Widgets                          []struct {
				Labels *struct {
					Nodes []struct {
						ID string `json:"id"`
					} `json:"nodes"`
				} `json:"labels"`
			} `json:"widgets"`
		} `json:"workItem"`
	}
	if err := c.graphql(ctx, q, map[string]any{"id": id}, &data); err != nil {
		return WorkItem{}, err
	}
	if data.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("gitlab work item %q not found", id)
	}
	t, _ := time.Parse(time.RFC3339, data.WorkItem.UpdatedAt)
	wi := WorkItem{ID: data.WorkItem.ID, IID: data.WorkItem.IID, Title: data.WorkItem.Title, State: data.WorkItem.State, UpdatedAt: t}
	for _, w := range data.WorkItem.Widgets {
		if w.Labels != nil {
			for _, n := range w.Labels.Nodes {
				wi.LabelIDs = append(wi.LabelIDs, n.ID)
			}
		}
	}
	return wi, nil
}

type CreateInput struct {
	NamespacePath string
	TypeID        string
	Item          *domain.WorkItem
	ParentID      string
	LabelIDs      []string
	AssigneeIDs   []string
}

func (c *Client) Create(ctx context.Context, in CreateInput) (WorkItem, error) {
	const q = `mutation CreateWorkItem($input: WorkItemCreateInput!) {
      workItemCreate(input: $input) {
        workItem { id iid title state updatedAt }
        errors
      }
    }`
	input := map[string]any{"namespacePath": in.NamespacePath, "workItemTypeId": in.TypeID, "title": in.Item.Title}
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
	var data struct {
		WorkItemCreate struct {
			WorkItem *struct{ ID, IID, Title, State, UpdatedAt string } `json:"workItem"`
			Errors   []string                                           `json:"errors"`
		} `json:"workItemCreate"`
	}
	if err := c.graphql(ctx, q, map[string]any{"input": input}, &data); err != nil {
		return WorkItem{}, err
	}
	if len(data.WorkItemCreate.Errors) > 0 {
		return WorkItem{}, fmt.Errorf("create work item: %s", strings.Join(data.WorkItemCreate.Errors, "; "))
	}
	if data.WorkItemCreate.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("create work item: GitLab returned no work item")
	}
	w := data.WorkItemCreate.WorkItem
	t, _ := time.Parse(time.RFC3339, w.UpdatedAt)
	return WorkItem{ID: w.ID, IID: w.IID, Title: w.Title, State: w.State, UpdatedAt: t}, nil
}

type UpdateInput struct {
	Item           *domain.WorkItem
	ParentID       *string
	AddLabelIDs    []string
	RemoveLabelIDs []string
	AssigneeIDs    []string
	SetAssignees   bool
	StateEvent     string
}

func (c *Client) Update(ctx context.Context, remoteID string, in UpdateInput) (WorkItem, error) {
	const q = `mutation UpdateWorkItem($input: WorkItemUpdateInput!) {
      workItemUpdate(input: $input) {
        workItem { id iid title state updatedAt }
        errors
      }
    }`
	input := map[string]any{"id": remoteID, "title": in.Item.Title, "descriptionWidget": map[string]any{"description": in.Item.Description}}
	if in.StateEvent != "" {
		input["stateEvent"] = in.StateEvent
	}
	if in.ParentID != nil {
		input["hierarchyWidget"] = map[string]any{"parentId": *in.ParentID}
		if *in.ParentID == "" {
			input["hierarchyWidget"] = map[string]any{"parentId": nil}
		}
	}
	if len(in.AddLabelIDs) > 0 || len(in.RemoveLabelIDs) > 0 {
		input["labelsWidget"] = map[string]any{"addLabelIds": in.AddLabelIDs, "removeLabelIds": in.RemoveLabelIDs}
	}
	if in.SetAssignees {
		input["assigneesWidget"] = map[string]any{"assigneeIds": in.AssigneeIDs}
	}
	var data struct {
		WorkItemUpdate struct {
			WorkItem *struct{ ID, IID, Title, State, UpdatedAt string } `json:"workItem"`
			Errors   []string                                           `json:"errors"`
		} `json:"workItemUpdate"`
	}
	if err := c.graphql(ctx, q, map[string]any{"input": input}, &data); err != nil {
		return WorkItem{}, err
	}
	if len(data.WorkItemUpdate.Errors) > 0 {
		return WorkItem{}, fmt.Errorf("update work item: %s", strings.Join(data.WorkItemUpdate.Errors, "; "))
	}
	if data.WorkItemUpdate.WorkItem == nil {
		return WorkItem{}, fmt.Errorf("update work item: GitLab returned no work item")
	}
	w := data.WorkItemUpdate.WorkItem
	t, _ := time.Parse(time.RFC3339, w.UpdatedAt)
	return WorkItem{ID: w.ID, IID: w.IID, Title: w.Title, State: w.State, UpdatedAt: t}, nil
}

func (c *Client) ResolveUsers(ctx context.Context, usernames []string) ([]string, error) {
	ids := make([]string, 0, len(usernames))
	for _, u := range usernames {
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
	return "", fmt.Errorf("gitlab user %q not found", username)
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
	path := fmt.Sprintf("/api/v4/%s/%s/labels?search=%s", apiScope, url.PathEscape(targetPath), url.QueryEscape(name))
	var labels []struct {
		ID    int    `json:"id"`
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	if err := c.restJSON(ctx, http.MethodGet, path, nil, &labels); err != nil {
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
	}
	return "", fmt.Errorf("gitlab label %q not found in %s %q", name, targetScope, targetPath)
}

func (c *Client) restJSON(ctx context.Context, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitlab REST: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}
