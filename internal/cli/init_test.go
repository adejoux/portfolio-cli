package cli

import "testing"

func TestInitThenCreateWorkItems(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"init"},
		{"project", "create", "--name", "Platform API", "--gitlab-path", "acme/platform/api"},
		{"epic", "create", "--title", "Roadmap"},
		{"issue", "create", "--title", "First issue", "--project", "platform-api"},
		{"validate"},
	} {
		cmd := newRoot()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("portfolio %v: %v", args, err)
		}
	}
}
