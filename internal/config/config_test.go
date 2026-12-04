package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFullVerificationEvery(t *testing.T) {
	cases := []struct {
		value string
		want  time.Duration
	}{
		{"", DefaultFullVerificationInterval},
		{"6h", 6 * time.Hour},
		{" 90m ", 90 * time.Minute},
		{"0", 0},
	}
	for _, c := range cases {
		got, err := Remote{FullVerificationInterval: c.value}.FullVerificationEvery()
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", c.value, err)
		}
		if got != c.want {
			t.Fatalf("%q: got %s, want %s", c.value, got, c.want)
		}
	}
	for _, value := range []string{"daily", "24", "-1h"} {
		if _, err := (Remote{FullVerificationInterval: value}).FullVerificationEvery(); err == nil {
			t.Fatalf("%q: expected an error", value)
		}
	}
}

func TestLoadRejectsInvalidFullVerificationInterval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portfolio.yaml")
	content := "remotes:\n  gitlab-main:\n    type: gitlab\n    full_verification_interval: daily\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "gitlab-main") {
		t.Fatalf("expected an error naming the remote, got %v", err)
	}
}
