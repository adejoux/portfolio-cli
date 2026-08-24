package sync

import (
	"testing"
	"time"
)

func TestCollectionMemberKeyBridgesRESTAndGraphQLIdentity(t *testing.T) {
	member := CollectionMember{
		RemoteID:    "12345",
		IID:         "42",
		ProjectPath: "Platform/API",
	}
	if got, want := CollectionMemberKey(member), "platform/api#42"; got != want {
		t.Fatalf("key=%q want %q", got, want)
	}
}

func TestTrackedCurrentMembersKeepsClosedTrackedAndSkipsNewClosed(t *testing.T) {
	tracked := CollectionMember{IID: "1", ProjectPath: "platform/api", State: "open"}
	newOpen := CollectionMember{IID: "2", ProjectPath: "platform/api", State: "opened"}
	newClosed := CollectionMember{IID: "3", ProjectPath: "platform/api", State: "closed"}

	baseline := map[string]CollectionMember{
		CollectionMemberKey(tracked): tracked,
	}
	remote := []CollectionMember{
		{IID: "1", ProjectPath: "platform/api", State: "closed"},
		newOpen,
		newClosed,
	}

	got := trackedCurrentMembers(remote, baseline, false)
	keys := map[string]bool{}
	for _, member := range got {
		keys[CollectionMemberKey(member)] = true
	}
	if !keys["platform/api#1"] {
		t.Fatal("tracked issue disappeared merely because it closed")
	}
	if !keys["platform/api#2"] {
		t.Fatal("new open issue should be tracked")
	}
	if keys["platform/api#3"] {
		t.Fatal("new closed issue should be ignored when includeClosed=false")
	}

	got = trackedCurrentMembers(remote, baseline, true)
	keys = map[string]bool{}
	for _, member := range got {
		keys[CollectionMemberKey(member)] = true
	}
	if !keys["platform/api#3"] {
		t.Fatal("new closed issue should be tracked when includeClosed=true")
	}
}

func TestRecordCollectionBaselineRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())
	collection := CollectionSnapshot{
		Kind:          CollectionProject,
		LocalID:       "api",
		Title:         "API",
		RemotePath:    "platform/api",
		IncludeClosed: false,
		Members: []CollectionMember{
			{IID: "42", ProjectPath: "platform/api", Title: "OAuth"},
		},
	}
	if err := store.RecordCollectionBaseline("gitlab-main", collection); err != nil {
		t.Fatal(err)
	}
	snapshot, err := store.Load("gitlab-main")
	if err != nil {
		t.Fatal(err)
	}
	key := CollectionKey(CollectionProject, "api")
	got, ok := snapshot.Collections[key]
	if !ok {
		t.Fatalf("missing collection %q", key)
	}
	if got.RemotePath != "platform/api" || len(got.Members) != 1 {
		t.Fatalf("collection=%#v", got)
	}
	if got.RefreshedAt.IsZero() || time.Since(got.RefreshedAt) > time.Minute {
		t.Fatalf("unexpected refreshedAt=%s", got.RefreshedAt)
	}
}
