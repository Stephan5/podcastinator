package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Stephan5/podcastinator/internal/archive"
	"github.com/spf13/cobra"
)

// archiveFlags are --archive and --no-archive, which override archive.json
// for one run.
type archiveFlags struct {
	dir string
	off bool
}

func (a *archiveFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&a.dir, "archive", "", "Keep a copy of each episode downloaded in `dir`/<feed>/items/, whatever archive.json says")
	cmd.Flags().BoolVar(&a.off, "no-archive", false, "Don't archive, even with an archive.json")
}

func (a archiveFlags) set() bool { return a.dir != "" || a.off }

// archiver says where audio upload keeps a copy of each feed's episodes.
// A nil archiver archives nothing.
type archiver struct {
	// root is the folder holding each feed's archive folder; shown is how
	// it was given, ~ and all, for messages.
	root, shown string
	// cfg is archive.json, or nil when --archive gave the folder.
	cfg *archive.Config
}

// resolveArchiver returns the archiver --archive, --no-archive or the feed
// directory's archive.json asks for, or nil for none. It checks that every
// feed archive.json excludes exists, but not the folder, which only
// matters once there's something to archive.
func resolveArchiver(feedDirAbs string, flags archiveFlags) (*archiver, error) {
	if flags.dir != "" && flags.off {
		return nil, fmt.Errorf("--archive and --no-archive can't be used together")
	}
	if flags.off {
		return nil, nil
	}
	if flags.dir != "" {
		root, err := archive.ExpandHome(flags.dir)
		if err != nil {
			return nil, err
		}
		if root, err = filepath.Abs(root); err != nil {
			return nil, err
		}
		return &archiver{root: root, shown: flags.dir}, nil
	}
	cfg, err := archive.Load(feedDirAbs)
	if err != nil || cfg == nil {
		return nil, err
	}
	for _, slug := range cfg.Exclude {
		if _, err := loadFeed(feedDirAbs, slug); err != nil {
			return nil, fmt.Errorf("%s: \"exclude\": %w", filepath.Join(feedDirAbs, archive.Filename), err)
		}
	}
	root, err := archive.ExpandHome(cfg.Dir)
	if err != nil {
		return nil, err
	}
	return &archiver{root: root, shown: cfg.Dir, cfg: cfg}, nil
}

// feedDir returns the folder to archive slug's episodes in, <root>/<slug>,
// or "" if it isn't archived. It fails if the root folder doesn't exist,
// as when it's on a drive that isn't plugged in, rather than make it.
func (a *archiver) feedDir(slug string) (string, error) {
	if a == nil || (a.cfg != nil && a.cfg.Excludes(slug)) {
		return "", nil
	}
	if info, err := os.Stat(a.root); err != nil || !info.IsDir() {
		if a.cfg != nil {
			return "", fmt.Errorf("%s archives to %s, which doesn't exist: create it, or plug in the drive it's on, or pass --no-archive",
				archive.Filename, a.shown)
		}
		return "", fmt.Errorf("archive folder %s not found", a.shown)
	}
	return filepath.Join(a.root, slug), nil
}
