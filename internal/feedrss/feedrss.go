// Package feedrss builds podcast RSS feeds and parses them for import.
package feedrss

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/Stephan5/podcastinator/internal/dateutil"
	"github.com/Stephan5/podcastinator/internal/feedcsv"
	"github.com/Stephan5/podcastinator/internal/urlutil"
)

const githubRepo = "Stephan5/podcastinator"

// FormatVersion identifies what Build makes of a given set of inputs. It's
// part of every feed's inputs hash, so bump it whenever a change alters
// Build's output: feeds built before the change then count as out of date,
// and publish refuses them until they're rebuilt. TestFormatVersion fails
// until it's bumped.
const FormatVersion = 7

// DefaultConcurrency is how many Content-Length lookups Build makes at once
// when FeedOptions.Concurrency isn't set.
const DefaultConcurrency = 8

// httpClient makes the HEAD requests. The timeout stops one unresponsive host
// from hanging a build.
var httpClient = &http.Client{Timeout: 10 * time.Second}

// FeedOptions is everything about a feed but its episodes.
type FeedOptions struct {
	Title       string
	Description string
	Author      string
	WebsiteURL  string
	ImageURL    string
	FeedURL     string

	// Type is the show's itunes:type, "episodic" or "serial"; empty leaves
	// it out, which apps treat as episodic.
	Type string

	// InputsHash, if set, is stamped into the feed (see StampInputs) so
	// publish can tell whether feed.xml is up to date with its inputs.
	InputsHash string

	// ContentLengthFetcher returns an episode's length in bytes, by a HEAD
	// request if nil. It's called concurrently.
	ContentLengthFetcher func(url string) (string, error)

	// Concurrency is how many Content-Length lookups run at once. Zero or
	// less means DefaultConcurrency.
	Concurrency int
}

// SetDefaults fills in the website link, which defaults to this tool's GitHub
// repo. FeedURL and ImageURL have no default: they're where the feed is hosted,
// which only the caller knows.
func (o *FeedOptions) SetDefaults() {
	if o.WebsiteURL == "" {
		o.WebsiteURL = "https://github.com/" + githubRepo
	}
}

// xmlEscapeText escapes &, < and > for an XML text node, leaving quotes, which
// only need escaping in attributes. It unescapes s first, as titles in the CSV
// can hold entities such as &amp;, which would otherwise come out as &amp;amp;.
func xmlEscapeText(s string) string {
	s = html.UnescapeString(s)
	var buf strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		default:
			buf.WriteRune(r)
		}
	}
	return buf.String()
}

// xmlEscapeAttr escapes s for an XML attribute value, quotes included.
func xmlEscapeAttr(s string) string {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(s)) //nolint:errcheck
	return buf.String()
}

var rssTemplate = template.Must(template.New("rss").Funcs(template.FuncMap{
	"xmlEscape":     xmlEscapeText,
	"xmlEscapeAttr": xmlEscapeAttr,
}).Parse(`<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:atom="http://www.w3.org/2005/Atom" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:wfw="http://wellformedweb.org/CommentAPI/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:googleplay="http://www.google.com/schemas/play-podcasts/1.0" xmlns:spotify="http://www.spotify.com/ns/rss" xmlns:podcast="https://podcastindex.org/namespace/1.0" xmlns:media="http://search.yahoo.com/mrss/" version="2.0">
  <channel>
    <atom:link href="{{xmlEscapeAttr .FeedURL}}" rel="self" type="application/rss+xml"/>
    <title>{{xmlEscape .Title}}</title>
    <description>{{xmlEscape .Description}}</description>
    <itunes:summary>{{xmlEscape .Description}}</itunes:summary>
    {{- if .Author}}
    <itunes:author>{{xmlEscape .Author}}</itunes:author>
    {{- end}}
    {{- if .Type}}
    <itunes:type>{{.Type}}</itunes:type>
    {{- end}}
    <itunes:block>Yes</itunes:block>
    <podcast:block>yes</podcast:block>
    <language>en-gb</language>
    <link>{{xmlEscape .WebsiteURL}}</link>
    <itunes:image href="{{xmlEscapeAttr .ImageURL}}"/>
    <image>
      <url>{{xmlEscape .ImageURL}}</url>
      <title>{{xmlEscape .Title}}</title>
      <link>{{xmlEscape .WebsiteURL}}</link>
    </image>
    <generator>{{.Repo}}</generator>
    <lastBuildDate>{{.BuildDate}}</lastBuildDate>
    <pubDate>{{.BuildDate}}</pubDate>
    {{- range .Items}}
    <item>
      <link>{{xmlEscapeAttr .Link}}</link>
      <guid{{if not .PermaLink}} isPermaLink="false"{{end}}>{{xmlEscapeAttr .GUID}}</guid>
      <title>{{xmlEscape .Title}}</title>
      <itunes:episode>{{.Number}}</itunes:episode>
      {{- if .Description}}
      <description>{{.Description}}</description>
      {{- end}}
      <pubDate>{{.PubDate}}</pubDate>
      <enclosure url="{{xmlEscapeAttr .Link}}" length="{{.Length}}" type="{{.MimeType}}"/>
    </item>
    {{- end}}
  </channel>
</rss>
{{- if .InputsHash}}
<!-- podcastinator-inputs: {{.InputsHash}} -->
{{- end}}
`))

