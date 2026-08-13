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

func TestBuildWorkItemUpdateInputDefersStatusToSchemaAwareUpdate(t *testing.T) {
	status := "gid://gitlab/WorkItems::Statuses::Status/123"
	input := buildWorkItemUpdateInput("gid://gitlab/WorkItem/42", UpdateInput{StatusID: &status})
	if _, ok := input["statusWidget"]; ok {
		t.Fatalf("statusWidget must be added by schema-aware Update: %#v", input)
	}
}
