package gitlab

import (
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
)

func TestBuildWorkItemCreateInputHasNoStatusWidget(t *testing.T) {
	weight := 5
	item := &domain.WorkItem{
		Title:       "New issue",
		Description: "description",
		Status:      "In progress",
		Weight:      &weight,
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
	widget, ok := input["weightWidget"].(map[string]any)
	if !ok || widget["weight"] != 5 {
		t.Fatalf("create weightWidget=%#v", input["weightWidget"])
	}
}
