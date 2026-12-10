package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/Stephan5/podcastinator/internal/feedcsv"
)

func TestEpisodeFilenames(t *testing.T) {
	var records []feedcsv.Record
	for i, u := range []string{
		"https://cdn.example.com/e/1/media.mp3",
		"https://cdn.example.com/e/2/media.mp3?x=1",
		"https://cdn.example.com/e/1/media.mp3", // the same audio listed twice
		"https://example.com/ep.M4A",
		"https://example.com/a.mp3", "https://example.com/b.mp3", "https://example.com/c.mp3",
		"https://example.com/d.mp3", "https://example.com/e.mp3",
		"https://example.com/f.mp3",
	} {
		title := []string{"Pilot", "Bill & Ben's Q&A", "Pilot", "Ünïcode"}[min(i, 3)]
		records = append(records, feedcsv.Record{Title: title, URL: u})
	}
	got, err := episodeFilenames(records)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"001-pilot.mp3", "002-bill-ben-s-q-a.mp3", "003-pilot.mp3", "004-n-code.M4A"}
	if !slices.Equal(got[:4], want) || got[9] != "010-n-code.mp3" {
		t.Errorf("episodeFilenames = %q; want it to start %q and end 010-n-code.mp3", got, want)
	}

	// Only a feed of over 999 episodes gets more digits.
	many := make([]feedcsv.Record, 1000)
	for i := range many {
		many[i] = feedcsv.Record{Title: "Ep", URL: "https://example.com/ep.mp3"}
	}
	if got, _ := episodeFilenames(many); got[0] != "0001-ep.mp3" || got[999] != "1000-ep.mp3" {
		t.Errorf("1000 episodes: got %q … %q; want 0001-ep.mp3 … 1000-ep.mp3", got[0], got[999])
	}

	records[1].URL = "https://example.com/page.html"
	if _, err := episodeFilenames(records); err == nil || !strings.Contains(err.Error(), `item 2 ("Bill & Ben's Q&A")`) {
		t.Errorf("expected an error naming item 2 for an unsupported extension, got %v", err)
	}
}
