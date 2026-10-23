package server

import (
	"testing"

	gitlabremote "github.com/adejoux/portfolio-cli/internal/remote/gitlab"
)

func TestMergeBoardStatusNamesMatchesTUIOrderAndPreservesCustomStatuses(t *testing.T) {
	got := mergeBoardStatusNames([]gitlabremote.WorkItemStatus{
		{ID: "gid://gitlab/WorkItemStatus/1", Name: "Ready", Category: "to_do"},
		{ID: "gid://gitlab/WorkItemStatus/2", Name: "In progress", Category: "in_progress"},
		{ID: "duplicate", Name: "ready", Category: "to_do"},
	})

	names := make([]string, 0, len(got))
	for _, status := range got {
		names = append(names, status.Name)
	}
	want := []string{"Ready", "In progress", "To do", "Done", "Won't do", "Duplicate"}
	if len(names) != len(want) {
		t.Fatalf("names=%#v want=%#v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names[%d]=%q want=%q full=%#v", i, names[i], want[i], names)
		}
	}
	if got[0].ID == "" || got[0].Category != "to_do" {
		t.Fatalf("remote status metadata lost: %#v", got[0])
	}
}
