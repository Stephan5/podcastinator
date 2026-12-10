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
	// Ten episodes, so numbers are padded to two digits.
	want := []string{"01-pilot.mp3", "02-bill-ben-s-q-a.mp3", "03-pilot.mp3", "04-n-code.M4A"}
	if !slices.Equal(got[:4], want) || got[9] != "10-n-code.mp3" {
		t.Errorf("episodeFilenames = %q; want it to start %q and end 10-n-code.mp3", got, want)
	}

	records[1].URL = "https://example.com/page.html"
	if _, err := episodeFilenames(records); err == nil || !strings.Contains(err.Error(), `item 2 ("Bill & Ben's Q&A")`) {
		t.Errorf("expected an error naming item 2 for an unsupported extension, got %v", err)
	}
}
