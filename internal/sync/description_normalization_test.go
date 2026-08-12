package sync

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	gitlabremote "github.com/example/portfolio-cli/internal/remote/gitlab"
)

func TestNormalizeManagedDescriptionIgnoresTrailingNewline(t *testing.T) {
	if normalizeManagedDescription("hello\n") != normalizeManagedDescription("hello") {
		t.Fatal("trailing newline should not affect managed description")
	}
}

func TestNormalizeManagedDescriptionNormalizesCRLF(t *testing.T) {
	if normalizeManagedDescription("a\r\nb\r\n") != "a\nb" {
		t.Fatalf("unexpected normalized description %q", normalizeManagedDescription("a\r\nb\r\n"))
	}
}

func TestMilestoneDescriptionTrailingNewlineDoesNotDiff(t *testing.T) {
	local := &domain.Milestone{
		Title:       "2026 Q3",
		Description: "Quarter three\n",
		State:       "active",
	}
	remote := gitlabremote.Milestone{
		Title:       "2026 Q3",
		Description: "Quarter three",
		State:       "active",
	}
	l, r := milestoneStates(local, remote)
	diffs := DiffStates(l, r, domain.KindMilestone)
	for _, d := range diffs {
		if d.Field == "description" {
			t.Fatalf("unexpected description diff: %#v", d)
		}
	}
}

func TestMilestoneChecksumIgnoresTrailingNewline(t *testing.T) {
	a := &domain.Milestone{Title: "M", Description: "text", State: "active"}
	b := &domain.Milestone{Title: "M", Description: "text\n", State: "active"}
	if ChecksumMilestone(a) != ChecksumMilestone(b) {
		t.Fatal("milestone checksum should ignore trailing newline")
	}
}
