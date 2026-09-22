package cli

import (
	"testing"

	"github.com/example/portfolio-cli/internal/domain"
	"github.com/spf13/cobra"
)

func TestImportCommandHierarchy(t *testing.T) {
	cmd := newImportCmd()
	want := map[string]bool{
		"project":   false,
		"issue":     false,
		"epic":      false,
		"milestone": false,
		"file":      false,
	}
	for _, child := range cmd.Commands() {
		if _, ok := want[child.Name()]; ok {
			want[child.Name()] = true
		}
	}
	for name, found := range want {
		if !found {
			t.Fatalf("missing import subcommand %q", name)
		}
	}
}

func TestMilestoneManagementNoLongerContainsImport(t *testing.T) {
	cmd := newMilestoneCmd()
	for _, child := range cmd.Commands() {
		if child.Name() == "import" {
			t.Fatal("milestone import must live under `portfolio import milestone`")
		}
	}
}

func TestCollectionsContainRefresh(t *testing.T) {
	for name, cmd := range map[string]*cobra.Command{
		"project":   newProjectCmd(),
		"milestone": newMilestoneCmd(),
		"epic":      newKindCmd(domain.KindEpic),
	} {
		found := false
		for _, child := range cmd.Commands() {
			if child.Name() == "refresh" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing %s refresh subcommand", name)
		}
	}
}
