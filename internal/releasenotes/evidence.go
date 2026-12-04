// Package releasenotes writes release notes for a milestone from the local
// portfolio: the work items that use the milestone are collected and sorted
// in code, the LLM only writes the prose, and the Markdown, including every
// reference and link, is rendered in code from the collected data.
package releasenotes

import (
	"fmt"
	"sort"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// Audience is who the notes are written for.
type Audience string

const (
	AudienceInternal  Audience = "internal"
	AudienceCustomers Audience = "customers"
)

// Audiences lists every audience in the order the files are written.
var Audiences = []Audience{AudienceInternal, AudienceCustomers}

// ParseAudience accepts "internal", "customers" or "all".
func ParseAudience(value string) ([]Audience, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "all":
		return append([]Audience(nil), Audiences...), nil
	case string(AudienceInternal):
		return []Audience{AudienceInternal}, nil
	case string(AudienceCustomers), "customer":
		return []Audience{AudienceCustomers}, nil
	default:
		return nil, fmt.Errorf("unknown audience %q: use internal, customers or all", value)
	}
}

// Evidence is everything the notes may be written from.
type Evidence struct {
	Milestone    EvidenceMilestone `json:"milestone"`
	Delivered    []EvidenceItem    `json:"delivered"`
	NotDelivered []EvidenceItem    `json:"notDelivered,omitempty"`
	// Sections are the section titles, in order, that delivered items use.
	Sections []string `json:"sections"`
	// projectNames maps a GitLab project path to its local project name.
	projectNames map[string]string
}

type EvidenceMilestone struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	State       string `json:"state,omitempty"`
	StartDate   string `json:"startDate,omitempty"`
	DueDate     string `json:"dueDate,omitempty"`
	Description string `json:"description,omitempty"`
}

// EvidenceItem is one work item of the milestone. ID is the key the LLM
// cites; Reference and URL are only used when rendering.
type EvidenceItem struct {
	ID          string      `json:"id"`
	Kind        domain.Kind `json:"kind"`
	Title       string      `json:"title"`
	State       string      `json:"state"`
	Section     string      `json:"section"`
	Project     string      `json:"project,omitempty"`
	Epic        string      `json:"epic,omitempty"`
	Labels      []string    `json:"labels,omitempty"`
	Description string      `json:"description,omitempty"`
	// MergeRequests are the merged merge requests that close the item.
	MergeRequests []EvidenceMergeRequest `json:"mergeRequests,omitempty"`
	Reference     string                 `json:"-"`
	URL           string                 `json:"-"`
	ProjectID     string                 `json:"-"`
	RemoteID      string                 `json:"-"`
}

// Collect gathers the work items that use milestone. Closed items are
// delivered; open ones are not.
func Collect(cfg config.ReleaseNotes, remote string, milestone *domain.Milestone, items []*domain.WorkItem, projects []*domain.Project) Evidence {
	evidence := Evidence{Milestone: EvidenceMilestone{
		ID: milestone.ID, Title: milestone.Title, State: milestone.State,
		StartDate: milestone.StartDate, DueDate: milestone.DueDate,
		Description: clip(milestone.Description, cfg.MaxDescriptionChars),
	}}
	byRef := map[string]*domain.WorkItem{}
	for _, item := range items {
		if item == nil {
			continue
		}
		byRef[item.ID] = item
		if item.Slug != "" {
			byRef[item.Slug] = item
		}
	}
	projectNames := map[string]string{}
	evidence.projectNames = map[string]string{}
	for _, project := range projects {
		if project != nil {
			name := firstNonEmpty(project.Name, project.ID)
			projectNames[project.ID] = name
			if path := strings.Trim(strings.TrimSpace(project.GitLab.Path), "/"); path != "" {
				evidence.projectNames[strings.ToLower(path)] = name
			}
		}
	}
	for _, item := range items {
		if item == nil || !usesMilestone(item.Milestone, milestone) {
			continue
		}
		entry := EvidenceItem{
			ID: item.ID, Kind: item.Kind, Title: item.Title, State: strings.ToLower(strings.TrimSpace(item.State)),
			Section: sectionFor(cfg, item.Labels), Labels: append([]string(nil), item.Labels...),
			Description: clip(item.Description, cfg.MaxDescriptionChars),
		}
		if item.Project != "" {
			entry.ProjectID = item.Project
			entry.Project = firstNonEmpty(projectNames[item.Project], item.Project)
		}
		if parent := byRef[item.Parent]; parent != nil && parent.Kind == domain.KindEpic {
			entry.Epic = parent.Title
		}
		if ref, ok := item.Remotes[remote]; ok {
			entry.Reference, entry.URL, entry.RemoteID = ref.Reference, ref.URL, strings.TrimSpace(ref.ID)
		}
		if entry.State == "closed" {
			evidence.Delivered = append(evidence.Delivered, entry)
		} else {
			evidence.NotDelivered = append(evidence.NotDelivered, entry)
		}
	}
	sortItems(evidence.Delivered)
	sortItems(evidence.NotDelivered)
	evidence.Sections = usedSections(cfg, evidence.Delivered)
	return evidence
}

