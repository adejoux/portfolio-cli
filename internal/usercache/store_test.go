package usercache

import (
	"testing"
	"time"
)

func TestStoreRoundTripAndCaseInsensitiveKey(t *testing.T) {
	store := NewStore(t.TempDir())
	at := time.Date(2026, 8, 24, 14, 0, 0, 0, time.UTC)
	if err := store.Upsert("gitlab-main", []User{{Username: "Alice", Name: "Alice Martin", FetchedAt: at}}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	user, ok := got.Users["alice"]
	if !ok {
		t.Fatalf("users=%#v", got.Users)
	}
	if user.Username != "Alice" || user.Name != "Alice Martin" || !user.FetchedAt.Equal(at) {
		t.Fatalf("user=%#v", user)
	}
}

func TestStoreUpdatesDisplayName(t *testing.T) {
	store := NewStore(t.TempDir())
	if err := store.Upsert("gitlab-main", []User{{Username: "alice", Name: "Alice"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.Upsert("gitlab-main", []User{{Username: "alice", Name: "Alice Martin"}}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Users["alice"].Name != "Alice Martin" {
		t.Fatalf("user=%#v", got.Users["alice"])
	}
}
