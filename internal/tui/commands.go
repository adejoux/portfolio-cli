package tui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/adejoux/portfolio-cli/internal/config"
	"github.com/adejoux/portfolio-cli/internal/domain"
	"github.com/adejoux/portfolio-cli/internal/markdown"
)

func (m Model) loadCmd() tea.Cmd {
	cfg := m.cfg
	return func() tea.Msg {
		items := markdown.New(cfg)
		epics, err := items.List(domain.KindEpic)
		if err != nil {
			return loadedMsg{err: err}
		}
		issues, err := items.List(domain.KindIssue)
		if err != nil {
			return loadedMsg{err: err}
		}
		projects, err := markdown.NewProjectRepository(cfg).List()
		if err != nil {
			return loadedMsg{err: err}
		}
		milestones, err := markdown.NewMilestoneRepository(cfg).List()
		return loadedMsg{epics: epics, issues: issues, projects: projects, milestones: milestones, err: err}
	}
}

func editorCmd(path string) tea.Cmd {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return func() tea.Msg {
			return editorFinishedMsg{err: fmt.Errorf("no editor configured: set VISUAL or EDITOR")}
		}
	}
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "portfolio-editor", path)
	return tea.ExecProcess(cmd, func(err error) tea.Msg { return editorFinishedMsg{err: err} })
}

func (m *Model) openSelectedInBrowser() tea.Cmd {
	r, ok := m.selected()
	if !ok || r.Synthetic {
		m.status = "Select an item with a web page first"
		return nil
	}
	url := strings.TrimSpace(r.RemoteURL)
	if url == "" {
		m.status = "Selected item has no web page"
		return nil
	}
	m.status = "Opening web page…"
	return openBrowserCmd(url)
}

func openBrowserCmd(url string) tea.Cmd {
	return func() tea.Msg {
		var command *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			command = exec.Command("open", url)
		case "windows":
			command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			command = exec.Command("xdg-open", url)
		}
		if err := command.Start(); err != nil {
			return browserOpenedMsg{url: url, err: err}
		}
		_ = command.Process.Release()
		return browserOpenedMsg{url: url}
	}
}

func selectRemote(cfg config.Config, requested string) (string, error) {
	if requested != "" {
		if _, ok := cfg.Remotes[requested]; !ok {
			return "", fmt.Errorf("remote %q is not configured", requested)
		}
		return requested, nil
	}
	if len(cfg.Remotes) == 0 {
		return "", nil
	}
	if len(cfg.Remotes) > 1 {
		return "", fmt.Errorf("multiple remotes configured; select one with --remote")
	}
	for name := range cfg.Remotes {
		return name, nil
	}
	return "", nil
}
