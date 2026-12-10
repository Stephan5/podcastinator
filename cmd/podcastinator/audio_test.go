package main

import (
	"slices"
	"testing"

	"github.com/Stephan5/podcastinator/internal/feedcsv"
)

func TestLocalFilenames(t *testing.T) {
	var records []feedcsv.Record
	for _, u := range []string{
		"https://cdn.example.com/e/1/media.mp3",
		"https://cdn.example.com/e/2/media.mp3?x=1",
		"https://cdn.example.com/e/1/media.mp3", // the same episode listed twice
		"https://example.com/ep.mp3?id=1",
		"https://example.com/ep.mp3?id=2",
		"https://example.com/other.mp3",
	} {
		records = append(records, feedcsv.Record{URL: u})
	}
	got := localFilenames(records)
	want := []string{"media.mp3", "2-media.mp3", "media.mp3", "ep.mp3", "5-ep.mp3", "other.mp3"}
	if !slices.Equal(got, want) {
		t.Errorf("localFilenames = %q; want %q", got, want)
	}
}
