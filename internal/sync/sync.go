package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/fsutil"
	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

type Action string

const (
	ActionCreate   Action = "create"
	ActionUpdate   Action = "update"
	ActionPull     Action = "pull"
	ActionConflict Action = "conflict"
	ActionBlocked  Action = "blocked"
	ActionClose    Action = "close"
	ActionNoop     Action = "noop"
)

type ItemState struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	State       string   `json:"state"`
	Status      string   `json:"status,omitempty"`
	Weight      *int     `json:"weight,omitempty"`
	Project     string   `json:"project,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	Milestone   string   `json:"milestone,omitempty"`
	Labels      []string `json:"labels,omitempty"`
	Assignees   []string `json:"assignees,omitempty"`
	StartDate   string   `json:"startDate,omitempty"`
	DueDate     string   `json:"dueDate,omitempty"`
}

type FieldDiff struct {
	Field  string `json:"field"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
}

type Change struct {
	Action            Action      `json:"action"`
	Kind              domain.Kind `json:"kind"`
	ID                string      `json:"id"`
	Title             string      `json:"title"`
	Remote            string      `json:"remote,omitempty"`
	Fields            []string    `json:"fields,omitempty"`
	Checksum          string      `json:"checksum,omitempty"`
	Local             *ItemState  `json:"local,omitempty"`
	RemoteState       *ItemState  `json:"remoteState,omitempty"`
	Diffs             []FieldDiff `json:"diffs,omitempty"`
	BlockedReason     string      `json:"blockedReason,omitempty"`
	BlockedHint       string      `json:"blockedHint,omitempty"`
	BlockedDependency string      `json:"blockedDependency,omitempty"`
	BlockedReference  string      `json:"blockedReference,omitempty"`
}

type Plan struct {
	GeneratedAt      time.Time  `json:"generatedAt"`
	Offline          bool       `json:"offline"`
	BaseTime         *time.Time `json:"baseTime,omitempty"`
	FullVerification bool       `json:"fullVerification,omitempty"`
	RemoteCandidates int        `json:"remoteCandidates,omitempty"`
	ScanStartedAt    time.Time  `json:"scanStartedAt,omitempty"`
	Changes          []Change   `json:"changes"`
}

func (p Plan) HasChanges() bool {
	for _, c := range p.Changes {
		if c.Action != ActionNoop {
			return true
		}
	}
	return false
}

type SnapshotItem struct {
	ID              string      `json:"id"`
	Kind            domain.Kind `json:"kind"`
	Title           string      `json:"title"`
	State           string      `json:"state"`
	Checksum        string      `json:"checksum"`
	RemoteID        string      `json:"remote_id,omitempty"`
	Reference       string      `json:"reference,omitempty"`
	RemoteUpdatedAt time.Time   `json:"remote_updated_at,omitempty"`
	RemoteChecksum  string      `json:"remote_checksum,omitempty"`
}

type Snapshot struct {
	Remote               string                        `json:"remote"`
	RefreshedAt          time.Time                     `json:"refreshed_at"`
	RemoteScanAt         time.Time                     `json:"remote_scan_at,omitempty"`
	RemoteFullScanAt     time.Time                     `json:"remote_full_scan_at,omitempty"`
	PendingRemoteChanges map[string]time.Time          `json:"pending_remote_changes,omitempty"`
	Items                map[string]SnapshotItem       `json:"items"`
	Collections          map[string]CollectionSnapshot `json:"collections,omitempty"`
}

type Store struct {
	dir  string
	root string
}

func NewStore(root string) *Store {
	return &Store{dir: filepath.Join(root, ".portfolio", "sync"), root: root}
}

func (s *Store) path(remote string) string {
	return filepath.Join(s.dir, remote+".json")
}

func (s *Store) Load(remote string) (Snapshot, error) {
	b, err := os.ReadFile(s.path(remote))
	if errors.Is(err, os.ErrNotExist) {
		return Snapshot{
			Remote:               remote,
			Items:                map[string]SnapshotItem{},
			Collections:          map[string]CollectionSnapshot{},
			PendingRemoteChanges: map[string]time.Time{},
		}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	var snapshot Snapshot
	if err := json.Unmarshal(b, &snapshot); err != nil {
		return Snapshot{}, fmt.Errorf("decode sync snapshot: %w", err)
	}
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	if snapshot.Collections == nil {
		snapshot.Collections = map[string]CollectionSnapshot{}
	}
	if snapshot.PendingRemoteChanges == nil {
		snapshot.PendingRemoteChanges = map[string]time.Time{}
	}
	return snapshot, nil
}

// MarkRemoteFullScan records a completed end-to-end verification. Callers do
// this only after work items, milestones and tracked collections all planned
// successfully, so a failed later phase cannot suppress the next verification.
func (s *Store) MarkRemoteFullScan(remote string, at time.Time) error {
	snapshot, err := s.Load(remote)
	if err != nil {
		return err
	}
	snapshot.Remote = remote
	snapshot.RemoteFullScanAt = at.UTC()
	return s.Save(snapshot)
}

func (s *Store) Save(snapshot Snapshot) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := fsutil.WriteFileAtomic(s.path(snapshot.Remote), b, 0o644); err != nil {
		return fmt.Errorf("write sync snapshot: %w", err)
	}
	return nil
}

