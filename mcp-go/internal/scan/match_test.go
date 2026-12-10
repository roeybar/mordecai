package scan

import (
	"slices"
	"strings"
	"testing"
)

func TestEnglishBoundaries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, text, term string
		want             bool
	}{
		{"whole", "zorvak", "zorvak", true},
		{"punctuation", "(zorvak)!", "zorvak", true},
		{"left-word", "xzorvak", "zorvak", false},
		{"right-word", "zorvakx", "zorvak", false},
		{"underscore", "zorvak_", "zorvak", false},
		{"unicode-word", "\u03b6zorvak", "zorvak", false},
		{"mark-boundary", "zorvak\u0301", "zorvak", true},
		{"literal-dot", "x.y", "x.y", true},
		{"dot-is-not-wildcard", "xay", "x.y", false},
		{"phrase", "blint quor", "blint quor", true},
		{"exact-spacing", "blint  quor", "blint quor", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := matchEnglish([]rune(c.text), []rune(c.term)); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestHebrewPrefixes(t *testing.T) {
	t.Parallel()
	for depth := 0; depth <= 5; depth++ {
		t.Run(strings.Repeat("v", depth)+"term", func(t *testing.T) {
			t.Parallel()
			terms := map[string]struct{}{"\u05d6\u05e7": {}}
			text := strings.Repeat("\u05d5", depth) + "\u05d6\u05e7"
			if got := scanHebrew(text, terms); got != (depth <= 4) {
				t.Fatalf("prefix depth %d differs", depth)
			}
		})
	}
	for _, c := range []struct {
		name, token string
		want        []string
	}{
		{"short-reading", "\u05d5\u05d6", []string{}},
		{"one-prefix", "\u05d5\u05d6\u05e7", []string{"\u05d6\u05e7"}},
		{"non-prefix", "\u05d6\u05e7\u05d6\u05e7", []string{}},
		{"four-prefixes", "\u05d5\u05d4\u05d1\u05db\u05d6\u05e7", []string{
			"\u05d4\u05d1\u05db\u05d6\u05e7", "\u05d1\u05db\u05d6\u05e7", "\u05db\u05d6\u05e7", "\u05d6\u05e7",
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if !slices.Equal(stripPrefixes(c.token), c.want) {
				t.Fatal("prefix readings differ")
			}
		})
	}
}

func TestHebrewNormalizationAndTokens(t *testing.T) {
	t.Parallel()
	for _, delimiter := range []rune(" \t\n\v\f\r\u001c\u001d\u001e\u001f\u0085\u00a0,.;:!?\"()[]{}-\u05f3\u05f4\u2014\u05be\u2028\u2029") {
		t.Run("delimiter-"+string(delimiter), func(t *testing.T) {
			t.Parallel()
			text := "\u05d6\u05e7\u05d6\u05e7" + string(delimiter) + "\u05d1\u05e7\u05d6\u05d1"
			if !slices.Equal(hebrewTokens(text), []string{"\u05d6\u05e7\u05d6\u05e7", "\u05d1\u05e7\u05d6\u05d1"}) {
				t.Fatal("Hebrew token delimiter differs")
			}
		})
	}
	for _, delimiter := range []string{"'", "_", "/", "\u2019"} {
		t.Run("kept-"+delimiter, func(t *testing.T) {
			t.Parallel()
			text := "\u05d6\u05e7" + delimiter + "\u05d6\u05e7"
			if !slices.Equal(hebrewTokens(text), []string{text}) {
				t.Fatal("non-delimiter was split")
			}
		})
	}
	for _, c := range []struct {
		name, text, term string
		want             bool
	}{
		{"niqqud", "\u05d6\u05b0\u05e7\u05d6\u05e7", "\u05d6\u05e7\u05d6\u05e7", true},
		{"presentation", "\ufb31\u05e7\u05d6\u05d1", "\u05d1\u05e7\u05d6\u05d1", true},
		{"maqaf", "\u05d1\u05e7\u05d6\u05d1\u05be\u05d6\u05e7\u05d6\u05e7", "\u05d6\u05e7\u05d6\u05e7", true},
		{"kept-mark", "\u05d6\u034f\u05e7\u05d6\u05e7", "\u05d6\u05e7\u05d6\u05e7", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if scanHebrew(c.text, map[string]struct{}{c.term: {}}) != c.want {
				t.Fatal("Hebrew normalization differs")
			}
		})
	}
}

func TestSplitlines(t *testing.T) {
	t.Parallel()
	for _, separator := range []string{"\n", "\r", "\r\n", "\v", "\f", "\u001c", "\u001d", "\u001e", "\u0085", "\u2028", "\u2029"} {
		t.Run("separator-"+separator, func(t *testing.T) {
			t.Parallel()
			if !slices.Equal(splitLines("zorvak"+separator+"blint quor"+separator), []string{"zorvak", "blint quor"}) {
				t.Fatal("Python line separator differs")
			}
		})
	}
	for _, c := range []struct {
		name, text string
		want       []string
	}{
		{"empty", "", []string{}},
		{"blank-line", "\n", []string{""}},
		{"two-blank-lines", "\n\n", []string{"", ""}},
		{"leading", "\nzorvak", []string{"", "zorvak"}},
		{"unit-separator-kept", "zorvak\u001fblint quor", []string{"zorvak\u001fblint quor"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if !slices.Equal(splitLines(c.text), c.want) {
				t.Fatal("line shape differs")
			}
		})
	}
}
