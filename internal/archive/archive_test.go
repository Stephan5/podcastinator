package archive

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, Filename), []byte(body), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadMissing(t *testing.T) {
	cfg, err := Load(t.TempDir())
	if cfg != nil || err != nil {
		t.Fatalf("expected nil, nil; got %v, %v", cfg, err)
	}
}

func TestLoad(t *testing.T) {
	cfg, err := Load(write(t, `{"dir": " ~/Podcasts/archive ", "exclude": ["b", " a/", "b", ""]}`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Dir != "~/Podcasts/archive" {
		t.Errorf("dir = %q", cfg.Dir)
	}
	if !reflect.DeepEqual(cfg.Exclude, []string{"b", "a"}) {
		t.Errorf("exclude = %q", cfg.Exclude)
	}
	if !cfg.Excludes("a") || cfg.Excludes("c") {
		t.Errorf("Excludes wrong for %q", cfg.Exclude)
	}
}

func TestLoadRejects(t *testing.T) {
	for body, want := range map[string]string{
		`{}`:                  `"dir" is required`,
		`{"dir": "archive"}`:  `must be an absolute path or start with ~/`,
		`{"dir": "../audio"}`: `must be an absolute path or start with ~/`,
		`{"dir": "~bob/x"}`:   `must be an absolute path or start with ~/`,
		`not json`:            `parse`,
	} {
		if _, err := Load(write(t, body)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected an error containing %q, got %v", body, want, err)
		}
	}
	if _, err := Load(write(t, `{"dir": "/mnt/archive"}`)); err != nil {
		t.Errorf("absolute dir: %v", err)
	}
}

func TestExpandHome(t *testing.T) {
	t.Setenv("HOME", "/home/someone")
	for in, want := range map[string]string{
		"~":           "/home/someone",
		"~/Podcasts":  "/home/someone/Podcasts",
		"/mnt/x":      "/mnt/x",
		"~other/x":    "~other/x",
		"relative/~/": "relative/~/",
	} {
		if got, err := ExpandHome(in); err != nil || got != want {
			t.Errorf("ExpandHome(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}