type rssTemplateData struct {
	Title       string
	Description string
	Author      string
	WebsiteURL  string
	ImageURL    string
	FeedURL     string
	Repo        string
	BuildDate   string
	Type        string
	InputsHash  string
	Items       []rssItem
}

type rssItem struct {
	Number      int
	Title       string
	Description string
	PubDate     string
	Link        string
	GUID        string
	PermaLink   bool
	Length      string
	MimeType    string
}

// Build renders the feed, sending a HEAD request for each episode's length.
func Build(opts FeedOptions, records []feedcsv.Record, logger io.Writer) ([]byte, error) {
	if logger == nil {
		logger = io.Discard
	}
	if opts.FeedURL == "" || opts.ImageURL == "" {
		return nil, fmt.Errorf("feed URL and image URL are required")
	}

	buildDate := time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")

	fetcher := opts.ContentLengthFetcher
	if fetcher == nil {
		fetcher = fetchContentLength
	}

	// Check every record before making any requests, so bad data fails fast.
	encodedURLs := make([]string, len(records))
	for i, rec := range records {
		num := i + 1
		if err := dateutil.ValidateRFC2822(rec.Date); err != nil {
			return nil, fmt.Errorf("item %d (%q): %w", num, rec.Title, err)
		}
		// Descriptions go into the feed verbatim, so one that isn't valid XML,
		// like a bare &, would stop apps reading the whole feed.
		if err := xml.Unmarshal([]byte("<d>"+rec.Description+"</d>"), new(struct{})); err != nil {
			return nil, fmt.Errorf("item %d (%q): description isn't valid in a feed (%v); escape it as import does, & as &amp; and < as &lt;", num, rec.Title, err)
		}
		encodedURL, err := urlutil.Encode(rec.URL)
		if err != nil {
			return nil, fmt.Errorf("item %d: encode URL: %w", num, err)
		}
		encodedURLs[i] = encodedURL
	}

	if len(records) > 0 {
		fmt.Fprintf(logger, "Fetching Content-Length for %d episodes...\n\n", len(records))
	}
	lengths, err := fetchContentLengths(records, encodedURLs, fetcher, opts.Concurrency)
	if err != nil {
		return nil, err
	}

	items := make([]rssItem, 0, len(records))
	for i, rec := range records {
		num := i + 1
		fmt.Fprintf(logger, "Title: %q\nDate: %q\nLink: %q\n", rec.Title, rec.Date, rec.URL)

		encodedURL := encodedURLs[i]
		if encodedURL != rec.URL {
			fmt.Fprintf(logger, "Encoded URL: %s\n", encodedURL)
		}

		length := lengths[i]
		if strings.TrimSpace(length) == "" {
			return nil, fmt.Errorf("item %d (%q): resolve URL %q for content-length: empty Content-Length", num, rec.Title, encodedURL)
		}
		fmt.Fprintf(logger, "Length: %q\n", length)

		cleanURL := urlutil.StripQuery(encodedURL)
		ext := ""
		if dotIdx := strings.LastIndex(cleanURL, "."); dotIdx != -1 {
			ext = cleanURL[dotIdx:]
		}
		mimeType := urlutil.MimeTypeForExtension(ext)

		// Episodes published before GUIDs were stored used their URL, and
		// keep it, written exactly as it was, & escaped twice. Those are still
		// URLs, so they stay permalinks; anything else (a UUID) isn't one.
		guid := rec.GUID
		if guid == "" {
			guid = urlutil.HTMLEscape(encodedURL)
		}
		permaLink := strings.HasPrefix(guid, "http://") || strings.HasPrefix(guid, "https://")

		items = append(items, rssItem{
			Number:      num,
			Title:       rec.Title,
			Description: rec.Description,
			PubDate:     rec.Date,
			Link:        encodedURL,
			GUID:        guid,
			PermaLink:   permaLink,
			Length:      length,
			MimeType:    mimeType,
		})
		fmt.Fprintln(logger)
	}

	// RSS requires a channel description, so a show without one gets its
	// title. Apps show it as the show's notes.
	description := opts.Description
	if description == "" {
		description = opts.Title
	}

	data := rssTemplateData{
		Title:       opts.Title,
		Description: description,
		Author:      opts.Author,
		WebsiteURL:  opts.WebsiteURL,
		ImageURL:    opts.ImageURL,
		FeedURL:     opts.FeedURL,
		Repo:        githubRepo,
		BuildDate:   buildDate,
		Type:        opts.Type,
		InputsHash:  opts.InputsHash,
		Items:       items,
	}

	var buf bytes.Buffer
	if err := rssTemplate.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("render RSS template: %w", err)
	}

	return buf.Bytes(), nil
}

