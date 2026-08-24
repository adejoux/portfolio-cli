package usercache

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const Version = 1

type User struct {
	Username  string    `json:"username"`
	Name      string    `json:"name,omitempty"`
	FetchedAt time.Time `json:"fetchedAt"`
}

type Directory struct {
	Version int             `json:"version"`
	Users   map[string]User `json:"users"`
}

type Store struct {
	dir string
}

// cacheMu serializes cache updates across Store instances in this process.
// Import, sync and server refresh paths intentionally create independent stores
// that can target the same remote cache file.
var cacheMu sync.Mutex

func NewStore(root string) *Store {
	return &Store{dir: filepath.Join(root, ".portfolio", "cache", "users")}
}

func normalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func safeRemoteName(remote string) string {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return "default"
	}
	replacer := strings.NewReplacer("/", "_", "\\", "_", string(filepath.Separator), "_")
	return replacer.Replace(remote)
}

func (s *Store) path(remote string) string {
	return filepath.Join(s.dir, safeRemoteName(remote)+".json")
}

func (s *Store) Load(remote string) (Directory, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	return s.loadUnlocked(remote)
}

func (s *Store) loadUnlocked(remote string) (Directory, error) {
	b, err := os.ReadFile(s.path(remote))
	if errors.Is(err, os.ErrNotExist) {
		return Directory{Version: Version, Users: map[string]User{}}, nil
	}
	if err != nil {
		return Directory{}, err
	}
	var directory Directory
	if err := json.Unmarshal(b, &directory); err != nil {
		return Directory{}, fmt.Errorf("decode GitLab user cache: %w", err)
	}
	if directory.Version == 0 {
		directory.Version = Version
	}
	if directory.Users == nil {
		directory.Users = map[string]User{}
	}
	return directory, nil
}

func (s *Store) Upsert(remote string, users []User) error {
	if len(users) == 0 {
		return nil
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()

	directory, err := s.loadUnlocked(remote)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	changed := false
	for _, user := range users {
		username := strings.TrimSpace(user.Username)
		key := normalizeUsername(username)
		if key == "" {
			continue
		}
		fetchedAt := user.FetchedAt.UTC()
		if fetchedAt.IsZero() {
			fetchedAt = now
		}
		next := User{Username: username, Name: strings.TrimSpace(user.Name), FetchedAt: fetchedAt}
		previous, ok := directory.Users[key]
		if !ok || previous.Username != next.Username || previous.Name != next.Name || previous.FetchedAt.Before(next.FetchedAt) {
			directory.Users[key] = next
			changed = true
		}
	}
	if !changed {
		return nil
	}
	directory.Version = Version
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(directory, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	path := s.path(remote)
	tmp, err := os.CreateTemp(s.dir, ".users-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("write GitLab user cache: %w", err)
	}
	return nil
}

func (d Directory) SortedUsers() []User {
	out := make([]User, 0, len(d.Users))
	for _, user := range d.Users {
		out = append(out, user)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Username) < strings.ToLower(out[j].Username)
	})
	return out
}
