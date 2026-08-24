package server

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/service"
)

// portfolioWatcher tracks the last observed filesystem fingerprint. It is shared
// with server-side mutations so a successful API write can advance the watcher
// baseline immediately and avoid a duplicate reload/event on the next poll.
type portfolioWatcher struct {
	paths []string

	mu   sync.Mutex
	last string
}

func newPortfolioWatcher(cfg config.Config) *portfolioWatcher {
	return &portfolioWatcher{paths: portfolioWatchPaths(cfg)}
}

func (w *portfolioWatcher) init() error {
	current, err := fingerprint(w.paths)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.last = current
	w.mu.Unlock()
	return nil
}

func (w *portfolioWatcher) markCurrent() error {
	current, err := fingerprint(w.paths)
	if err != nil {
		return err
	}
	w.mu.Lock()
	w.last = current
	w.mu.Unlock()
	return nil
}

func (w *portfolioWatcher) changed() (bool, error) {
	current, err := fingerprint(w.paths)
	if err != nil {
		return false, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if current == w.last {
		return false, nil
	}
	w.last = current
	return true, nil
}

func (w *portfolioWatcher) run(
	ctx context.Context,
	readModel *service.ReadModel,
	broker *eventBroker,
	interval time.Duration,
	onError func(error),
) {
	if interval <= 0 {
		interval = 750 * time.Millisecond
	}
	if err := w.init(); err != nil && onError != nil {
		onError(err)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			changed, err := w.changed()
			if err != nil {
				if onError != nil {
					onError(err)
				}
				continue
			}
			if !changed {
				continue
			}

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
					"source":     "filesystem",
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
