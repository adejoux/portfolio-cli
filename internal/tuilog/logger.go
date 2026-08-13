package tuilog

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

const defaultMaxBytes int64 = 5 * 1024 * 1024

type Logger struct {
	mu    sync.Mutex
	file  *os.File
	path  string
	debug bool
	log   *slog.Logger
}

func Open(path string, debug bool) (*Logger, error) {
	if path == "" {
		path = filepath.Join(".portfolio", "tui.log")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}
	if err := rotate(path, defaultMaxBytes); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open TUI log: %w", err)
	}
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	l := &Logger{
		file:  f,
		path:  path,
		debug: debug,
	}
	l.log = slog.New(slog.NewTextHandler(f, &slog.HandlerOptions{Level: level}))
	return l, nil
}

func rotate(path string, maxBytes int64) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() < maxBytes {
		return nil
	}
	_ = os.Remove(path + ".2")
	_ = os.Rename(path+".1", path+".2")
	if err := os.Rename(path, path+".1"); err != nil {
		return fmt.Errorf("rotate TUI log: %w", err)
	}
	return nil
}

func (l *Logger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

func (l *Logger) DebugEnabled() bool {
	return l != nil && l.debug
}

func (l *Logger) Writer() io.Writer {
	if l == nil {
		return io.Discard
	}
	return l.file
}

func (l *Logger) Info(msg string, args ...any) {
	if l != nil {
		l.log.Info(msg, args...)
	}
}

func (l *Logger) Debug(msg string, args ...any) {
	if l != nil {
		l.log.Debug(msg, args...)
	}
}

func (l *Logger) Error(msg string, err error, args ...any) {
	if l == nil {
		return
	}
	args = append(args, "error", err)
	l.log.Error(msg, args...)
}

func (l *Logger) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.file.Close()
}
