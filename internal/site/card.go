package site

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CardFile is the link-preview image, at the root of the site beside
// index.html.
const CardFile = "og-image.png"

// ErrNoBrowser is returned by Card when there's no Chrome to draw it with.
var ErrNoBrowser = errors.New("no Chrome found to draw it with; set PODCASTINATOR_CHROME to its path")

// CoverOrder is the slugs of shows in the order the card picks their covers:
// favourites, then the shows with an episode in the year to now, newest
// first (as the page's "Recently updated"), then the rest, which shuffle puts
// in random order (math/rand/v2's Shuffle).
func CoverOrder(cfg Config, shows []Show, now time.Time, shuffle func(n int, swap func(i, j int))) []string {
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
	rest := len(order)
	for _, s := range shows {
		add(s.Slug)
	}
	shuffle(len(order)-rest, func(i, j int) { order[rest+i], order[rest+j] = order[rest+j], order[rest+i] })
	return order
}

//go:embed card.html.tmpl
var cardSource string

var cardPage = template.Must(template.New("card").Funcs(template.FuncMap{"clauses": clauses, "curl": curl}).Parse(cardSource))

// clauses splits s after each comma, semicolon or colon followed by a space,
// keeping the punctuation, so the card can break a line between clauses
// rather than in the middle of one.
func clauses(s string) []string {
	var out []string
	start := 0
	for i := 0; i+1 < len(s); i++ {
		if strings.ContainsRune(",;:", rune(s[i])) && s[i+1] == ' ' {
			out = append(out, s[start:i+1])
			start = i + 2
		}
	}
	return append(out, s[start:])
}

// cardHTML is the card as a 1200×630 page styled like the site: title,
// description, summary and up to twelve of covers (JPEGs), which it embeds in
// reels of film either side.
func cardHTML(title, description, summary string, covers [][]byte) ([]byte, error) {
	// Covers alternate between the left and right reels; each reel has six
	// frames, blank where there's no cover.
	reels := map[string][]template.URL{"left": make([]template.URL, 6), "right": make([]template.URL, 6)}
	for i, c := range covers[:min(len(covers), 12)] {
		side := "left"
		if i%2 == 1 {
			side = "right"
		}
		reels[side][i/2] = template.URL("data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(c))
	}
	if len(covers) == 0 {
		reels = nil
	}
	var buf bytes.Buffer
	err := cardPage.Execute(&buf, struct {
		Title, Description, Summary string
		Reels                       map[string][]template.URL
	}{title, description, summary, reels})
	return buf.Bytes(), err
}

// CardInputs identifies what Card draws from these arguments, and the page it
// draws them on, so a caller can tell whether a card it made earlier is still
// current without comparing screenshots, which aren't reproducible byte for
// byte.
func CardInputs(title, description, summary string, covers [][]byte) string {
	h := sha256.New()
	for _, part := range [][]byte{[]byte(cardSource), []byte(title), []byte(description), []byte(summary)} {
		fmt.Fprintf(h, "%d:", len(part))
		h.Write(part)
	}
	for _, c := range covers[:min(len(covers), 12)] {
		fmt.Fprintf(h, "%d:", len(c))
		h.Write(c)
	}
	return hex.EncodeToString(h.Sum(nil))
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
