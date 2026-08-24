package sync

import (
	"github.com/example/portfolio-cli/internal/domain"
	"github.com/example/portfolio-cli/internal/portfolio"
)

// PortfolioIndex is kept as an alias for compatibility. The index belongs to
// the portfolio domain and is shared by sync, TUI and server code.
type PortfolioIndex = portfolio.PortfolioIndex

func NewPortfolioIndex(
	items []*domain.WorkItem,
	milestones []*domain.Milestone,
	projects []*domain.Project,
	remoteName string,
) *PortfolioIndex {
	return portfolio.NewPortfolioIndex(items, milestones, projects, remoteName)
}
