package bulk

import (
	"bytes"
	"slices"
	"testing"

	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/xuri/excelize/v2"
)

func open(t *testing.T, lists Lists) *excelize.File {
	t.Helper()
	b, err := EpicWorkbook(lists)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestEpicWorkbook(t *testing.T) {
	f := open(t, Lists{Parents: []string{"=Roadmap"}, Labels: []string{"backend", "type::feature"}})

	rows, err := f.GetRows(SheetEpics)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"key", "title", "parent", "milestone", "label 1", "label 2", "label 3", "assignee", "weight", "description"}
	if len(rows) != 1 || !slices.Equal(rows[0], want) {
		t.Fatalf("Epics sheet = %q", rows)
	}
	if formula, _ := f.GetCellFormula(SheetLists, "A2"); formula != "" {
		t.Fatalf("a title became the formula %q", formula)
	}
	if value, _ := f.GetCellValue(SheetLists, "A2"); value != "=Roadmap" {
		t.Fatalf("parent = %q", value)
	}

	names := map[string]string{}
	for _, name := range f.GetDefinedName() {
		names[name.Name] = name.RefersTo
	}
	if len(names) != 2 || names["list_parents"] != "Lists!$A$2:$A$2" || names["list_labels"] != "Lists!$C$2:$C$3" {
		t.Fatalf("defined names = %v", names)
	}

	validations, err := f.GetDataValidations(SheetEpics)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, v := range validations {
		got[v.Sqref] = v.Formula1
	}
	// Empty lists (milestones, assignees) get no drop-down.
	wantLists := map[string]string{"C2:C1001": "list_parents", "E2:E1001": "list_labels", "F2:F1001": "list_labels", "G2:G1001": "list_labels", "I2:I1001": "0"}
	if len(got) != len(wantLists) {
		t.Fatalf("validations = %v", got)
	}
	for cells, formula := range wantLists {
		if got[cells] != formula {
			t.Errorf("validation of %s = %q, want %q", cells, got[cells], formula)
		}
	}
}

func TestParentValues(t *testing.T) {
	got := ParentValues([]*domain.WorkItem{
		{ID: "epc_1", Title: "Roadmap", State: "open"},
		{ID: "epc_2", Title: "roadmap", State: "closed"},
		{ID: "epc_3", Title: "Audit", State: "open"},
		{ID: "epc_4", Title: "Old", State: "closed"},
	})
	if want := []string{"Audit", "Roadmap [epc_1]"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestMilestoneValuesSkipsClosed(t *testing.T) {
	got := MilestoneValues([]*domain.Milestone{{ID: "mil_1", Title: "Q3", State: "active"}, {ID: "mil_2", Title: "Q2", State: "closed"}})
	if !slices.Equal(got, []string{"Q3"}) {
		t.Fatalf("got %q", got)
	}
}
