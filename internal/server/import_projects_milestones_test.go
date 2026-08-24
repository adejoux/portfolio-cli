package server

import "testing"

func TestProjectPathWithinGroup(t *testing.T) {
	tests := []struct {
		project string
		group   string
		want    bool
	}{
		{"platform/api", "platform", true},
		{"platform/sub/api", "platform", true},
		{"Platform/Sub/API", "platform", true},
		{"other/api", "platform", false},
		{"platform-other/api", "platform", false},
		{"", "platform", false},
	}
	for _, tt := range tests {
		if got := projectPathWithinGroup(tt.project, tt.group); got != tt.want {
			t.Fatalf("projectPathWithinGroup(%q,%q)=%v want %v", tt.project, tt.group, got, tt.want)
		}
	}
}
