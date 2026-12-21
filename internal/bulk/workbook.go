package bulk

import (
	"errors"
	"fmt"

	"github.com/xuri/excelize/v2"
)

// lastRow is the last row of the Epics sheet prepared for input.
const lastRow = 1001

// textFormat is Excel's built-in "Text" number format. It keeps Excel from
// turning a typed "1-2" into a date or "=x" into a formula.
const textFormat = 49

// EpicWorkbook returns an .xlsx file with an empty Epics sheet, the lists
// behind its drop-downs and a help sheet.
func EpicWorkbook(lists Lists) (_ []byte, err error) {
	f := excelize.NewFile()
	defer func() { err = errors.Join(err, f.Close()) }()

	if err := f.SetSheetName(f.GetSheetName(0), SheetEpics); err != nil {
		return nil, err
	}
	for _, sheet := range []string{SheetLists, SheetHelp} {
		if _, err := f.NewSheet(sheet); err != nil {
			return nil, err
		}
	}
	header, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Color: "FFFFFF"},
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"4B3F8F"}},
		Alignment: &excelize.Alignment{Vertical: "center"},
	})
	if err != nil {
		return nil, err
	}
	sizes, err := writeLists(f, lists, header)
	if err != nil {
		return nil, fmt.Errorf("write %s sheet: %w", SheetLists, err)
	}
	if err := writeEpics(f, sizes, header); err != nil {
		return nil, fmt.Errorf("write %s sheet: %w", SheetEpics, err)
	}
	if err := writeHelp(f, header); err != nil {
		return nil, fmt.Errorf("write %s sheet: %w", SheetHelp, err)
	}
	b, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// writeLists writes one column per list and names its range. It returns the
// size of each list.
func writeLists(f *excelize.File, lists Lists, header int) (map[listName]int, error) {
	sizes := map[listName]int{}
	for i, list := range []struct {
		name   listName
		title  string
		values []string
	}{
		{listParents, "Open epics", lists.Parents},
		{listMilestones, "Active milestones", lists.Milestones},
		{listLabels, "Labels", lists.Labels},
		{listAssignees, "GitLab users", lists.Assignees},
	} {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return nil, err
		}
		if err := writeHeader(f, SheetLists, col, list.title, 36, header); err != nil {
			return nil, err
		}
		for row, value := range list.values {
			if err := f.SetCellStr(SheetLists, fmt.Sprintf("%s%d", col, row+2), value); err != nil {
				return nil, err
			}
		}
		sizes[list.name] = len(list.values)
		if len(list.values) == 0 {
			continue
		}
		if err := f.SetDefinedName(&excelize.DefinedName{
			Name:     string(list.name),
			RefersTo: fmt.Sprintf("%s!$%s$2:$%s$%d", SheetLists, col, col, len(list.values)+1),
		}); err != nil {
			return nil, err
		}
	}
	return sizes, freezeHeader(f, SheetLists)
}

func writeEpics(f *excelize.File, sizes map[listName]int, header int) error {
	text, err := f.NewStyle(&excelize.Style{NumFmt: textFormat, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}})
	if err != nil {
		return err
	}
	number, err := f.NewStyle(&excelize.Style{NumFmt: 1, Alignment: &excelize.Alignment{Vertical: "top"}})
	if err != nil {
		return err
	}
	for i, column := range columns {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return err
		}
		style := text
		if column.header == ColumnWeight {
			style = number
		}
		if err := f.SetColStyle(SheetEpics, col, style); err != nil {
			return err
		}
		if err := writeHeader(f, SheetEpics, col, column.header, column.width, header); err != nil {
			return err
		}
		if err := addValidation(f, column, fmt.Sprintf("%s2:%s%d", col, col, lastRow), sizes); err != nil {
			return err
		}
	}
	return freezeHeader(f, SheetEpics)
}

// addValidation offers the column's list. Other values only raise a warning:
// a parent may be the key of another row, and the lists may be out of date.
func addValidation(f *excelize.File, column column, cells string, sizes map[listName]int) error {
	validation := excelize.NewDataValidation(true)
	validation.SetSqref(cells)
	switch {
	case column.header == ColumnWeight:
		if err := validation.SetRange(0, "", excelize.DataValidationTypeWhole, excelize.DataValidationOperatorGreaterThanOrEqual); err != nil {
			return err
		}
		validation.SetError(excelize.DataValidationErrorStyleStop, "Invalid weight", "Enter a whole number, zero or greater.")
	case sizes[column.list] > 0:
		validation.SetSqrefDropList(string(column.list))
		message := "This value is not in the Lists sheet. Keep it?"
		if column.list == listParents {
			message = "This is not an existing epic. Keep it if it is the key of another row."
		}
		validation.SetError(excelize.DataValidationErrorStyleWarning, "Not in the list", message)
	default:
		return nil
	}
	return f.AddDataValidation(SheetEpics, validation)
}

func writeHelp(f *excelize.File, header int) error {
	wrap, err := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}})
	if err != nil {
		return err
	}
	if err := f.SetColStyle(SheetHelp, "A:B", wrap); err != nil {
		return err
	}
	if err := writeHeader(f, SheetHelp, "A", "Column", 24, header); err != nil {
		return err
	}
	if err := writeHeader(f, SheetHelp, "B", "How to fill it in", 90, header); err != nil {
		return err
	}
	rows := make([][2]string, 0, len(columns)+4)
	for _, column := range columns {
		rows = append(rows, [2]string{column.header, column.help})
	}
	rows = append(rows,
		[2]string{},
		[2]string{"One row per epic", "Fill in the Epics sheet. Keep its header row; empty rows are ignored."},
		[2]string{"Epics below a new epic", `Give the first one a key, for example "identity", and write "identity" in the parent column of the others.`},
		[2]string{"Lists", "They were current when this file was generated. Generate a new file to refresh them."},
	)
	for i, row := range rows {
		for j, value := range row {
			cell, err := excelize.CoordinatesToCellName(j+1, i+2)
			if err != nil {
				return err
			}
			if err := f.SetCellStr(SheetHelp, cell, value); err != nil {
				return err
			}
		}
	}
	return freezeHeader(f, SheetHelp)
}

func writeHeader(f *excelize.File, sheet, col, title string, width float64, style int) error {
	if err := f.SetColWidth(sheet, col, col, width); err != nil {
		return err
	}
	if err := f.SetCellStr(sheet, col+"1", title); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, col+"1", col+"1", style)
}

func freezeHeader(f *excelize.File, sheet string) error {
	return f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}
