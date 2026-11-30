package localcopy_test

import (
	"reflect"
	"testing"

	"github.com/Stephan5/podcastinator/internal/localcopy"
)

func files(names ...string) []localcopy.File {
	var out []localcopy.File
	for _, n := range names {
		out = append(out, localcopy.File{Name: n, Size: -1})
	}
	return out
}

func TestFind(t *testing.T) {
	tests := []struct {
		name       string
		wants      []localcopy.File
		haves      []localcopy.File
		want       map[string]localcopy.Match
		wantExtras []string
	}{
		{
			name:  "exact",
			wants: files("001-a.mp3"),
			haves: files("001-a.mp3"),
			want:  map[string]localcopy.Match{"001-a.mp3": {Have: "001-a.mp3", How: localcopy.Exact}},
		},
		{
			name:  "padding either way",
			wants: files("007-a.mp3", "08-b.mp3", "0100-c.mp3"),
			haves: files("7-a.mp3", "008-b.mp3", "100-c.mp3"),
			want: map[string]localcopy.Match{
				"007-a.mp3":  {Have: "7-a.mp3", How: localcopy.Padding},
				"08-b.mp3":   {Have: "008-b.mp3", How: localcopy.Padding},
				"0100-c.mp3": {Have: "100-c.mp3", How: localcopy.Padding},
			},
		},
		{
			name:  "renumbered",
			wants: files("104-6music-23-feb-2008.mp3", "105-6music-01-mar-2008.mp3"),
			haves: files("105-6music-23-feb-2008.mp3", "106-6music-01-mar-2008.mp3", "104-6music-15-feb-2008.mp3"),
			want: map[string]localcopy.Match{
				"104-6music-23-feb-2008.mp3": {Have: "105-6music-23-feb-2008.mp3", How: localcopy.Renumbered},
				"105-6music-01-mar-2008.mp3": {Have: "106-6music-01-mar-2008.mp3", How: localcopy.Renumbered},
			},
			wantExtras: []string{"104-6music-15-feb-2008.mp3"},
		},
		{
			name:  "episode number in the title, and an -audio suffix",
			wants: files("157-156-the-secret-life.m4a", "186-aliens-ep-179.mp3"),
			haves: files("157-the-secret-life.m4a", "186-aliens-ep-179-audio.mp3"),
			want: map[string]localcopy.Match{
				"157-156-the-secret-life.m4a": {Have: "157-the-secret-life.m4a", How: localcopy.Title},
				"186-aliens-ep-179.mp3":       {Have: "186-aliens-ep-179-audio.mp3", How: localcopy.Title},
			},
		},
		{
			name:       "dates aren't episode numbers",
			wants:      files("300-2008-01-03-thursday.mp3"),
			haves:      files("299-2008-01-10-thursday.mp3"),
			want:       map[string]localcopy.Match{},
			wantExtras: []string{"299-2008-01-10-thursday.mp3"},
		},
		{
			name: "size, when nothing else matches",
			wants: []localcopy.File{
				{Name: "01-i-partridge-we-need-to-talk-about-alan.mp3", Size: 1234},
				{Name: "02-unknown-size.mp3", Size: -1},
			},
			haves: []localcopy.File{
				{Name: "1-i-partridge.mp3", Size: 1234},
				{Name: "x.mp3", Size: -1},
			},
			want: map[string]localcopy.Match{
				"01-i-partridge-we-need-to-talk-about-alan.mp3": {Have: "1-i-partridge.mp3", How: localcopy.Size},
			},
			wantExtras: []string{"x.mp3"},
		},
		{
			name: "same titles told apart by size",
			wants: []localcopy.File{
				{Name: "166-6music-27-jun-2009.mp3", Size: 10},
				{Name: "167-6music-27-jun-2009.mp3", Size: 20},
			},
			haves: []localcopy.File{
				{Name: "174-6music-27-jun-2009.mp3", Size: 20},
				{Name: "173-6music-27-jun-2009.mp3", Size: 10},
			},
			want: map[string]localcopy.Match{
				"166-6music-27-jun-2009.mp3": {Have: "173-6music-27-jun-2009.mp3", How: localcopy.Size},
				"167-6music-27-jun-2009.mp3": {Have: "174-6music-27-jun-2009.mp3", How: localcopy.Size},
			},
		},
		{
			name:       "two candidates: neither taken",
			wants:      files("001-a.mp3"),
			haves:      files("1-a.mp3", "01-a.mp3"),
			want:       map[string]localcopy.Match{},
			wantExtras: []string{"01-a.mp3", "1-a.mp3"},
		},
		{
			name:  "an exact match isn't taken by another episode",
			wants: files("005-x.mp3", "006-x.mp3"),
			haves: files("006-x.mp3"),
			want:  map[string]localcopy.Match{"006-x.mp3": {Have: "006-x.mp3", How: localcopy.Exact}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, extras := localcopy.Find(tc.wants, tc.haves)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("matches:\n got %v\nwant %v", got, tc.want)
			}
			if len(extras) != 0 || len(tc.wantExtras) != 0 {
				if !reflect.DeepEqual(extras, tc.wantExtras) {
					t.Errorf("extras: got %v, want %v", extras, tc.wantExtras)
				}
			}
		})
	}
}
