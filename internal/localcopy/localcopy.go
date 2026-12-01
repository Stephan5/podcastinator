// Package localcopy matches a feed's episodes to the files in a local copy
// of its audio, such as one audio download made earlier, when the feed's
// file names have changed since: different zero padding, episodes
// renumbered, an episode number added to titles, an -audio suffix dropped,
// or a title changed altogether.
package localcopy

import (
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// How says how a file was matched to an episode.
type How string

const (
	// Exact: the file already has the episode's name.
	Exact How = "exact"
	// Padding: the same number and title, padded differently
	// (7-x.mp3 for 007-x.mp3).
	Padding How = "padding"
	// Renumbered: the same title under another number (005-x.mp3 for
	// 006-x.mp3).
	Renumbered How = "renumbered"
	// Title: the same title once an episode number at its start and an
	// -audio suffix are left out (157-x.m4a for 157-156-x.m4a,
	// 186-x-audio.mp3 for 186-x.mp3).
	Title How = "title"
	// Size: a file the same size, to the byte, as the episode's audio.
	Size How = "size"
)

// File is an episode's file name, or a local file's, and its size in bytes,
// or -1 if it isn't known.
type File struct {
	Name string
	Size int64
}

// Match is a local file matched to an episode.
type Match struct {
	Have string
	How  How
}

// Find matches each episode in wants to a file in haves, trying each way in
// turn (Exact, Padding, Renumbered, Title, Size) and taking a match only
// when it's the only one: one episode and one file share the key. It
// returns the matches by episode name, and the files left unmatched, sorted.
func Find(wants, haves []File) (map[string]Match, []string) {
	matches := map[string]Match{}
	free := map[string]bool{}
	for _, h := range haves {
		free[h.Name] = true
	}
	sizeOf := map[string]int64{}
	for _, h := range haves {
		sizeOf[h.Name] = h.Size
	}

	unmatched := func() []File {
		var out []File
		for _, w := range wants {
			if _, ok := matches[w.Name]; !ok {
				out = append(out, w)
			}
		}
		return out
	}
	freeFiles := func() []File {
		var out []File
		for _, h := range haves {
			if free[h.Name] {
				out = append(out, h)
			}
		}
		return out
	}
	claim := func(how How, wantKey, haveKey func(File) string) {
		for w, h := range uniquePairs(unmatched(), freeFiles(), wantKey, haveKey) {
			matches[w] = Match{Have: h, How: how}
			delete(free, h)
		}
	}

	for _, w := range wants {
		if free[w.Name] {
			matches[w.Name] = Match{Have: w.Name, How: Exact}
			delete(free, w.Name)
		}
	}
	claim(Padding, unpadded, unpadded)
	claim(Renumbered, titleOf, titleOf)
	claim(Title, looseTitle, looseTitle)
	size := func(f File) string {
		if f.Size < 0 {
			return ""
		}
		return strconv.FormatInt(f.Size, 10)
	}
	claim(Size, size, size)

	var extras []string
	for name := range free {
		extras = append(extras, name)
	}
	sort.Strings(extras)
	return matches, extras
}

// uniquePairs pairs wants and haves that share a key no other want or have
// has. An empty key never matches.
func uniquePairs(wants, haves []File, wantKey, haveKey func(File) string) map[string]string {
	byWant := map[string][]string{}
	for _, w := range wants {
		if k := wantKey(w); k != "" {
			byWant[k] = append(byWant[k], w.Name)
		}
	}
	byHave := map[string][]string{}
	for _, h := range haves {
		if k := haveKey(h); k != "" {
			byHave[k] = append(byHave[k], h.Name)
		}
	}
	pairs := map[string]string{}
	for k, ws := range byWant {
		if hs := byHave[k]; len(ws) == 1 && len(hs) == 1 {
			pairs[ws[0]] = hs[0]
		}
	}
	return pairs
}

var numbered = regexp.MustCompile(`^(\d+)-(.+)$`)

// unpadded is the name with its number's leading zeros taken off.
func unpadded(f File) string {
	m := numbered.FindStringSubmatch(f.Name)
	if m == nil {
		return ""
	}
	n := strings.TrimLeft(m[1], "0")
	if n == "" {
		n = "0"
	}
	return n + "-" + m[2]
}

// titleOf is the name without its number.
func titleOf(f File) string {
	m := numbered.FindStringSubmatch(f.Name)
	if m == nil {
		return ""
	}
	return m[2]
}

var (
	leadingNumber = regexp.MustCompile(`^\d+-`)
	// An episode number at the start of a title: 156-foo, but not the year
	// of 2007-06-21-foo.
	episodeNumber = regexp.MustCompile(`^\d+-(\D)`)
)

// looseTitle is the name without its number, an episode number at the start
// of its title or an -audio suffix, with the extension lowercased.
func looseTitle(f File) string {
	ext := filepath.Ext(f.Name)
	base := strings.TrimSuffix(f.Name, ext)
	base = leadingNumber.ReplaceAllString(base, "")
	base = episodeNumber.ReplaceAllString(base, "$1")
	base = strings.TrimSuffix(base, "-audio")
	if base == "" {
		return ""
	}
	return base + strings.ToLower(ext)
}
