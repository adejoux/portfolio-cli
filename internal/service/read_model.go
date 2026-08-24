package service

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/markdown"
	portfoliosearch "github.com/example/portfolio-cli/internal/search"
	portfoliosync "github.com/example/portfolio-cli/internal/sync"
)

// Snapshot is an immutable point-in-time view of the local Markdown portfolio.
// Slices and pointed-to domain values must be treated as read-only after Load.
type Snapshot struct {
	Revision   uint64
	LoadedAt   time.Time
	Remote     string
	Epics      []*domain.WorkItem
	Issues     []*domain.WorkItem
	Projects   []*domain.Project
	Milestones []*domain.Milestone
	Index      *portfoliosync.PortfolioIndex
}

type ReadModel struct {
	cfg        config.Config
	remote     string
	items      *markdown.Repository
	projects   *markdown.ProjectRepository
	milestones *markdown.MilestoneRepository
	search     *portfoliosearch.Index

	mu       sync.RWMutex
	snapshot Snapshot
	revision atomic.Uint64
}

func NewReadModel(cfg config.Config, remote string) *ReadModel {
	return &ReadModel{
		cfg:        cfg,
		remote:     remote,
		items:      markdown.New(cfg),
		projects:   markdown.NewProjectRepository(cfg),
		milestones: markdown.NewMilestoneRepository(cfg),
		search:     portfoliosearch.New(cfg.Storage.Root),
	}
}

func (r *ReadModel) Load(ctx context.Context) (Snapshot, error) {
	epics, err := r.items.List(domain.KindEpic)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list epics: %w", err)
	}
	issues, err := r.items.List(domain.KindIssue)
	if err != nil {
		return Snapshot{}, fmt.Errorf("list issues: %w", err)
	}
	projects, err := r.projects.List()
	if err != nil {
		return Snapshot{}, fmt.Errorf("list projects: %w", err)
	}
	milestones, err := r.milestones.List()
	if err != nil {
		return Snapshot{}, fmt.Errorf("list milestones: %w", err)
	}

	all := make([]*domain.WorkItem, 0, len(epics)+len(issues))
	all = append(all, epics...)
	all = append(all, issues...)

	// Keep the existing FTS index in step with the live server view. Search
	// failure should be visible because otherwise the API would serve stale data.
	if err := r.search.RebuildWithProjects(ctx, all, projects); err != nil {
		return Snapshot{}, fmt.Errorf("rebuild search index: %w", err)
	}

	revision := r.revision.Add(1)
	snapshot := Snapshot{
		Revision:   revision,
		LoadedAt:   time.Now().UTC(),
		Remote:     r.remote,
		Epics:      epics,
		Issues:     issues,
		Projects:   projects,
		Milestones: milestones,
		Index:      portfoliosync.NewPortfolioIndex(all, milestones, projects, r.remote),
	}

	r.mu.Lock()
	r.snapshot = snapshot
	r.mu.Unlock()
	return snapshot, nil
}

func (r *ReadModel) Snapshot() Snapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneSnapshot(r.snapshot)
}

func cloneSnapshot(in Snapshot) Snapshot {
	out := in
	out.Epics = append([]*domain.WorkItem(nil), in.Epics...)
	out.Issues = append([]*domain.WorkItem(nil), in.Issues...)
	out.Projects = append([]*domain.Project(nil), in.Projects...)
	out.Milestones = append([]*domain.Milestone(nil), in.Milestones...)
	return out
}

func (r *ReadModel) Search(ctx context.Context, query string, filters portfoliosearch.Filters) ([]portfoliosearch.Result, error) {
	return r.search.Search(ctx, query, filters)
}
