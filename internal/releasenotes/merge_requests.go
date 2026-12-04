package releasenotes

import (
	"context"
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

// MergeRequestSource reads merge requests from GitLab.
type MergeRequestSource interface {
	ClosingMergeRequests(ctx context.Context, workItemIDs []string) (map[string][]gitlabremote.MergeRequest, error)
	GroupMilestoneMergeRequests(ctx context.Context, groupPath, milestoneID string) ([]gitlabremote.MergeRequest, error)
}

// EvidenceMergeRequest is a merged merge request that closes a work item.
type EvidenceMergeRequest struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Reference   string   `json:"-"`
	URL         string   `json:"-"`
}

// mergeRequestKind marks the evidence items that are merge requests without
// a work item of the milestone.
const mergeRequestKind domain.Kind = "merge_request"

// AddMergeRequests completes the evidence with GitLab merge requests: the
// merged ones that close each work item are attached to it, and the merged
// ones assigned to the milestone that close none of its work items become
// delivered items of their own. Open and closed (unmerged) merge requests
// are ignored. A failed read is returned as a warning: the notes can still
// be written from the work items.
func AddMergeRequests(ctx context.Context, source MergeRequestSource, cfg config.ReleaseNotes, evidence Evidence, groupPath, milestoneRemoteID string) (Evidence, []string) {
	var warnings []string
	ids := make([]string, 0, len(evidence.Delivered)+len(evidence.NotDelivered))
	for _, list := range [][]EvidenceItem{evidence.Delivered, evidence.NotDelivered} {
		for _, item := range list {
			if item.RemoteID != "" {
				ids = append(ids, item.RemoteID)
			}
		}
	}
	seen := map[string]bool{}
	if len(ids) > 0 {
		closing, err := source.ClosingMergeRequests(ctx, ids)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("merge requests closing the work items: %v", err))
		} else {
			attach := func(list []EvidenceItem) {
				for i := range list {
					for _, mr := range closing[list[i].RemoteID] {
						seen[mr.Reference()] = true
						if mr.Merged() {
							list[i].MergeRequests = append(list[i].MergeRequests, evidenceMergeRequest(cfg, mr))
						}
					}
				}
			}
			attach(evidence.Delivered)
			attach(evidence.NotDelivered)
		}
	}
	if groupPath = strings.TrimSpace(groupPath); groupPath != "" && strings.TrimSpace(milestoneRemoteID) != "" {
		assigned, err := source.GroupMilestoneMergeRequests(ctx, groupPath, milestoneRemoteID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("merge requests of the milestone: %v", err))
		}
		for _, mr := range assigned {
			if !mr.Merged() || seen[mr.Reference()] {
				continue
			}
			seen[mr.Reference()] = true
			evidence.Delivered = append(evidence.Delivered, EvidenceItem{
				ID: "mr:" + mr.Reference(), Kind: mergeRequestKind, Title: mr.Title, State: "merged",
				Section: sectionFor(cfg, mr.Labels), Labels: append([]string(nil), mr.Labels...),
				Description: clip(mr.Description, cfg.MaxDescriptionChars),
				Project:     evidence.projectName(mr.ProjectPath), Reference: mr.Reference(), URL: mr.WebURL,
			})
		}
	}
	sortItems(evidence.Delivered)
	evidence.Sections = usedSections(cfg, evidence.Delivered)
	return evidence, warnings
}

// projectName is the local name of the project at a GitLab path, or the path.
func (e Evidence) projectName(path string) string {
	if name := e.projectNames[strings.ToLower(strings.Trim(strings.TrimSpace(path), "/"))]; name != "" {
		return name
	}
	return path
}

func evidenceMergeRequest(cfg config.ReleaseNotes, mr gitlabremote.MergeRequest) EvidenceMergeRequest {
	return EvidenceMergeRequest{
		Title: mr.Title, Description: clip(mr.Description, cfg.MaxDescriptionChars),
		Labels: append([]string(nil), mr.Labels...), Reference: mr.Reference(), URL: mr.WebURL,
	}
}
