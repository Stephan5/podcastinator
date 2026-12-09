package main

import (
	"slices"
	"testing"
	"time"

	"github.com/Stephan5/podcastinator/internal/site"
)

func TestCoverOrderRepeatsForTheSameFeeds(t *testing.T) {
	var shows []site.Show
	for _, slug := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		shows = append(shows, site.Show{Slug: slug})
	}
	order := func(shows []site.Show) []string {
		return site.CoverOrder(site.Config{}, shows, time.Now(), shuffler(shows).Shuffle)
	}
	first := order(shows)
	for range 5 {
		if got := order(shows); !slices.Equal(got, first) {
			t.Fatalf("order changed between runs: %v then %v", first, got)
		}
	}
	if slices.IsSorted(first) {
		t.Errorf("the order %v isn't shuffled", first)
	}
}
