package server

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/service"
)

// watchPortfolio uses a lightweight filesystem fingerprint rather than adding a
// process-global watcher dependency. The externally observable contract is the
// same: Markdown/YAML changes trigger a reload and an SSE portfolio.changed
// event. The interval is intentionally short for local interactive use.
func watchPortfolio(
	ctx context.Context,
	cfg config.Config,
	readModel *service.ReadModel,
	broker *eventBroker,
	interval time.Duration,
	onError func(error),
) {
	if interval <= 0 {
		interval = 750 * time.Millisecond
	}
	paths := portfolioWatchPaths(cfg)
	last, err := fingerprint(paths)
	if err != nil && onError != nil {
		onError(err)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			current, err := fingerprint(paths)
			if err != nil {
				if onError != nil {
					onError(err)
				}
				continue
			}
			if current == last {
				continue
			}
			last = current
			snapshot, err := readModel.Load(ctx)
			if err != nil {
				if onError != nil {
					onError(err)
				}
				broker.publish(Event{
					Type: "portfolio.reload_failed",
					Data: map[string]any{"error": err.Error()},
				})
				continue
			}
			broker.publish(Event{
				Type:     "portfolio.changed",
				Revision: snapshot.Revision,
				Data: map[string]any{
					"epics":      len(snapshot.Epics),
					"issues":     len(snapshot.Issues),
					"projects":   len(snapshot.Projects),
					"milestones": len(snapshot.Milestones),
				},
			})
		}
	}
}

func portfolioWatchPaths(cfg config.Config) []string {
	root := cfg.Storage.Root
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	return []string{
		filepath.Join(root, cfg.Storage.IssuesDir),
		filepath.Join(root, cfg.Storage.EpicsDir),
		filepath.Join(root, cfg.Storage.ProjectsDir),
		filepath.Join(root, cfg.Storage.MilestonesDir),
	}
}

func fingerprint(paths []string) (string, error) {
	var entries []string
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".md" && ext != ".yaml" && ext != ".yml" {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			entries = append(entries, fmt.Sprintf("%s:%d:%d", path, info.Size(), info.ModTime().UnixNano()))
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}
	sort.Strings(entries)
	return strings.Join(entries, "|"), nil
}
