// Package archive reads archive.json, which has audio upload keep a copy of
// each episode it downloads, in the layout audio download uses.
package archive

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Filename is the file in the feed directory that turns archiving on.
const Filename = "archive.json"

// Config is archive.json.
type Config struct {
	// Dir is the folder holding each feed's archive folder, as given: an
	// absolute path or one starting with ~/.
	Dir string `json:"dir"`
	// Exclude are the slugs of feeds not to archive. Optional.
	Exclude []string `json:"exclude,omitempty"`
}

// Load reads feedDir's archive.json, returning nil if there isn't one.
func Load(feedDir string) (*Config, error) {
	path := filepath.Join(feedDir, Filename)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	cfg.Dir = strings.TrimSpace(cfg.Dir)
	if cfg.Dir == "" {
		return nil, fmt.Errorf("%s: \"dir\" is required", path)
	}
	if _, err := ExpandHome(cfg.Dir); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !filepath.IsAbs(cfg.Dir) && !strings.HasPrefix(cfg.Dir, "~/") && cfg.Dir != "~" {
		// Relative to what? The feed directory would put the audio in the
		// repo; the working directory changes from run to run.
		return nil, fmt.Errorf("%s: \"dir\" must be an absolute path or start with ~/, not %q", path, cfg.Dir)
	}
	var exclude []string
	seen := map[string]bool{}
	for _, slug := range cfg.Exclude {
		slug = strings.TrimSuffix(strings.TrimSpace(slug), "/")
		if slug == "" || seen[slug] {
			continue
		}
		seen[slug] = true
		exclude = append(exclude, slug)
	}
	cfg.Exclude = exclude
	return &cfg, nil
}

// Excludes reports whether the feed slug isn't to be archived.
func (c *Config) Excludes(slug string) bool {
	for _, s := range c.Exclude {
		if s == slug {
			return true
		}
	}
	return false
}

// ExpandHome replaces a leading ~ with the home directory.
func ExpandHome(path string) (string, error) {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("expand %q: %w", path, err)
	}
	return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
}
