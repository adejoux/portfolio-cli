package importer

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
	"github.com/adejoux/portfolio-cli/internal/service"
	"gopkg.in/yaml.v3"
)

// Document is the portable YAML/JSON format accepted by the import command.
type Document struct {
	Version int            `yaml:"version" json:"version"`
	Epics   []ExternalItem `yaml:"epics" json:"epics"`
	Issues  []ExternalItem `yaml:"issues" json:"issues"`
}

// ExternalItem represents a work item exported by another system. ID is the
// remote identifier. ParentID references the remote ID of an imported epic.
type ExternalItem struct {
	ID          string     `yaml:"id" json:"id"`
	Reference   string     `yaml:"reference,omitempty" json:"reference,omitempty"`
	Title       string     `yaml:"title" json:"title"`
	Description string     `yaml:"description,omitempty" json:"description,omitempty"`
	State       string     `yaml:"state,omitempty" json:"state,omitempty"`
	Project     string     `yaml:"project,omitempty" json:"project,omitempty"`
	ParentID    string     `yaml:"parent_id,omitempty" json:"parent_id,omitempty"`
	Labels      []string   `yaml:"labels,omitempty" json:"labels,omitempty"`
	Assignees   []string   `yaml:"assignees,omitempty" json:"assignees,omitempty"`
	URL         string     `yaml:"url,omitempty" json:"url,omitempty"`
	CreatedAt   *time.Time `yaml:"created_at,omitempty" json:"created_at,omitempty"`
	UpdatedAt   *time.Time `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
}

type Options struct {
	Remote         string
	DefaultProject string
	Update         bool
	DryRun         bool
}

type Action string

const (
	ActionCreate Action = "create"
	ActionUpdate Action = "update"
	ActionSkip   Action = "skip"
)

type Result struct {
	Kind     domain.Kind
	Action   Action
	RemoteID string
	LocalID  string
	Title    string
	Path     string
}

type Importer struct {
	repo *markdown.Repository
}

func New(repo *markdown.Repository) *Importer { return &Importer{repo: repo} }

func Load(path string) (Document, error) {
	var doc Document
	b, err := os.ReadFile(path)
	if err != nil {
		return doc, err
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return doc, fmt.Errorf("decode import document: %w", err)
	}
	if doc.Version == 0 {
		doc.Version = 1
	}
	if doc.Version != 1 {
		return doc, fmt.Errorf("unsupported import document version %d", doc.Version)
	}
	return doc, nil
}

func (i *Importer) Import(doc Document, opts Options) ([]Result, error) {
	if strings.TrimSpace(opts.Remote) == "" {
		return nil, errors.New("remote name is required")
	}
	existingEpics, err := i.repo.List(domain.KindEpic)
	if err != nil {
		return nil, err
	}
	existingIssues, err := i.repo.List(domain.KindIssue)
	if err != nil {
		return nil, err
	}

	existing := map[domain.Kind]map[string]*domain.WorkItem{
		domain.KindEpic:  byRemoteID(existingEpics, opts.Remote),
		domain.KindIssue: byRemoteID(existingIssues, opts.Remote),
	}
	// Resolve remote epic IDs to local IDs, including epics that already exist.
	epicLocalIDs := map[string]string{}
	for remoteID, item := range existing[domain.KindEpic] {
		epicLocalIDs[remoteID] = item.ID
	}

	var results []Result
	pendingEpics := append([]ExternalItem(nil), doc.Epics...)
	for len(pendingEpics) > 0 {
		progress := false
		next := make([]ExternalItem, 0, len(pendingEpics))
		for _, external := range pendingEpics {
			parent := ""
			if external.ParentID != "" {
				var ok bool
				parent, ok = epicLocalIDs[external.ParentID]
				if !ok {
					next = append(next, external)
					continue
				}
			}
			result, item, err := i.importOne(domain.KindEpic, external, opts, existing[domain.KindEpic], parent)
			if err != nil {
				return nil, err
			}
			if external.ID != "" && item != nil {
				epicLocalIDs[external.ID] = item.ID
			}
			results = append(results, result)
			progress = true
		}
		if !progress {
			return nil, fmt.Errorf("cannot resolve epic parent %q for epic %q", next[0].ParentID, next[0].Title)
		}
		pendingEpics = next
	}
	for _, external := range doc.Issues {
		parent := ""
		if external.ParentID != "" {
			var ok bool
			parent, ok = epicLocalIDs[external.ParentID]
			if !ok {
				return nil, fmt.Errorf("issue %q references unknown imported epic %q", external.Title, external.ParentID)
			}
		}
		result, _, err := i.importOne(domain.KindIssue, external, opts, existing[domain.KindIssue], parent)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (i *Importer) importOne(kind domain.Kind, external ExternalItem, opts Options, existing map[string]*domain.WorkItem, parent string) (Result, *domain.WorkItem, error) {
	if strings.TrimSpace(external.ID) == "" {
		return Result{}, nil, fmt.Errorf("%s %q has no remote id", kind, external.Title)
	}
	if strings.TrimSpace(external.Title) == "" {
		return Result{}, nil, fmt.Errorf("%s %s has no title", kind, external.ID)
	}

	item := existing[external.ID]
	action := ActionCreate
	if item != nil {
		if !opts.Update {
			return Result{Kind: kind, Action: ActionSkip, RemoteID: external.ID, LocalID: item.ID, Title: item.Title, Path: item.Path}, item, nil
		}
		action = ActionUpdate
	} else {
		now := time.Now().UTC()
		item = &domain.WorkItem{ID: newLocalID(kind), Kind: kind, CreatedAt: now}
	}

	now := time.Now().UTC()
	project := ""
	if kind == domain.KindIssue {
		project = external.Project
		if project == "" {
			project = opts.DefaultProject
		}
		if strings.TrimSpace(project) == "" {
			return Result{}, nil, fmt.Errorf("issue %q requires a project", external.Title)
		}
	}
	item.Title = external.Title
	item.Slug = uniqueSlug(service.Slug(external.Title), kind, item.ID)
	item.Project = project
	item.Parent = parent
	item.Description = external.Description
	item.State = normalizeState(external.State)
	item.Labels = append([]string(nil), external.Labels...)
	item.Assignees = append([]string(nil), external.Assignees...)
	item.UpdatedAt = now
	if external.CreatedAt != nil {
		item.CreatedAt = external.CreatedAt.UTC()
	}
	if external.UpdatedAt != nil {
		item.UpdatedAt = external.UpdatedAt.UTC()
	}
	if item.Remotes == nil {
		item.Remotes = map[string]domain.RemoteRef{}
	}
	item.Remotes[opts.Remote] = domain.RemoteRef{ID: external.ID, Reference: external.Reference, URL: external.URL}

	if !opts.DryRun {
		if err := i.repo.Save(item); err != nil {
			return Result{}, nil, err
		}
	}
	return Result{Kind: kind, Action: action, RemoteID: external.ID, LocalID: item.ID, Title: item.Title, Path: item.Path}, item, nil
}

func byRemoteID(items []*domain.WorkItem, remote string) map[string]*domain.WorkItem {
	out := map[string]*domain.WorkItem{}
	for _, item := range items {
		if ref, ok := item.Remotes[remote]; ok && ref.ID != "" {
			out[ref.ID] = item
		}
	}
	return out
}

func normalizeState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "closed", "done", "completed":
		return "closed"
	default:
		return "open"
	}
}

func newLocalID(kind domain.Kind) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	prefix := "iss"
	if kind == domain.KindEpic {
		prefix = "epc"
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// The ID suffix prevents two imported items with identical titles from
// overwriting one another while keeping filenames readable.
func uniqueSlug(base string, kind domain.Kind, id string) string {
	if base == "" {
		base = string(kind)
	}
	suffix := id
	if pos := strings.LastIndex(id, "_"); pos >= 0 {
		suffix = id[pos+1:]
	}
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return base + "-" + suffix
}

func SortResults(results []Result) {
	sort.Slice(results, func(a, b int) bool {
		if results[a].Kind != results[b].Kind {
			return results[a].Kind < results[b].Kind
		}
		return results[a].Title < results[b].Title
	})
}
