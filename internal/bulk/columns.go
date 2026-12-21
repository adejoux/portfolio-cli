// Package bulk describes the Excel workbook used to create many epics at once
// and writes the empty workbook to fill in.
package bulk

// Sheet names of the workbook.
const (
	SheetEpics = "Epics"
	SheetLists = "Lists"
	SheetHelp  = "Help"
)

// Headers of the Epics sheet. An epic has at most one parent and as many
// labels as there are label columns.
const (
	ColumnKey         = "key"
	ColumnTitle       = "title"
	ColumnParent      = "parent"
	ColumnMilestone   = "milestone"
	ColumnLabel1      = "label 1"
	ColumnLabel2      = "label 2"
	ColumnLabel3      = "label 3"
	ColumnAssignee    = "assignee"
	ColumnWeight      = "weight"
	ColumnDescription = "description"
)

// column is one column of the Epics sheet, in sheet order.
type column struct {
	header string
	width  float64
	list   listName // values offered in a drop-down list, if any
	help   string
}

var columns = []column{
	{ColumnKey, 16, "", "Optional. A short name of your choice, unique in this sheet, used in the parent column of other rows."},
	{ColumnTitle, 44, "", "Required. The epic title."},
	{ColumnParent, 36, listParents, "Optional, one parent only. An existing epic from the list, or the key of another row."},
	{ColumnMilestone, 24, listMilestones, "Optional. An existing milestone."},
	{ColumnLabel1, 20, listLabels, "Optional. An epic can only use labels of the GitLab group."},
	{ColumnLabel2, 20, listLabels, "Optional. A second label."},
	{ColumnLabel3, 20, listLabels, "Optional. A third label."},
	{ColumnAssignee, 20, listAssignees, "Optional. A GitLab username."},
	{ColumnWeight, 10, "", "Optional. A whole number, zero or greater."},
	{ColumnDescription, 60, "", "Optional. Markdown. When empty, the default epic template is used."},
}
