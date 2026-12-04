package gitlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// MergeRequest is the part of a GitLab merge request release notes use.
type MergeRequest struct {
	IID         string     `json:"iid"`
	ProjectPath string     `json:"projectPath"`
	Title       string     `json:"title"`
	Description string     `json:"description,omitempty"`
	State       string     `json:"state"`
	MergedAt    *time.Time `json:"mergedAt,omitempty"`
	WebURL      string     `json:"webUrl,omitempty"`
	Labels      []string   `json:"labels,omitempty"`
}

// Reference is the full GitLab reference, such as acme/api!42.
func (m MergeRequest) Reference() string {
	return m.ProjectPath + "!" + m.IID
}

// Merged reports whether the merge request was merged.
func (m MergeRequest) Merged() bool {
	return strings.EqualFold(m.State, "merged")
}

// workItemClosingMergeRequestsFields reads at most 20 closing merge requests
// per work item: an issue closed by more is unusual, and the first ones are
// enough to describe it.
const workItemClosingMergeRequestsFields = `
    id
    widgets {
      ... on WorkItemWidgetDevelopment {
        closingMergeRequests(first: 20) {
          nodes {
            mergeRequest {
              iid title description state mergedAt webUrl
              labels(first: 20) { nodes { title } }
              project { fullPath }
            }
          }
        }
      }
    }`

type gqlMergeRequest struct {
	IID         string     `json:"iid"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	State       string     `json:"state"`
	MergedAt    *time.Time `json:"mergedAt"`
	WebURL      string     `json:"webUrl"`
	Labels      struct {
		Nodes []struct {
			Title string `json:"title"`
		} `json:"nodes"`
	} `json:"labels"`
	Project struct {
		FullPath string `json:"fullPath"`
	} `json:"project"`
}

func (m gqlMergeRequest) convert() MergeRequest {
	out := MergeRequest{
		IID: m.IID, ProjectPath: m.Project.FullPath, Title: m.Title, Description: m.Description,
		State: strings.ToLower(m.State), MergedAt: m.MergedAt, WebURL: m.WebURL,
	}
	for _, label := range m.Labels.Nodes {
		out.Labels = append(out.Labels, label.Title)
	}
	return out
}

// ClosingMergeRequests returns, for each work item ID, the merge requests
// that close it (GitLab's development widget), whatever their state. Work
// items GitLab no longer returns are left out.
func (c *Client) ClosingMergeRequests(ctx context.Context, ids []string) (map[string][]MergeRequest, error) {
	unique := uniqueWorkItemIDs(ids)
	result := make(map[string][]MergeRequest, len(unique))
	var fetch func([]string) error
	fetch = func(chunk []string) error {
		query, variables := buildWorkItemBatchQuery(chunk, workItemClosingMergeRequestsFields)
		var raw map[string]json.RawMessage
		if err := c.graphql(ctx, query, variables, &raw); err != nil {
			if (isBatchLimitError(err) || isMissingWorkItemError(err)) && len(chunk) > 1 {
				mid := len(chunk) / 2
				if err := fetch(chunk[:mid]); err != nil {
					return err
				}
				return fetch(chunk[mid:])
			}
			if isMissingWorkItemError(err) {
				return nil
			}
			return fmt.Errorf("read closing merge requests (%d items): %w", len(chunk), err)
		}
		for i, id := range chunk {
			payload, ok := raw["w"+strconv.Itoa(i)]
			if !ok || string(payload) == "null" {
				continue
			}
			var item struct {
				Widgets []struct {
					ClosingMergeRequests *struct {
						Nodes []struct {
							MergeRequest *gqlMergeRequest `json:"mergeRequest"`
						} `json:"nodes"`
					} `json:"closingMergeRequests"`
				} `json:"widgets"`
			}
			if err := json.Unmarshal(payload, &item); err != nil {
				return fmt.Errorf("decode closing merge requests of %s: %w", id, err)
			}
			for _, widget := range item.Widgets {
				if widget.ClosingMergeRequests == nil {
					continue
				}
				for _, node := range widget.ClosingMergeRequests.Nodes {
					if node.MergeRequest != nil {
						result[id] = append(result[id], node.MergeRequest.convert())
					}
				}
			}
		}
		return nil
	}
	for _, chunk := range workItemBatchChunks(unique, workItemClosingMergeRequestsFields, workItemDetailBatchMaxItems) {
		if err := fetch(chunk); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// GroupMilestoneMergeRequests lists the merge requests assigned to a group
// milestone, whatever their state. milestoneID is the milestone's numeric ID.
func (c *Client) GroupMilestoneMergeRequests(ctx context.Context, groupPath, milestoneID string) ([]MergeRequest, error) {
	groupPath, milestoneID = strings.TrimSpace(groupPath), strings.TrimSpace(milestoneID)
	if groupPath == "" || milestoneID == "" {
		return nil, fmt.Errorf("GitLab group path and milestone ID are required")
	}
	const perPage = 100
	var all []MergeRequest
	for page := 1; ; page++ {
		path := fmt.Sprintf("/api/v4/groups/%s/milestones/%s/merge_requests?per_page=%d&page=%d",
			url.PathEscape(groupPath), url.PathEscape(milestoneID), perPage, page)
		var batch []struct {
			IID         int        `json:"iid"`
			Title       string     `json:"title"`
			Description string     `json:"description"`
			State       string     `json:"state"`
			MergedAt    *time.Time `json:"merged_at"`
			WebURL      string     `json:"web_url"`
			Labels      []string   `json:"labels"`
			References  struct {
				Full string `json:"full"`
			} `json:"references"`
		}
		if err := c.restJSON(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		for _, mr := range batch {
			project := mr.References.Full
			if idx := strings.LastIndex(project, "!"); idx > 0 {
				project = project[:idx]
			}
			all = append(all, MergeRequest{
				IID: strconv.Itoa(mr.IID), ProjectPath: strings.TrimSpace(project), Title: mr.Title,
				Description: mr.Description, State: strings.ToLower(mr.State), MergedAt: mr.MergedAt,
				WebURL: mr.WebURL, Labels: append([]string(nil), mr.Labels...),
			})
		}
		if len(batch) < perPage {
			break
		}
	}
	return all, nil
}
