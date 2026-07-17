package template

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	texttemplate "text/template"

	"github.com/example/portfolio-cli/internal/config"
	"github.com/example/portfolio-cli/internal/domain"
)

type Renderer struct{ cfg config.Config }

type Context struct {
	Item    *domain.WorkItem
	Title   string
	Project string
	Group   string
	Parent  string
}

func New(cfg config.Config) *Renderer { return &Renderer{cfg: cfg} }

func (r *Renderer) DefaultTemplate(kind domain.Kind) string {
	if kind == domain.KindEpic {
		return r.cfg.Templates.EpicDefault
	}
	return r.cfg.Templates.IssueDefault
}

// Render creates an editable Markdown skeleton. Templates may use short,
// built-in fields such as {{ .Title }} and {{ .Project }}, but users are not
// expected to pass long description values through the command line.
func (r *Renderer) Render(item *domain.WorkItem) (string, error) {
	if item.Template == "" {
		return item.Description, nil
	}

	dir := r.cfg.Templates.IssuesDir
	if item.Kind == domain.KindEpic {
		dir = r.cfg.Templates.EpicsDir
	}
	path := filepath.Join(r.cfg.Storage.Root, dir, item.Template+".md")
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read template %s: %w", item.Template, err)
	}

	t, err := texttemplate.New(item.Template).Option("missingkey=error").Parse(string(b))
	if err != nil {
		return "", fmt.Errorf("parse template %s: %w", item.Template, err)
	}

	ctx := Context{
		Item:    item,
		Title:   item.Title,
		Project: item.Project,
		Group:   item.Group,
		Parent:  item.Parent,
	}
	var out bytes.Buffer
	if err := t.Execute(&out, ctx); err != nil {
		return "", fmt.Errorf("render template %s: %w", item.Template, err)
	}
	return out.String(), nil
}
