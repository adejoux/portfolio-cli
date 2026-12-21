package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func run(t *testing.T, args ...string) error {
	t.Helper()
	cmd := newRoot()
	cmd.SetArgs(args)
	return cmd.Execute()
}

func listedLabels(t *testing.T, path string) []string {
	t.Helper()
	f, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cols, err := f.GetCols("Lists")
	if err != nil {
		t.Fatal(err)
	}
	labels := cols[2][1:]
	return slices.DeleteFunc(labels, func(s string) bool { return s == "" })
}

func TestEpicTemplate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/api/v4/groups/portfolio%2Froadmap/labels" {
			t.Errorf("unexpected request %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") != "1" {
			fmt.Fprint(w, `[{"name":"alpha"}]`)
			return
		}
		fmt.Fprint(w, "["+strings.TrimSuffix(strings.Repeat(`{"name":"zeta"},`, 100), ",")+"]")
	}))
	defer server.Close()

	t.Chdir(t.TempDir())
	t.Setenv("GITLAB_TOKEN", "token")
	if err := run(t, "init"); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile("portfolio.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("portfolio.yaml", []byte(strings.Replace(string(config), "https://gitlab.example.com", server.URL, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(t, "epic", "create", "--title", "Roadmap", "--label", "local"); err != nil {
		t.Fatal(err)
	}

	if err := run(t, "epic", "template"); err != nil {
		t.Fatal(err)
	}
	if got := listedLabels(t, "epics.xlsx"); !slices.Equal(got, []string{"local"}) {
		t.Fatalf("offline labels = %q", got)
	}
	if err := run(t, "epic", "template", "--remote", "gitlab-main"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected an already exists error, got %v", err)
	}
	if err := run(t, "epic", "template", "--remote", "gitlab-main", "--force"); err != nil {
		t.Fatal(err)
	}
	if got := listedLabels(t, "epics.xlsx"); !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Fatalf("group labels = %q", got)
	}
	if err := run(t, "epic", "template", "--remote", "nope", "--force"); err == nil {
		t.Fatal("expected an unknown remote error")
	}
}
