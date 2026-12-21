package bulk

import (
	"fmt"
	"strings"

	"github.com/adejoux/portfolio-cli/internal/completion"
	"github.com/adejoux/portfolio-cli/internal/domain"
)

// listName is both a column of the Lists sheet and an Excel defined name.
type listName string

const (
	listParents    listName = "list_parents"
	listMilestones listName = "list_milestones"
	listLabels     listName = "list_labels"
	listAssignees  listName = "list_assignees"
)

// Lists holds the values offered in the drop-down lists.
type Lists struct {
	Parents    []string
	Milestones []string
	Labels     []string
	Assignees  []string
}

// ParentValues returns the open epics by title.
func ParentValues(epics []*domain.WorkItem) []string {
	closed := map[string]bool{}
	for _, epic := range epics {
		closed[epic.ID] = strings.EqualFold(epic.State, "closed")
	}
	return references(completion.EpicOptions(epics), closed)
}

// MilestoneValues returns the active milestones by title.
func MilestoneValues(milestones []*domain.Milestone) []string {
	closed := map[string]bool{}
	for _, milestone := range milestones {
		closed[milestone.ID] = strings.EqualFold(milestone.State, "closed")
	}
	return references(completion.MilestoneOptions(milestones), closed)
}

// references names each option by its title, completed with its ID when
// another one, closed or not, has the same title.
func references(options []completion.Option, closed map[string]bool) []string {
	count := map[string]int{}
	for _, option := range options {
		count[strings.ToLower(option.Label)]++
	}
	var out []string
	for _, option := range options {
		if closed[option.Value] {
			continue
		}
		value := option.Label
		if count[strings.ToLower(value)] > 1 {
			value = fmt.Sprintf("%s [%s]", value, option.Value)
		}
		out = append(out, value)
	}
	return out
}

// Values returns the canonical value of each option.
func Values(options []completion.Option) []string {
	out := make([]string, 0, len(options))
	for _, option := range options {
		out = append(out, option.Value)
	}
	return out
}
