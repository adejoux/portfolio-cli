package gitlab

import "testing"

func TestChooseStatusInputFieldPrefersStatus(t *testing.T) {
	fields := []statusInputField{{Name: "statusId"}, {Name: "status"}}
	if got := chooseStatusInputField(fields); got != "status" {
		t.Fatalf("field=%q, want status", got)
	}
}

func TestChooseStatusInputFieldSupportsStatusID(t *testing.T) {
	fields := []statusInputField{{Name: "statusId"}}
	if got := chooseStatusInputField(fields); got != "statusId" {
		t.Fatalf("field=%q, want statusId", got)
	}
}

func TestChooseStatusInputFieldSupportsLegacyName(t *testing.T) {
	fields := []statusInputField{{Name: "name"}}
	if got := chooseStatusInputField(fields); got != "name" {
		t.Fatalf("field=%q, want name", got)
	}
}
