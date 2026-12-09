package site

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

// CardFile is the link-preview image, at the root of the site beside
// index.html.
const CardFile = "og-image.png"

// ErrNoBrowser is returned by Card when there's no Chrome to draw it with.
var ErrNoBrowser = errors.New("no Chrome found to draw it with; set PODCASTINATOR_CHROME to its path")

// CoverOrder is the slugs of shows in the order the card picks their covers:
// favourites, then the shows with an episode in the year to now, newest
// first (as the page's "Recently updated"), then the rest as given.
func CoverOrder(cfg Config, shows []Show, now time.Time) []string {
	var order []string
	seen := map[string]bool{}
	add := func(slug string) {
		if !seen[slug] {
			seen[slug] = true
			order = append(order, slug)
		}
	}
	for _, slug := range cfg.Favourites {
		add(slug)
	}
	recent := slices.DeleteFunc(slices.Clone(shows), func(s Show) bool { return s.Latest.Before(now.AddDate(-1, 0, 0)) })
	slices.SortStableFunc(recent, func(a, b Show) int { return b.Latest.Compare(a.Latest) })
	for _, s := range recent {
		add(s.Slug)
	}
	for _, s := range shows {
		add(s.Slug)
	}
	return order
}

//go:embed card.html.tmpl
var cardSource string

var cardPage = template.Must(template.New("card").Parse(cardSource))

// cardHTML is the card as a 1200×630 page styled like the site: title,
// description, summary and up to four of covers (JPEGs), which it embeds.
func cardHTML(title, description, summary string, covers [][]byte) ([]byte, error) {
	var uris []template.URL
	for _, c := range covers[:min(len(covers), 4)] {
		uris = append(uris, template.URL("data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(c)))
	}
	var buf bytes.Buffer
	err := cardPage.Execute(&buf, struct {
		Title, Description, Summary string
		Covers                      []template.URL
	}{title, description, summary, uris})
	return buf.Bytes(), err
}

// Card screenshots the card page in headless Chrome, which is what keeps it
// in step with the site's fonts, icon and colours. It returns ErrNoBrowser
// if there's no Chrome.
func Card(title, description, summary string, covers [][]byte) ([]byte, error) {
	chrome := findChrome()
	if chrome == "" {
		return nil, ErrNoBrowser
	}
	page, err := cardHTML(title, description, summary, covers)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "podcastinator-card")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	htmlPath, pngPath := filepath.Join(dir, "card.html"), filepath.Join(dir, CardFile)
	if err := os.WriteFile(htmlPath, page, 0600); err != nil {
		return nil, err
	}
	// The time budget lets the web fonts load before the screenshot.
	out, err := exec.Command(chrome, "--headless", "--disable-gpu", "--hide-scrollbars",
		"--user-data-dir="+filepath.Join(dir, "profile"), "--window-size=1200,630",
		"--virtual-time-budget=10000", "--screenshot="+pngPath, "file://"+htmlPath).CombinedOutput()
	data, readErr := os.ReadFile(pngPath)
	if readErr != nil {
		return nil, fmt.Errorf("screenshot with %s: %w\n%s", chrome, err, bytes.TrimSpace(out))
	}
	return data, nil
}

func findChrome() string {
	if p := os.Getenv("PODCASTINATOR_CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
		"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}
