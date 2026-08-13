package sync

import "testing"

func TestSameMilestoneIDAcceptsGlobalAndNumericForms(t *testing.T) {
	if !sameMilestoneID("gid://gitlab/Milestone/123", "123") {
		t.Fatal("global and numeric milestone IDs should match")
	}
	if sameMilestoneID("gid://gitlab/Milestone/123", "456") {
		t.Fatal("different milestones should not match")
	}
}
