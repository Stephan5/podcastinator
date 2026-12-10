package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Stephan5/podcastinator/internal/dateutil"
	"github.com/Stephan5/podcastinator/internal/feedconfig"
	"github.com/Stephan5/podcastinator/internal/feedcsv"
	"github.com/Stephan5/podcastinator/internal/feedrss"
	"github.com/Stephan5/podcastinator/internal/hosting"
	"github.com/Stephan5/podcastinator/internal/urlutil"
	"github.com/spf13/cobra"
)

func newImportCmd() *cobra.Command {
	var (
		slug  string
		force bool
	)

	cmd := &cobra.Command{
		Use:     "import <url|file>",
		GroupID: "import",
		Short:   "Create a feed from an existing podcast's RSS feed",
		Long: `Fetches a podcast's RSS feed (a URL or a local file) and creates a feed
directory from it:

  <feed>/feed.csv    every episode, oldest first
  <feed>/feed.json   the show's title, description, author and website, and
                     the source, which update fetches new episodes from
  <feed>/image.jpg   the cover art (PNGs are converted to JPEG)

The feed is named after the show's title unless --slug says otherwise.

Every episode gets a new UUID as its GUID. --force overwrites an existing
feed, giving every episode a new GUID, so subscribers would see them all
again.

Examples:
  podcastinator import https://example.com/podcast.rss
  podcastinator import ~/Downloads/show.xml --slug my-show`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			return runImport(feedDirAbs, args[0], slug, force)
		},
	}

	cmd.Flags().StringVar(&slug, "slug", "", "Name of the feed directory (default: from the show's title)")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite an existing feed")
	return cmd
}