// RecordImportedWorkItem records a three-way-sync baseline immediately after a
// GitLab import or refresh has written the remote state into local Markdown.
// This is deliberately not used for skipped imports because the existing local
// file may have diverged from GitLab.
func (s *Store) RecordImportedWorkItem(remoteName string, item *domain.WorkItem, remoteItem gitlabremote.WorkItem) error {
	if s == nil || item == nil {
		return nil
	}
	remoteName = strings.TrimSpace(remoteName)
	if remoteName == "" {
		return fmt.Errorf("sync baseline remote name is required")
	}
	ref, ok := item.Remotes[remoteName]
	if !ok || strings.TrimSpace(ref.ID) == "" {
		return fmt.Errorf("work item %s has no remote mapping for %q", item.ID, remoteName)
	}

	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	snapshot.Remote = remoteName
	snapshot.RefreshedAt = time.Now().UTC()
	snapshot.Items[item.ID] = SnapshotItem{
		ID:              item.ID,
		Kind:            item.Kind,
		Title:           item.Title,
		State:           item.State,
		Checksum:        Checksum(item),
		RemoteID:        ref.ID,
		Reference:       ref.Reference,
		RemoteUpdatedAt: remoteItem.UpdatedAt,
		RemoteChecksum:  RemoteWorkItemChecksum(remoteItem),
	}
	delete(snapshot.PendingRemoteChanges, ref.ID)
	return s.Save(snapshot)
}

// RecordImportedMilestone is the milestone equivalent of
// RecordImportedWorkItem.
func (s *Store) RecordImportedMilestone(remoteName string, milestone *domain.Milestone, remoteMilestone gitlabremote.Milestone) error {
	if s == nil || milestone == nil {
		return nil
	}
	remoteName = strings.TrimSpace(remoteName)
	if remoteName == "" {
		return fmt.Errorf("sync baseline remote name is required")
	}
	ref, ok := milestone.Remotes[remoteName]
	if !ok || strings.TrimSpace(ref.ID) == "" {
		return fmt.Errorf("milestone %s has no remote mapping for %q", milestone.ID, remoteName)
	}

	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	if snapshot.Items == nil {
		snapshot.Items = map[string]SnapshotItem{}
	}
	var remoteUpdatedAt time.Time
	if strings.TrimSpace(remoteMilestone.UpdatedAt) != "" {
		remoteUpdatedAt, _ = time.Parse(time.RFC3339, remoteMilestone.UpdatedAt)
	}
	snapshot.Remote = remoteName
	snapshot.RefreshedAt = time.Now().UTC()
	snapshot.Items[milestone.ID] = SnapshotItem{
		ID:              milestone.ID,
		Kind:            domain.KindMilestone,
		Title:           milestone.Title,
		State:           milestone.State,
		Checksum:        ChecksumMilestone(milestone),
		RemoteID:        ref.ID,
		Reference:       ref.Reference,
		RemoteUpdatedAt: remoteUpdatedAt,
		RemoteChecksum:  RemoteMilestoneChecksum(remoteMilestone),
	}
	return s.Save(snapshot)
}

type Planner struct {
	store *Store
}

func NewPlanner(store *Store) *Planner { return &Planner{store: store} }

func (p *Planner) Plan(remote string, items []*domain.WorkItem) (Plan, error) {
	snapshot, err := p.store.Load(remote)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{GeneratedAt: time.Now().UTC(), Offline: true}
	if !snapshot.RefreshedAt.IsZero() {
		t := snapshot.RefreshedAt
		plan.BaseTime = &t
	}

	for _, item := range items {
		checksum := Checksum(item)
		previous, known := snapshot.Items[item.ID]
		remoteRef, linked := item.Remotes[remote]

		change := Change{Kind: item.Kind, ID: item.ID, Title: item.Title, Remote: remote, Checksum: checksum}
		switch {
		case !linked:
			change.Action = ActionCreate
		case !known:
			change.Action = ActionUpdate
			change.Fields = []string{"remote state unknown"}
		case previous.Checksum != checksum:
			if item.State == "closed" && previous.State != "closed" {
				change.Action = ActionClose
				change.Fields = []string{"state"}
			} else {
				change.Action = ActionUpdate
				change.Fields = changedFields(previous, item)
			}
		default:
			change.Action = ActionNoop
		}
		if linked && change.Remote == "" {
			change.Remote = remoteRef.ID
		}
		plan.Changes = append(plan.Changes, change)
	}

	sort.Slice(plan.Changes, func(i, j int) bool {
		if plan.Changes[i].Kind == plan.Changes[j].Kind {
			return plan.Changes[i].Title < plan.Changes[j].Title
		}
		return plan.Changes[i].Kind < plan.Changes[j].Kind
	})
	return plan, nil
}

