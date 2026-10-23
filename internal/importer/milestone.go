package importer

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
	"github.com/adejoux/portfolio-cli/internal/service"
)

type MilestoneGitLabImporter struct {
	client *gitlabremote.Client
	repo   *markdown.MilestoneRepository
}

func NewMilestoneGitLab(client *gitlabremote.Client, repo *markdown.MilestoneRepository) *MilestoneGitLabImporter {
	return &MilestoneGitLabImporter{client: client, repo: repo}
}

func (i *MilestoneGitLabImporter) List(ctx context.Context, groupPath string) ([]gitlabremote.Milestone, error) {
	return i.client.ListGroupMilestones(ctx, groupPath)
}

func (i *MilestoneGitLabImporter) ImportByIID(
	ctx context.Context,
	remoteName string,
	groupPath string,
	iid int,
	update bool,
	dryRun bool,
) (*domain.Milestone, bool, error) {
	remote, err := i.client.ListGroupMilestones(ctx, groupPath)
	if err != nil {
		return nil, false, fmt.Errorf("list GitLab milestones: %w", err)
	}
	for _, rm := range remote {
		if rm.IID == iid {
			return i.importRemote(remoteName, rm, update, dryRun)
		}
	}
	return nil, false, fmt.Errorf("GitLab milestone %%%d not found in group %q", iid, groupPath)
}

func (i *MilestoneGitLabImporter) ImportRemote(
	remoteName string,
	rm gitlabremote.Milestone,
	update bool,
	dryRun bool,
) (*domain.Milestone, bool, error) {
	return i.importRemote(remoteName, rm, update, dryRun)
}

func (i *MilestoneGitLabImporter) importRemote(
	remoteName string,
	rm gitlabremote.Milestone,
	update bool,
	dryRun bool,
) (*domain.Milestone, bool, error) {
	all, err := i.repo.List()
	if err != nil {
		return nil, false, err
	}

	remoteID := strconv.Itoa(rm.ID)
	var existing *domain.Milestone
	for _, m := range all {
		if ref, ok := m.Remotes[remoteName]; ok && (ref.ID == remoteID || ref.IID == strconv.Itoa(rm.IID)) {
			existing = m
			break
		}
	}

	if existing != nil && !update {
		return existing, false, nil
	}

	// If the remote milestone is not linked yet, reuse a same-title local
	// milestone when possible. This avoids duplicate local milestones.
	if existing == nil {
		for _, m := range all {
			if strings.EqualFold(strings.TrimSpace(m.Title), strings.TrimSpace(rm.Title)) {
				existing = m
				break
			}
		}
	}

	now := time.Now().UTC()
	created := existing == nil
	oldPath := ""
	m := existing
	if m == nil {
		m = &domain.Milestone{
			ID:        service.NewMilestoneID(),
			CreatedAt: now,
		}
	} else {
		oldPath = m.Path
	}

	m.Title = rm.Title
	m.Slug = uniqueImportedMilestoneSlug(service.Slug(rm.Title), m.ID)
	m.Description = rm.Description
	m.State = strings.ToLower(rm.State)
	if m.State == "opened" {
		m.State = "active"
	}
	m.StartDate = rm.StartDate
	m.DueDate = rm.DueDate
	m.UpdatedAt = now
	if m.Remotes == nil {
		m.Remotes = map[string]domain.RemoteRef{}
	}
	m.Remotes[remoteName] = domain.RemoteRef{
		ID:        remoteID,
		IID:       strconv.Itoa(rm.IID),
		Reference: "%" + strconv.Itoa(rm.IID),
		URL:       rm.WebURL,
	}

	if dryRun {
		return m, created, nil
	}

	if oldPath != "" {
		if err := i.repo.Rename(m, oldPath); err != nil {
			return nil, false, err
		}
	} else if err := i.repo.Save(m); err != nil {
		return nil, false, err
	}
	return m, created, nil
}

func uniqueImportedMilestoneSlug(base, id string) string {
	if base == "" {
		base = "milestone"
	}
	// Stable IDs make the suffix deterministic while keeping the filename readable.
	suffix := id
	if pos := strings.LastIndex(suffix, "_"); pos >= 0 {
		suffix = suffix[pos+1:]
	}
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return base + "-" + suffix
}