func runImport(feedDirAbs, source, slug string, force bool) error {
	source = absSource(source)
	parsed, err := fetchFeed(source)
	if err != nil {
		return err
	}

	if slug == "" {
		slug = urlutil.Slugify(parsed.Title)
		if slug == "" {
			return fmt.Errorf("can't make a feed name from the title %q; pass --slug", parsed.Title)
		}
	}
	dir := filepath.Join(feedDirAbs, slug)
	if !force {
		for _, name := range []string{feedconfig.Filename, csvFilename} {
			if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
				return fmt.Errorf("feed %q already exists; pass --force to overwrite it, or --slug to import under another name", slug)
			}
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	cfg := &feedconfig.Config{
		Title:       parsed.Title,
		Description: parsed.Description,
		Author:      parsed.Author,
		WebsiteURL:  parsed.Link,
		Source:      source,
	}
	if cfg.Title == "" {
		cfg.Title = slug
	}
	records := cleanRecords(parsed.Records, cfg.DelimiterRune())

	if err := feedcsv.Write(filepath.Join(dir, csvFilename), cfg.DelimiterRune(), records); err != nil {
		return err
	}
	if err := feedconfig.Save(dir, cfg); err != nil {
		return err
	}

	fmt.Printf("Title:    %q\n", cfg.Title)
	fmt.Printf("Author:   %q\n", cfg.Author)
	fmt.Printf("Website:  %q\n", cfg.WebsiteURL)
	fmt.Printf("Source:   %q\n", cfg.Source)
	fmt.Printf("Episodes: %d\n\n", len(records))

	if parsed.ImageURL == "" {
		fmt.Print("Warning: the source has no cover art; add image.jpg yourself.\n\n")
	} else if err := saveCoverArt(parsed.ImageURL, filepath.Join(dir, "image.jpg")); err != nil {
		fmt.Printf("Warning: couldn't save the cover art from %s: %v\n\n", parsed.ImageURL, err)
	}

	fmt.Printf("Imported %s. Next:\n", dir)
	fmt.Printf("  podcastinator audio upload %s   # if hosting the audio\n", slug)
	fmt.Printf("  podcastinator build %s\n", slug)
	fmt.Printf("  podcastinator publish %s\n", slug)
	return nil
}

func newUpdateCmd() *cobra.Command {
	var (
		build       bool
		concurrency int
		verbose     bool
		archiving   archiveFlags
	)

	cmd := &cobra.Command{
		Use:     "update [feed...]",
		GroupID: "import",
		Short:   "Add new episodes from each feed's source",
		Long: `Re-fetches the "source" feed in each feed's feed.json and appends the
episodes dated after the newest one already in feed.csv. Feeds without a
source are skipped.

Episodes are matched by date rather than URL, because once the audio is
self-hosted the URLs no longer match the source's.

--build gets each feed ready to publish as well. A feed that hosts its audio
(any episode already in the bucket) has the rest uploaded, as "audio upload"
would, which needs AWS credentials that can write audio; a feed that doesn't
keeps its source URLs. Then any feed whose feed.xml is out of date is built.
Both steps pick up where an earlier run that failed left off, even when there
are no new episodes. Without --build, run "audio upload" and build yourself.
The upload archives episodes as "audio upload" does, with an archive.json or
--archive <dir>; --no-archive skips that. --verbose prints every episode as it's uploaded and built, as "audio upload
--verbose" and "build --verbose" do.

Examples:
  podcastinator update
  podcastinator update example-show
  podcastinator update example-show --build`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if concurrency < 1 {
				return fmt.Errorf("--concurrency must be at least 1, got %d", concurrency)
			}
			if archiving.set() && !build {
				return fmt.Errorf("--archive and --no-archive need --build")
			}
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			var arch *archiver
			if build {
				if arch, err = resolveArchiver(feedDirAbs, archiving); err != nil {
					return err
				}
			}
			feeds, err := selectFeeds(feedDirAbs, args, nil)
			if err != nil {
				return err
			}
			for _, f := range feeds {
				if f.cfg.Source == "" {
					if len(args) > 0 {
						return fmt.Errorf("feed %q has no \"source\" in feed.json", f.slug)
					}
					continue
				}
				if err := updateFeed(f); err != nil {
					return fmt.Errorf("feed %q: %w", f.slug, err)
				}
				if build {
					if err := uploadAndBuild(cmd.Context(), feedDirAbs, f, arch, concurrency, verbose); err != nil {
						return fmt.Errorf("feed %q: %w", f.slug, err)
					}
				}
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&build, "build", false, "Also upload new episodes' audio, for feeds that host theirs, and build")
	cmd.Flags().IntVar(&concurrency, "concurrency", feedrss.DefaultConcurrency, "HEAD requests to make at once when building")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Print every episode when uploading and building")
	archiving.register(cmd)
	return cmd
}

// uploadAndBuild uploads f's audio if it hosts some already and any isn't
// yet, archiving it with arch, then builds f if its feed.xml is out of date.
func uploadAndBuild(ctx context.Context, feedDirAbs string, f feed, arch *archiver, concurrency int, verbose bool) error {
	host, err := hosting.Load(feedDirAbs)
	if err != nil {
		return err
	}
	if host != nil {
		records, err := f.records()
		if err != nil {
			return err
		}
		if hosted := hostedCount(host, f, records); hosted > 0 && hosted < len(records) {
			if verbose {
				fmt.Println()
				printHeading("Uploading audio: " + f.slug)
			}
			if _, err := runAudioUpload(ctx, f, host, arch, verbose); err != nil {
				return err
			}
		}
	}

	state, err := buildState(feedDirAbs, f)
	if err != nil {
		return err
	}
	if state == "ok" {
		fmt.Printf("%s: feed.xml is up to date\n", f.slug)
		return nil
	}
	if verbose {
		fmt.Println()
	}
	return buildFeed(feedDirAbs, f, concurrency, verbose)
}

func updateFeed(f feed) error {
	existing, err := f.records()
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	parsed, err := fetchFeed(f.cfg.Source)
	if err != nil {
		return err
	}

	latest := latestDate(existing)
	var added []feedcsv.Record
	for _, rec := range cleanRecords(parsed.Records, f.cfg.DelimiterRune()) {
		if t, err := dateutil.ParseRFC2822(rec.Date); err == nil && t.After(latest) {
			added = append(added, rec)
		}
	}
	if len(added) == 0 {
		fmt.Printf("%s: no new episodes\n", f.slug)
		return nil
	}

	if err := feedcsv.Write(f.csvPath(), f.cfg.DelimiterRune(), append(existing, added...)); err != nil {
		return err
	}
	fmt.Printf("%s: %d new episode(s)\n", f.slug, len(added))
	for _, rec := range added {
		fmt.Printf("  + %s  %s\n", rec.Date, rec.Title)
	}
	return nil
}

// absSource makes a local source path absolute, so feed.json's source still
// works from another directory. URLs are returned unchanged.
func absSource(source string) string {
	if isHTTPURL(source) {
		return source
	}
	if abs, err := filepath.Abs(source); err == nil {
		return abs
	}
	return source
}

// fetchFeed fetches and parses an RSS feed from a URL or a local file.
func fetchFeed(source string) (*feedrss.ParsedFeed, error) {
	var (
		data []byte
		err  error
	)
	if isHTTPURL(source) {
		data, err = httpGet(source)
	} else {
		data, err = os.ReadFile(source)
	}
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", source, err)
	}
	parsed, err := feedrss.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return parsed, nil
}

var httpClient = &http.Client{Timeout: 2 * time.Minute}

// httpGet returns the body of a successful GET. Some podcast hosts turn away
// Go's default user agent, so it names itself.
func httpGet(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "podcastinator/"+version+" (+https://github.com/Stephan5/podcastinator)")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

// cleanRecords makes parsed episodes safe to store in a CSV, which has no
// quoting, by collapsing whitespace (newlines included) and the delimiter to
// single spaces. Descriptions are HTML-escaped, as build writes them into the
// feed verbatim. Each episode gets a new UUID rather than the source's GUID,
// and episodes with no audio URL are dropped.
func cleanRecords(records []feedcsv.Record, delim rune) []feedcsv.Record {
	escape := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(s, string(delim), " ")), " ")
	}

	out := make([]feedcsv.Record, 0, len(records))
	for _, rec := range records {
		rec.URL = clean(rec.URL)
		if rec.URL == "" {
			fmt.Printf("Warning: skipping %q, which has no audio URL\n", rec.Title)
			continue
		}
		out = append(out, feedcsv.Record{
			Title:       clean(rec.Title),
			Description: escape.Replace(clean(rec.Description)),
			Date:        clean(rec.Date),
			URL:         rec.URL,
			GUID:        newUUID(),
		})
	}
	return out
}

// saveCoverArt downloads the cover art to dst as a JPEG, converting a PNG.
func saveCoverArt(url, dst string) error {
	data, err := httpGet(url)
	if err != nil {
		return err
	}
	switch ct := http.DetectContentType(data); ct {
	case "image/jpeg":
	case "image/png":
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("decode PNG: %w", err)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
			return fmt.Errorf("convert PNG to JPEG: %w", err)
		}
		data = buf.Bytes()
	default:
		return fmt.Errorf("it's %s, and only JPEG and PNG are supported; convert it to image.jpg yourself", ct)
	}
	return os.WriteFile(dst, data, 0644)
}
