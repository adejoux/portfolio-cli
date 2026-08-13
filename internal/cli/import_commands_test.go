package cli

import "testing"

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
