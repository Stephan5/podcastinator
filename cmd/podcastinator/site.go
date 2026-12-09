package main

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Stephan5/podcastinator/internal/dateutil"
	"github.com/Stephan5/podcastinator/internal/feedrss"
	"github.com/Stephan5/podcastinator/internal/hosting"
	"github.com/Stephan5/podcastinator/internal/site"
	"github.com/spf13/cobra"
)

func newSiteCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "site <dir>",
		GroupID: "host",
		Short:   "Write the index page publish uploads, to preview it",
		Long: `Writes the page that publish puts at the root of the bucket when the feed
directory has a site.json, along with each feed's thumbnail, to <dir>, so you
can open <dir>/index.html in a browser before publishing.

The page lists every feed with a feed.xml, from what's in its feed.xml and
feed.json: cover art, episode count, the dates it spans, and buttons to
subscribe in podcast apps or copy the feed URL. site.json names the site and,
optionally, says what it is, under the title, and which feeds to list first:

  {"title": "My Podcasts", "description": "Shows I've saved.", "favourites": ["my-feed"]}

Examples:
  podcastinator site preview
  open preview/index.html`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			feedDirAbs, err := resolveFeedDir()
			if err != nil {
				return err
			}
			cfg, err := site.Load(feedDirAbs)
			if err != nil {
				return err
			}
			if cfg == nil {
				return fmt.Errorf("no %s in %s; add one with a title, e.g. {\"title\": \"My Podcasts\"}",
					site.Filename, feedDirAbs)
			}
			host, err := hosting.Load(feedDirAbs)
			if err != nil {
				return err
			}
			feeds, err := loadLocalFeeds(feedDirAbs)
			if err != nil {
				return err
			}
			built, err := buildSite(*cfg, host, feeds)
			if err != nil {
				return err
			}
			return built.write(args[0])
		},
	}
	return cmd
}

// builtSite is the index page and the thumbnails it shows.
type builtSite struct {
	index []byte
	// files are the page's images by their path relative to it:
	// "<feed>/thumb.jpg", or "<feed>/image.jpg" where a thumbnail couldn't be
	// made.
	files map[string][]byte
	// cardInputs is what the card was made from, to tell whether the one in
	// the bucket is out of date.
	cardInputs string
	// thumbs are the feeds with a thumbnail.
	thumbs []string
}

// buildSite renders the index page for feeds.
func buildSite(cfg site.Config, host *hosting.Config, feeds []feed) (*builtSite, error) {
	built := &builtSite{files: map[string][]byte{}}
	var shows []site.Show
	for _, f := range feeds {
		show, err := siteShow(f, host)
		if err != nil {
			return nil, fmt.Errorf("feed %q: %w", f.slug, err)
		}

		cover, err := os.ReadFile(filepath.Join(f.dir, "image.jpg"))
		switch {
		case os.IsNotExist(err):
			show.Image = f.cfg.ImageURL
		case err != nil:
			return nil, err
		default:
			if thumb, err := site.Thumbnail(cover); err != nil {
				fmt.Printf("Warning: feed %q: no thumbnail (%v); the page shows the full-size image.jpg.\n", f.slug, err)
				show.Image = f.slug + "/image.jpg"
				built.files[show.Image] = cover
			} else {
				show.Image = f.slug + "/" + site.ThumbFile
				built.files[show.Image] = thumb
				built.thumbs = append(built.thumbs, f.slug)
			}
		}
		shows = append(shows, show)
	}

	pageURL := ""
	if host != nil {
		pageURL = strings.TrimSuffix(host.URL(site.IndexFile), site.IndexFile)
		covers := previewCovers(cfg, shows, built.files)
		summary := site.Summary(shows)
		built.cardInputs = site.CardInputs(cfg.Title, cfg.Description, summary, covers)
		card, err := site.Card(cfg.Title, cfg.Description, summary, covers)
		if err != nil {
			fmt.Printf("Warning: no link preview image (%v).\n", err)
		} else {
			built.files[site.CardFile] = card
		}
	}
	_, hasCard := built.files[site.CardFile]
	index, err := site.Render(cfg, shows, pageURL, hasCard)
	if err != nil {
		return nil, err
	}
	built.index = index
	return built, nil
}

// previewCovers are up to twelve feeds' thumbnails for the link preview image,
// in site.CoverOrder.
func previewCovers(cfg site.Config, shows []site.Show, files map[string][]byte) [][]byte {
	var covers [][]byte
	for _, slug := range site.CoverOrder(cfg, shows, time.Now(), shuffler(shows).Shuffle) {
		for _, name := range []string{site.ThumbFile, "image.jpg"} {
			if data, ok := files[slug+"/"+name]; ok {
				covers = append(covers, data)
				break
			}
		}
	}
	return covers
}

// shuffler is a random order that stays the same until the shows change, so
// the card, and the preview people have cached, only changes with them.
func shuffler(shows []site.Show) *rand.Rand {
	h := fnv.New64a()
	for _, s := range shows {
		h.Write([]byte(s.Slug + "\x00"))
	}
	return rand.New(rand.NewPCG(h.Sum64(), 0))
}

// siteShow describes f for the page, from its feed.json and the episodes in
// its feed.xml, which is what subscribers get.
func siteShow(f feed, host *hosting.Config) (site.Show, error) {
	feedURL := f.cfg.FeedURL
	if feedURL == "" && host != nil {
		feedURL = host.URL(f.slug + "/" + xmlFilename)
	}
	if feedURL == "" {
		return site.Show{}, fmt.Errorf("no feed URL: add %s, or set \"feed\" in feed.json", hosting.Filename)
	}

	xmlFile, err := os.Open(f.xmlPath())
	if err != nil {
		return site.Show{}, err
	}
	defer xmlFile.Close()
	parsed, err := feedrss.Parse(xmlFile)
	if err != nil {
		return site.Show{}, fmt.Errorf("read %s: %w", f.xmlPath(), err)
	}

	show := site.Show{
		Slug:        f.slug,
		Title:       f.cfg.Title,
		Author:      f.cfg.Author,
		Description: f.cfg.Description,
		Website:     f.cfg.WebsiteURL,
		FeedURL:     feedURL,
		Episodes:    len(parsed.Records),
	}
	for _, rec := range parsed.Records {
		t, err := dateutil.ParseRFC2822(rec.Date)
		if err != nil {
			continue
		}
		if show.First.IsZero() || t.Before(show.First) {
			show.First = t
		}
		if t.After(show.Latest) {
			show.Latest = t
		}
	}
	return show, nil
}

// write puts the page and its images under dir, laid out as in the bucket.
func (b *builtSite) write(dir string) error {
	write := func(rel string, data []byte) error {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		return os.WriteFile(path, data, 0644)
	}
	for rel, data := range b.files {
		if err := write(rel, data); err != nil {
			return err
		}
	}
	if err := write(site.IndexFile, b.index); err != nil {
		return err
	}
	fmt.Printf("Wrote %s (%d thumbnails).\n", filepath.Join(dir, site.IndexFile), len(b.thumbs))
	return nil
}
