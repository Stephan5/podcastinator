package site_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Stephan5/podcastinator/internal/site"
)

func TestLoadMissingFile(t *testing.T) {
	cfg, err := site.Load(t.TempDir())
	if err != nil || cfg != nil {
		t.Fatalf("want nil, nil for a missing site.json; got %+v, %v", cfg, err)
	}
}

func TestLoadRequiresTitle(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, site.Filename), []byte(`{"title": "  "}`), 0644)
	if _, err := site.Load(dir); err == nil || !strings.Contains(err.Error(), "title") {
		t.Fatalf("want an error about the missing title, got %v", err)
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, site.Filename), []byte(`{"title": " Karl's Feeds ", "description": " Shows I've kept. ", "favourites": [" b ", "a", "", "b"]}`), 0644)
	cfg, err := site.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Title != "Karl's Feeds" {
		t.Errorf("title = %q, want %q", cfg.Title, "Karl's Feeds")
	}
	if cfg.Description != "Shows I've kept." {
		t.Errorf("description = %q, want %q", cfg.Description, "Shows I've kept.")
	}
	if got := strings.Join(cfg.Favourites, ","); got != "b,a" {
		t.Errorf("favourites = %q, want trimmed, without blanks or repeats: b,a", got)
	}
}

func date(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func render(t *testing.T, shows ...site.Show) string {
	t.Helper()
	out, err := site.Render(site.Config{Title: "Karl's <Feeds>", Description: "Shows I've <kept> & more"}, shows, "", false)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestRenderPage(t *testing.T) {
	page := render(t,
		site.Show{
			Slug: "the-zed-show", Title: "The Zed Show", Author: "Zed & Co",
			FeedURL: "https://example.com/the-zed-show/feed.xml", Image: "the-zed-show/thumb.jpg",
			Episodes: 1, First: date("2024-03-01"), Latest: date("2024-03-01"),
		},
		site.Show{
			Slug: "adam", Title: "Adam's <Show>", Description: "Radio & that",
			Website: "https://example.org/adam",
			FeedURL: "https://example.com/adam/feed.xml", Image: "adam/thumb.jpg",
			Episodes: 1234, First: date("2003-05-01"), Latest: date("2011-06-26"),
		},
	)

	for _, want := range []string{
		`<meta name="robots" content="noindex, nofollow, noarchive, noimageindex">`,
		`<meta name="referrer" content="no-referrer">`,
		`<title>Karl&#39;s &lt;Feeds&gt;</title>`,
		`<meta name="description" content="Shows I&#39;ve &lt;kept&gt; &amp; more">`,
		`<p class="tagline">Shows I&#39;ve &lt;kept&gt; &amp; more</p>`,
		`2 shows · 1,235 episodes`,
		`Adam&#39;s &lt;Show&gt;`,
		`Radio &amp; that`,
		`<span>1,234 episodes · 2003–2011</span><span>latest 26 Jun 2011</span>`,
		`<span>1 episode · 2024</span><span>latest 1 Mar 2024</span>`,
		`data-latest="2011-06-26"`,
		`src="adam/thumb.jpg"`,
		`value="https://example.com/adam/feed.xml"`,
		`href="https://example.org/adam"`,
		// App links keep their schemes rather than being blanked as unsafe.
		`href="podcast://example.com/adam/feed.xml"`,
		`href="overcast://x-callback-url/add?url=https%3A%2F%2Fexample.com%2Fadam%2Ffeed.xml"`,
		`href="pktc://subscribe/example.com/adam/feed.xml"`,
		`href="https://antennapod.org/deeplink/subscribe?url=https%3A%2F%2Fexample.com%2Fadam%2Ffeed.xml&amp;title=Adam%27s&#43;%3CShow%3E"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %s", want)
		}
	}
	if strings.Contains(page, "ZgotmplZ") {
		t.Error("a URL was rejected as unsafe")
	}

	// Sorted by title, ignoring "The"; only the first show's details start visible.
	adam := strings.Index(page, `data-slug="adam"`)
	zed := strings.Index(page, `data-slug="the-zed-show"`)
	if adam < 0 || zed < 0 || adam > zed {
		t.Errorf("want Adam's Show before The Zed Show")
	}
	if !strings.Contains(page, `<article class="show" data-slug="adam" aria-labelledby="title-adam">`) {
		t.Error("the first show's details should start visible")
	}
	if !strings.Contains(page, `<article class="show" data-slug="the-zed-show" aria-labelledby="title-the-zed-show" hidden>`) {
		t.Error("other shows' details should start hidden")
	}
}

func TestRenderLeavesOutWhatAShowLacks(t *testing.T) {
	page := render(t, site.Show{Slug: "bare", Title: "Bare", FeedURL: "https://example.com/bare/feed.xml"})
	for _, unwanted := range []string{`class="author"`, `class="desc"`, `class="website"`, ">latest", `data-latest="0001`} {
		if strings.Contains(page, unwanted) {
			t.Errorf("page has %s for a show without one", unwanted)
		}
	}
	if !strings.Contains(page, `<span>0 episodes</span></p>`) {
		t.Error("want an episode count with no years")
	}
}

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func thumbSize(t *testing.T, src []byte) image.Point {
	t.Helper()
	thumb, err := site.Thumbnail(src)
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(thumb))
	if err != nil {
		t.Fatalf("thumbnail isn't a JPEG: %v", err)
	}
	return img.Bounds().Size()
}

func TestThumbnail(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
		want int
	}{
		{"large square", 1400, 1400, site.ThumbSize},
		{"not square, cropped", 900, 600, site.ThumbSize},
		{"small, not scaled up", 300, 300, 300},
		{"small and not square", 250, 320, 250},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := thumbSize(t, testJPEG(t, tc.w, tc.h))
			if got.X != tc.want || got.Y != tc.want {
				t.Errorf("thumbnail is %v, want %dx%d", got, tc.want, tc.want)
			}
		})
	}
}

