package site_test

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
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
	os.WriteFile(filepath.Join(dir, site.Filename), []byte(`{"title": " Karl's Feeds ", "description": " Shows I've kept. "}`), 0644)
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
	out, err := site.Render(site.Config{Title: "Karl's <Feeds>", Description: "Shows I've <kept> & more"}, shows)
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
		`<meta name="robots" content="noindex, nofollow">`,
		`<title>Karl&#39;s &lt;Feeds&gt;</title>`,
		`<meta name="description" content="Shows I&#39;ve &lt;kept&gt; &amp; more">`,
		`<p class="tagline">Shows I&#39;ve &lt;kept&gt; &amp; more</p>`,
		`2 shows · 1,235 episodes`,
		`Adam&#39;s &lt;Show&gt;`,
		`Radio &amp; that`,
		`1,234 episodes · 2003–2011 · latest 26 Jun 2011`,
		`1 episode · 2024 · latest 1 Mar 2024`,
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
	for _, unwanted := range []string{`class="author"`, `class="desc"`, `class="website"`, "· latest", `data-latest="0001`} {
		if strings.Contains(page, unwanted) {
			t.Errorf("page has %s for a show without one", unwanted)
		}
	}
	if !strings.Contains(page, `0 episodes</p>`) {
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
	out, err := site.Render(site.Config{Title: "Karl's Feeds"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{`name="description"`, `class="tagline"`} {
		if strings.Contains(string(out), unwanted) {
			t.Errorf("page has %s without a description", unwanted)
		}
	}
}