func changedFields(previous SnapshotItem, item *domain.WorkItem) []string {
	fields := make([]string, 0, 3)
	if previous.Title != item.Title {
		fields = append(fields, "title")
	}
	if previous.State != item.State {
		fields = append(fields, "state")
	}
	if len(fields) == 0 {
		fields = append(fields, "description/metadata")
	}
	return fields
}

func normalizeManagedDescription(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimRight(s, "\n")
}

func Checksum(item *domain.WorkItem) string {
	managed := struct {
		Title       string
		Description string
		State       string
		Status      string
		Weight      *int `json:",omitempty"`
		Parent      string
		Milestone   string
		Labels      []string
		Assignees   []string
		DependsOn   []string
	}{
		Title: item.Title, Description: normalizeManagedDescription(item.Description), State: item.State, Status: item.Status, Weight: item.Weight,
		Parent: item.Parent, Milestone: item.Milestone, Labels: item.Labels, Assignees: item.Assignees,
		DependsOn: item.DependsOn,
	}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func SnapshotFromItems(remote string, items []*domain.WorkItem) Snapshot {
	snapshot := Snapshot{Remote: remote, RefreshedAt: time.Now().UTC(), Items: map[string]SnapshotItem{}, PendingRemoteChanges: map[string]time.Time{}}
	for _, item := range items {
		ref, ok := item.Remotes[remote]
		if !ok {
			continue
		}
		snapshot.Items[item.ID] = SnapshotItem{
			ID: item.ID, Kind: item.Kind, Title: item.Title, State: item.State,
			Checksum: Checksum(item), RemoteID: ref.ID, Reference: ref.Reference,
		}
	}
	return snapshot
}

func ChecksumMilestone(m *domain.Milestone) string {
	managed := struct {
		Title, Description, State, StartDate, DueDate string
	}{m.Title, normalizeManagedDescription(m.Description), m.State, m.StartDate, m.DueDate}
	b, _ := json.Marshal(managed)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func PlanMilestones(remote string, milestones []*domain.Milestone, snapshot Snapshot) []Change {
	changes := make([]Change, 0, len(milestones))
	for _, m := range milestones {
		checksum := ChecksumMilestone(m)
		previous, known := snapshot.Items[m.ID]
		_, linked := m.Remotes[remote]
		c := Change{Kind: domain.KindMilestone, ID: m.ID, Title: m.Title, Remote: remote, Checksum: checksum}
		switch {
		case !linked:
			c.Action = ActionCreate
		case !known || previous.Checksum != checksum:
			if m.State == "closed" && known && previous.State != "closed" {
				c.Action = ActionClose
				c.Fields = []string{"state"}
			} else {
				c.Action = ActionUpdate
				c.Fields = []string{"title/description/dates/state"}
			}
		default:
			c.Action = ActionNoop
		}
		changes = append(changes, c)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Title < changes[j].Title })
	return changes
}

// ForgetWorkItem removes everything the synchronization state of remoteName
// knows about a local work item: its baseline, a pending remote change and
// its membership of tracked collections. It is used when the item is deleted
// or unlinked locally, so the next plan does not reconcile a stale baseline.
func (s *Store) ForgetWorkItem(remoteName, localID, remoteID string) error {
	if s == nil {
		return nil
	}
	snapshot, err := s.Load(remoteName)
	if err != nil {
		return err
	}
	changed := false
	if _, ok := snapshot.Items[localID]; ok {
		delete(snapshot.Items, localID)
		changed = true
	}
	if remoteID != "" {
		if _, ok := snapshot.PendingRemoteChanges[remoteID]; ok {
			delete(snapshot.PendingRemoteChanges, remoteID)
			changed = true
		}
	}
	for key, collection := range snapshot.Collections {
		members := collection.Members[:0]
		for _, member := range collection.Members {
			if member.LocalID == localID || (remoteID != "" && member.RemoteID == remoteID) {
				changed = true
				continue
			}
			members = append(members, member)
		}
		collection.Members = members
		snapshot.Collections[key] = collection
	}
	if !changed {
		return nil
	}
	return s.Save(snapshot)
}

// FieldRemoteMissing is the only field of a blocked change whose GitLab work
// item is no longer returned: deleted, moved or inaccessible.
const FieldRemoteMissing = "remote missing"

// IsRemoteMissing reports whether c is blocked because its GitLab work item
// is no longer returned.
func (c Change) IsRemoteMissing() bool {
	return c.Action == ActionBlocked && len(c.Fields) == 1 && c.Fields[0] == FieldRemoteMissing
}