func TestThumbnailIsStable(t *testing.T) {
	// publish skips files whose bytes match the bucket's, so the same cover
	// art has to give the same thumbnail every time.
	src := testJPEG(t, 800, 800)
	a, _ := site.Thumbnail(src)
	b, _ := site.Thumbnail(src)
	if !bytes.Equal(a, b) {
		t.Error("thumbnails of the same image differ")
	}
}

func TestThumbnailRejectsNonJPEG(t *testing.T) {
	if _, err := site.Thumbnail([]byte("not really a jpeg")); err == nil {
		t.Error("want an error for data that isn't a JPEG")
	}
}

func TestRenderWithoutDescription(t *testing.T) {
	out, err := site.Render(site.Config{Title: "Karl's Feeds"}, nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{`name="description"`, `class="tagline"`} {
		if strings.Contains(string(out), unwanted) {
			t.Errorf("page has %s without a description", unwanted)
		}
	}
	if !strings.Contains(string(out), "<h1>Karl’s Feeds</h1>") {
		t.Error("heading should use a curly apostrophe")
	}
}

func TestRenderFavourites(t *testing.T) {
	show := func(slug, title string) site.Show {
		return site.Show{Slug: slug, Title: title, FeedURL: "https://example.com/" + slug + "/feed.xml", Episodes: 2, First: date("2019-01-01"), Latest: date("2021-05-01")}
	}
	shows := []site.Show{show("a", "A"), show("b", "B"), show("c", "C")}
	out, err := site.Render(site.Config{Title: "Feeds", Favourites: []string{"c", "a"}}, shows, "", false)
	if err != nil {
		t.Fatal(err)
	}
	page := string(out)
	favs := page[strings.Index(page, `id="favourites-label"`):strings.Index(page, `id="archive-label"`)]
	archive := page[strings.Index(page, `id="archive-label"`):strings.Index(page, `id="panel"`)]

	// Favourites are cards in site.json's order, not in the archive.
	c, a := strings.Index(favs, `data-slug="c"`), strings.Index(favs, `data-slug="a"`)
	if c < 0 || a < 0 || c > a {
		t.Errorf("want favourites c then a:\n%s", favs)
	}
	if strings.Contains(favs, `data-slug="b"`) {
		t.Error("b isn't a favourite")
	}
	if !strings.Contains(favs, `data-latest="2021-05-01"`) || !strings.Contains(favs, `2 episodes · 2019–2021`) {
		t.Errorf("favourite cards want their latest date and episodes:\n%s", favs)
	}
	if strings.Contains(archive, `data-slug="a"`) || strings.Contains(archive, `data-slug="c"`) || !strings.Contains(archive, `data-slug="b"`) {
		t.Errorf("want only b in the archive:\n%s", archive)
	}
	// Counts are worked out again in the browser, once recently updated
	// shows move out of the archive.
	if !strings.Contains(favs, `Favourites <span class="count mono">2</span>`) || !strings.Contains(archive, `Archive <span class="count mono" id="archive-count">1</span>`) {
		t.Error("want counts of 2 favourites and 1 archived show")
	}
	// The first favourite's details start visible.
	if !strings.Contains(page, `<article class="show" data-slug="c" aria-labelledby="title-c">`) {
		t.Error("the first favourite's details should start visible")
	}

	if _, err := site.Render(site.Config{Title: "Feeds", Favourites: []string{"nope"}}, shows, "", false); err == nil || !strings.Contains(err.Error(), `"nope"`) {
		t.Errorf("want an error naming the unknown favourite, got %v", err)
	}
}

func TestRenderWithoutFavourites(t *testing.T) {
	page := render(t, site.Show{Slug: "a", Title: "A", FeedURL: "https://example.com/a/feed.xml"})
	if strings.Contains(page, "favourites-label") {
		t.Error("page has a favourites section without any favourites")
	}
}

func TestCard(t *testing.T) {
	cover := testJPEG(t, 400, 400)
	out, err := site.Card("Karl's <Feeds>", "Shows I've kept", "3 shows · 9 episodes", [][]byte{cover, cover})
	if errors.Is(err, site.ErrNoBrowser) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	img, _, err := image.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got.X != 1200 || got.Y != 630 {
		t.Errorf("card is %v, want 1200x630", got)
	}
	if p := os.Getenv("CARD_OUT"); p != "" {
		os.WriteFile(p, out, 0644)
	}
}

func TestRenderLinkPreview(t *testing.T) {
	out, err := site.Render(site.Config{Title: "Feeds"}, nil, "https://example.com/pods/", true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<meta property="og:title" content="Feeds">`,
		`<meta property="og:description" content="0 shows · 0 episodes">`,
		`<meta property="og:url" content="https://example.com/pods/">`,
		`<meta property="og:image" content="https://example.com/pods/og-image.png">`,
		`<meta name="twitter:card" content="summary_large_image">`,
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("page lacks %s", want)
		}
	}
	for _, noCard := range [][]any{{"https://example.com/pods/", false}, {"", true}} {
		out, err = site.Render(site.Config{Title: "Feeds"}, nil, noCard[0].(string), noCard[1].(bool))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "og:image") || !strings.Contains(string(out), "og:title") {
			t.Errorf("%v: the page should keep og:title but drop og:image", noCard)
		}
	}
}

func TestCoverOrder(t *testing.T) {
	now := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	shows := []site.Show{
		{Slug: "a", Latest: now.AddDate(-3, 0, 0)},
		{Slug: "b", Latest: now.AddDate(0, -2, 0)},
		{Slug: "c", Latest: now.AddDate(-5, 0, 0)},
		{Slug: "d", Latest: now.AddDate(0, -1, 0)},
		{Slug: "e", Latest: now.AddDate(0, -11, 0)},
		{Slug: "f", Latest: now.AddDate(-2, 0, 0)},
	}
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	got := site.CoverOrder(site.Config{Favourites: []string{"c", "b"}}, shows, now, reverse)
	if want := "c b d e f a"; strings.Join(got, " ") != want {
		t.Errorf("order is %v, want %s", got, want)
	}
}

func TestCardInputs(t *testing.T) {
	a, b := testJPEG(t, 400, 400), testJPEG(t, 300, 300)
	base := site.CardInputs("Feeds", "About", "1 show", [][]byte{a})
	if base != site.CardInputs("Feeds", "About", "1 show", [][]byte{a}) {
		t.Error("the same inputs gave different results")
	}
	for name, got := range map[string]string{
		"title":       site.CardInputs("Other", "About", "1 show", [][]byte{a}),
		"description": site.CardInputs("Feeds", "Other", "1 show", [][]byte{a}),
		"summary":     site.CardInputs("Feeds", "About", "2 shows", [][]byte{a}),
		"cover":       site.CardInputs("Feeds", "About", "1 show", [][]byte{b}),
		"more covers": site.CardInputs("Feeds", "About", "1 show", [][]byte{a, a}),
		"boundaries":  site.CardInputs("FeedsAbout", "", "1 show", [][]byte{a}),
	} {
		if got == base {
			t.Errorf("changing the %s didn't change the inputs", name)
		}
	}
}
