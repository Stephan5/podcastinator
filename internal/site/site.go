// Package site builds the index page that publish puts at the root of the
// bucket: every feed, with its cover art and buttons to subscribe in podcast
// apps or copy its URL. It's opt-in, through site.json.
package site

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// Filename is the file in the feed directory that turns the site on.
	Filename = "site.json"
	// IndexFile is the page, at the root of the bucket (under the prefix).
	IndexFile = "index.html"
)

// Config is site.json.
type Config struct {
	// Title names the site, in the page's heading and the browser tab.
	Title string `json:"title"`
	// Description says what the site is, under the title and in the page's
	// meta description. Optional.
	Description string `json:"description,omitempty"`
}

// Load reads feedDir's site.json, returning nil if there isn't one.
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
	cfg.Title = strings.TrimSpace(cfg.Title)
	cfg.Description = strings.TrimSpace(cfg.Description)
	if cfg.Title == "" {
		return nil, fmt.Errorf("%s: \"title\" is required", path)
	}
	return &cfg, nil
}

// Show is one feed on the page.
type Show struct {
	Slug        string
	Title       string
	Author      string
	Description string
	Website     string
	// FeedURL is the feed's public URL, for subscribing.
	FeedURL string
	// Image is the cover art's URL, relative to the page for a thumbnail
	// publish uploads.
	Image    string
	Episodes int
	First    time.Time
	Latest   time.Time
}

// App is a button that subscribes to a show in a podcast app.
type App struct {
	Name string
	Href template.URL
	// HideOn lists the platforms the app isn't on ("ios", "android"), where
	// the page hides its button.
	HideOn string
}

// Apps are the show's subscribe buttons. Each app documents its link:
//
//   - Overcast: https://overcast.fm/podcasterinfo
//   - Pocket Casts: https://support.pocketcasts.com/article/how-can-i-use-pocket-casts-with-apps-like-launch-center
//   - AntennaPod: https://antennapod.org/documentation/podcasters-hosters/add-on-antennapod
//
// Apple doesn't document podcast://, but Apple Podcasts on iOS and macOS
// handles it.
func (s Show) Apps() []App {
	bare := strings.TrimPrefix(strings.TrimPrefix(s.FeedURL, "https://"), "http://")
	enc := url.QueryEscape(s.FeedURL)
	return []App{
		{Name: "Apple Podcasts", Href: template.URL("podcast://" + bare), HideOn: "android"},
		{Name: "Overcast", Href: template.URL("overcast://x-callback-url/add?url=" + enc), HideOn: "android"},
		{Name: "Pocket Casts", Href: template.URL("pktc://subscribe/" + bare)},
		{Name: "AntennaPod", Href: template.URL("https://antennapod.org/deeplink/subscribe?url=" + enc + "&title=" + url.QueryEscape(s.Title)), HideOn: "ios"},
	}
}

// Render returns the page listing shows, sorted by title.
func Render(cfg Config, shows []Show) ([]byte, error) {
	sorted := append([]Show(nil), shows...)
	sort.SliceStable(sorted, func(i, j int) bool { return sortKey(sorted[i].Title) < sortKey(sorted[j].Title) })

	total := 0
	for _, s := range sorted {
		total += s.Episodes
	}
	data := struct {
		Title       string
		Description string
		Summary     string
		Shows       []Show
	}{
		Title:       cfg.Title,
		Description: cfg.Description,
		Summary:     plural(len(sorted), "show") + " · " + plural(total, "episode"),
		Shows:       sorted,
	}

	var buf bytes.Buffer
	if err := page.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sortKey orders titles case-insensitively, ignoring a leading "The".
func sortKey(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	return strings.TrimPrefix(t, "the ")
}

//go:embed index.html.tmpl
var pageSource string

var page = template.Must(template.New("index").Funcs(template.FuncMap{
	"plural":  plural,
	"years":   years,
	"day":     func(t time.Time) string { return t.UTC().Format("2 Jan 2006") },
	"isoDate": func(t time.Time) string { return t.UTC().Format("2006-01-02") },
}).Parse(pageSource))

// plural is "1 episode", "6,515 episodes".
func plural(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return thousands(n) + " " + noun
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// years is the span the show's episodes cover, e.g. "2003–2011".
func years(s Show) string {
	if s.First.IsZero() {
		return ""
	}
	first, last := s.First.UTC().Year(), s.Latest.UTC().Year()
	if first == last {
		return strconv.Itoa(first)
	}
	return fmt.Sprintf("%d–%d", first, last)
}
