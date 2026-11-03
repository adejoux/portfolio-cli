package tui

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"charm.land/glamour/v2"
	"github.com/adejoux/tuikit/textutil"
)

type MarkdownMode string

const (
	MarkdownGlamour MarkdownMode = "glamour"
	MarkdownPlain   MarkdownMode = "plain"
)

type markdownCacheKey struct {
	ID     string
	Width  int
	Theme  string
	Digest [32]byte
}

type MarkdownRenderer struct {
	cache map[markdownCacheKey]string
}

func NewMarkdownRenderer() *MarkdownRenderer {
	return &MarkdownRenderer{cache: make(map[markdownCacheKey]string)}
}

func parseMarkdownMode(value string) (MarkdownMode, error) {
	if value == "" {
		return MarkdownGlamour, nil
	}
	switch MarkdownMode(value) {
	case MarkdownGlamour, MarkdownPlain:
		return MarkdownMode(value), nil
	default:
		return "", fmt.Errorf("invalid TUI markdown mode %q: expected glamour or plain", value)
	}
}

func (r *MarkdownRenderer) Render(id, source string, width int, theme string, mode MarkdownMode) string {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	if width < 10 {
		width = 10
	}
	if mode == MarkdownPlain || r == nil {
		return textutil.Wrap(source, width)
	}

	key := markdownCacheKey{
		ID:     id,
		Width:  width,
		Theme:  theme,
		Digest: sha256.Sum256([]byte(source)),
	}
	if rendered, ok := r.cache[key]; ok {
		return rendered
	}

	style := "dark"
	if theme == "light" {
		style = "light"
	}
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStylePath(style),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return textutil.Wrap(source, width)
	}
	rendered, err := renderer.Render(source)
	if err != nil {
		return textutil.Wrap(source, width)
	}

	// Glamour deliberately includes document margins/newlines. Trimming only
	// surrounding newlines keeps the intended ANSI styling and indentation while
	// preventing the detail viewport from starting/ending with empty rows.
	rendered = strings.Trim(rendered, "\r\n")
	r.cache[key] = rendered
	return rendered
}

func (r *MarkdownRenderer) Clear() {
	if r != nil {
		clear(r.cache)
	}
}
