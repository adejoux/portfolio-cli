package gitlab

import "testing"

func TestBuildWorkItemUpdateInputRenameAndAddLabelOnly(t *testing.T) {
	title := "orchestrator security"
	input := buildWorkItemUpdateInput(
		"gid://gitlab/WorkItem/134507",
		UpdateInput{
			Title:       &title,
			AddLabelIDs: []string{"gid://gitlab/GroupLabel/51142"},
		},
	)

	if len(input) != 3 {
		t.Fatalf("input has %d keys, want id/title/labelsWidget only: %#v", len(input), input)
	}
	if _, ok := input["descriptionWidget"]; ok {
		t.Fatal("unchanged description must not be sent")
	}
	if _, ok := input["hierarchyWidget"]; ok {
		t.Fatal("unchanged hierarchy must not be sent")
	}
	if _, ok := input["milestoneWidget"]; ok {
		t.Fatal("unchanged milestone must not be sent")
	}

	labels, ok := input["labelsWidget"].(map[string]any)
	if !ok {
		t.Fatalf("labelsWidget has unexpected type: %#v", input["labelsWidget"])
	}
	if _, ok := labels["removeLabelIds"]; ok {
		t.Fatal("empty removeLabelIds must be omitted")
	}
}

func TestBuildWorkItemUpdateInputCanExplicitlyClearWidgets(t *testing.T) {
	empty := ""
	input := buildWorkItemUpdateInput("gid://gitlab/WorkItem/1", UpdateInput{
		ParentID:    &empty,
		MilestoneID: &empty,
		SetWeight:   true,
	})
	hierarchy := input["hierarchyWidget"].(map[string]any)
	if hierarchy["parentId"] != nil {
		t.Fatalf("expected explicit parent clear, got %#v", hierarchy)
	}
	milestone := input["milestoneWidget"].(map[string]any)
	if milestone["milestoneId"] != nil {
		t.Fatalf("expected explicit milestone clear, got %#v", milestone)
	}
	weight := input["weightWidget"].(map[string]any)
	if weight["weight"] != nil {
		t.Fatalf("expected explicit weight clear, got %#v", weight)
	}
}