// usedSections are the configured sections, in order, that delivered items
// fall in.
func usedSections(cfg config.ReleaseNotes, delivered []EvidenceItem) []string {
	used := map[string]bool{}
	for _, item := range delivered {
		used[item.Section] = true
	}
	var out []string
	for _, title := range sectionOrder(cfg) {
		if used[title] {
			out = append(out, title)
		}
	}
	return out
}

// Lookup indexes the evidence items by ID.
func (e Evidence) Lookup() map[string]EvidenceItem {
	out := make(map[string]EvidenceItem, len(e.Delivered)+len(e.NotDelivered))
	for _, item := range e.Delivered {
		out[item.ID] = item
	}
	for _, item := range e.NotDelivered {
		out[item.ID] = item
	}
	return out
}

// ForAudience is what an audience's prompt receives. Customers do not get
// the items that were not delivered unless a "coming next" paragraph is
// wanted, and never get references.
func (e Evidence) ForAudience(audience Audience, comingNext bool) Evidence {
	if audience == AudienceCustomers && !comingNext {
		e.NotDelivered = nil
	}
	return e
}

func usesMilestone(value string, milestone *domain.Milestone) bool {
	value = strings.TrimSpace(value)
	return value != "" && (value == milestone.ID || value == milestone.Slug || strings.EqualFold(value, milestone.Title))
}

func sectionFor(cfg config.ReleaseNotes, labels []string) string {
	for _, rule := range cfg.Sections {
		want := strings.ToLower(strings.TrimSpace(rule.Label))
		if want == "" || strings.TrimSpace(rule.Title) == "" {
			continue
		}
		for _, label := range labels {
			label = strings.ToLower(strings.TrimSpace(label))
			if label == want || (strings.HasSuffix(want, "::") && strings.HasPrefix(label, want)) {
				return strings.TrimSpace(rule.Title)
			}
		}
	}
	return otherSection(cfg)
}

func sectionOrder(cfg config.ReleaseNotes) []string {
	seen := map[string]bool{}
	var out []string
	for _, rule := range cfg.Sections {
		title := strings.TrimSpace(rule.Title)
		if title != "" && !seen[title] {
			seen[title] = true
			out = append(out, title)
		}
	}
	if other := otherSection(cfg); !seen[other] {
		out = append(out, other)
	}
	return out
}

func otherSection(cfg config.ReleaseNotes) string {
	return firstNonEmpty(strings.TrimSpace(cfg.OtherSection), "Other changes")
}

func sortItems(items []EvidenceItem) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Epic != items[j].Epic {
			return items[i].Epic < items[j].Epic
		}
		return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title)
	})
}

func clip(text string, limit int) string {
	text = strings.TrimSpace(text)
	if limit <= 0 || len([]rune(text)) <= limit {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:limit])) + "…"
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
