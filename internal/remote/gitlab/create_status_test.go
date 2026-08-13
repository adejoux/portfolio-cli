package gitlab

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestBuildWorkItemCreateInputNeverSendsStatusWidget(t *testing.T) {
	item := &domain.WorkItem{
		Kind:        domain.KindIssue,
		Title:       "Issue with status",
		Description: "test",
		Status:      "In progress",
	}
	input := buildWorkItemCreateInput(CreateInput{
		NamespacePath: "group/project",
		TypeID:        "gid://gitlab/WorkItems::Type/1",
		Item:          item,
	})

	if _, ok := input["statusWidget"]; ok {
		t.Fatalf("statusWidget must not be sent during workItemCreate: %#v", input)
	}
}

func TestBuildWorkItemUpdateInputCanSetStatusAfterCreate(t *testing.T) {
	status := "gid://gitlab/WorkItems::Statuses::Status/123"
	input := buildWorkItemUpdateInput("gid://gitlab/WorkItem/42", UpdateInput{
		StatusID: &status,
	})

	widget, ok := input["statusWidget"].(map[string]any)
	if !ok {
		t.Fatalf("statusWidget missing from update input: %#v", input)
	}
	if got := widget["statusId"]; got != status {
		t.Fatalf("statusId=%#v, want %q", got, status)
	}
	if len(input) != 2 {
		t.Fatalf("status-only update should contain id + statusWidget, got %#v", input)
	}
}