// fetchContentLengths looks up every episode's Content-Length, up to
// concurrency at a time, and returns them in record order. Once a lookup fails
// no new ones start, and the error returned is the first record's that failed.
func fetchContentLengths(records []feedcsv.Record, urls []string, fetcher func(string) (string, error), concurrency int) ([]string, error) {
	if concurrency <= 0 {
		concurrency = DefaultConcurrency
	}
	lengths := make([]string, len(urls))
	errs := make([]error, len(urls))
	var failed atomic.Bool
	var wg sync.WaitGroup
	sem := make(chan struct{}, concurrency)
	for i, u := range urls {
		sem <- struct{}{}
		if failed.Load() {
			<-sem
			break
		}
		wg.Go(func() {
			defer func() { <-sem }()
			lengths[i], errs[i] = fetcher(u)
			if errs[i] != nil {
				failed.Store(true)
			}
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("item %d (%q): resolve URL %q for content-length: %w", i+1, records[i].Title, urls[i], err)
		}
	}
	return lengths, nil
}

// fetchAttempts is how many HEAD requests fetchContentLength makes before
// giving up on a 5xx or a dropped connection. A build sends thousands, so the
// odd 503 from S3 or CloudFront shouldn't end it.
const fetchAttempts = 3

// fetchRetryWait is the wait before the first retry, doubling after. It
// outlasts the 10 seconds CloudFront caches an error for by default.
var fetchRetryWait = 12 * time.Second

// fetchContentLength returns rawURL's Content-Length, from a HEAD request.
func fetchContentLength(rawURL string) (string, error) {
	var (
		length string
		retry  bool
		err    error
	)
	for attempt := 1; attempt <= fetchAttempts; attempt++ {
		if attempt > 1 {
			time.Sleep(fetchRetryWait << (attempt - 2))
		}
		if length, retry, err = headContentLength(rawURL); err == nil || !retry {
			break
		}
	}
	return length, err
}

// headContentLength reports whether a failure is worth retrying.
func headContentLength(rawURL string) (string, bool, error) {
	resp, err := httpClient.Head(rawURL) //nolint:noctx
	if err != nil {
		// Not when it never connected: a wrong or dead host won't come back.
		opErr, ok := errors.AsType[*net.OpError](err)
		return "", !ok || opErr.Op != "dial", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", resp.StatusCode >= 500, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return strings.TrimSpace(resp.Header.Get("Content-Length")), false, nil
}

// HashContent hashes a feed, ignoring the lastBuildDate and pubDate that
// change on every build.
func HashContent(xmlBytes []byte) string {
	h := sha256.New()
	for line := range strings.SplitSeq(string(xmlBytes), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<lastBuildDate>") || strings.HasPrefix(trimmed, "<pubDate>") {
			continue
		}
		h.Write([]byte(line))
		h.Write([]byte("\n"))
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

var inputsStamp = regexp.MustCompile(`<!-- podcastinator-inputs: ([0-9a-f]+) -->`)

// StampedInputs returns the inputs hash that Build stamped into a feed, or ""
// if it has none (a feed built before stamping, or by something else).
func StampedInputs(xmlBytes []byte) string {
	m := inputsStamp.FindSubmatch(xmlBytes)
	if m == nil {
		return ""
	}
	return string(m[1])
}

const itunesNS = "http://www.itunes.com/dtds/podcast-1.0.dtd"

type rssDoc struct {
	XMLName xml.Name   `xml:"rss"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string       `xml:"title"`
	Description string       `xml:"description"`
	Author      string       `xml:"http://www.itunes.com/dtds/podcast-1.0.dtd author"`
	Links       []rssLink    `xml:"link"`
	Images      []rssImage   `xml:"image"`
	Items       []rssDocItem `xml:"item"`
}

// rssLink matches <link> in any namespace, so atom:link (whose text is
// empty) can be told apart from the channel's own <link>.
type rssLink struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}

// rssImage matches both <image><url>…</url></image> and <itunes:image href="…"/>.
type rssImage struct {
	XMLName xml.Name
	URL     string `xml:"url"`
	Href    string `xml:"href,attr"`
}

type rssDocItem struct {
	Title       string       `xml:"title"`
	Description string       `xml:"description"`
	PubDate     string       `xml:"pubDate"`
	GUID        string       `xml:"guid"`
	Enclosure   rssEnclosure `xml:"enclosure"`
}

type rssEnclosure struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

// ParsedFeed is a show and its episodes, read from its RSS feed.
type ParsedFeed struct {
	Title       string
	Description string
	Author      string
	Link        string
	ImageURL    string
	Records     []feedcsv.Record
}

// Parse reads an RSS feed, returning its episodes oldest first.
func Parse(r io.Reader) (*ParsedFeed, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("read RSS: %w", err)
	}

	var doc rssDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse RSS XML: %w", err)
	}

	ch := doc.Channel
	feed := &ParsedFeed{
		Title:       strings.TrimSpace(ch.Title),
		Description: strings.TrimSpace(ch.Description),
		Author:      strings.TrimSpace(ch.Author),
	}
	for _, l := range ch.Links {
		if l.XMLName.Space == "" && strings.TrimSpace(l.Value) != "" {
			feed.Link = strings.TrimSpace(l.Value)
			break
		}
	}
	// Prefer itunes:image, which Apple requires to be the full-size artwork.
	for _, img := range ch.Images {
		if img.XMLName.Space == itunesNS && img.Href != "" {
			feed.ImageURL = strings.TrimSpace(img.Href)
		}
	}
	for _, img := range ch.Images {
		if feed.ImageURL == "" && img.URL != "" {
			feed.ImageURL = strings.TrimSpace(img.URL)
		}
	}

	type itemWithTime struct {
		rec feedcsv.Record
		t   time.Time
	}
	var items []itemWithTime

	for _, item := range ch.Items {
		t, err := dateutil.ParseRFC2822(item.PubDate)
		if err != nil {
			return nil, fmt.Errorf("item %q: %w", item.Title, err)
		}

		// Only the enclosure is audio. An item's <link> is usually the
		// episode's web page, so an item without an enclosure gets no URL,
		// and import skips it.
		decodedURL := urlutil.HTMLUnescape(item.Enclosure.URL)

		items = append(items, itemWithTime{
			rec: feedcsv.Record{
				Title:       item.Title,
				Description: item.Description,
				Date:        item.PubDate,
				URL:         decodedURL,
				GUID:        strings.TrimSpace(item.GUID),
			},
			t: t,
		})
	}

	// Episodes that share a date keep the source's order, read oldest first:
	// most feeds list the newest first, so those are read backwards.
	if len(items) > 0 && items[0].t.After(items[len(items)-1].t) {
		slices.Reverse(items)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].t.Before(items[j].t)
	})

	for _, it := range items {
		feed.Records = append(feed.Records, it.rec)
	}

	return feed, nil
}
