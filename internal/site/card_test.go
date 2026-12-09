package site

import (
	"slices"
	"testing"
)

func TestClauses(t *testing.T) {
	for in, want := range map[string][]string{
		"A small archive, just in case: they vanish; ok": {"A small archive,", "just in case:", "they vanish;", "ok"},
		"No punctuation":     {"No punctuation"},
		"6,659 episodes, 20": {"6,659 episodes,", "20"},
		"Trailing comma, ":   {"Trailing comma,", ""},
		"":                   {""},
	} {
		if got := clauses(in); !slices.Equal(got, want) {
			t.Errorf("clauses(%q) = %q, want %q", in, got, want)
		}
	}
}
