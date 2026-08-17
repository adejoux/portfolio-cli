package gitlab

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
)

func TestBuildWorkItemCreateInputHasNoStatusWidget(t *testing.T) {
	item := &domain.WorkItem{
		Title:       "New issue",
		Description: "description",
		Status:      "In progress",
	}
	input := buildWorkItemCreateInput(CreateInput{
		NamespacePath: "group/project",
		TypeID:        "gid://gitlab/WorkItems::Type/1",
		Item:          item,
	})
	if input["title"] != "New issue" {
		t.Fatalf("unexpected create input %#v", input)
	}
	if _, ok := input["statusWidget"]; ok {
		t.Fatalf("create must not send statusWidget: %#v", input)
	}
}
