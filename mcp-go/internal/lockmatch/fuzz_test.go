package lockmatch

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// refContains walks possible regex start positions and tries prefix lengths
// forward. It does not use the production term plan or reverse-boundary search.
func refContains(text, term, lang string) bool {
	if !utf8.ValidString(text) || !utf8.ValidString(term) {
		return false
	}
	needle := textnorm.Unpoint(term)
	if textnorm.IsBlank(needle) {
		return false
	}
	p := textnorm.Lookup(lang)
	needle = textnorm.FoldKey(lang, needle)
	prepared := textnorm.FoldKey(lang, textnorm.Unpoint(text))
	maxPrefix := 0
	if p.HasProclitics() {
		count := 0
		for _, r := range needle {
			if !p.Proclitics.Letter(r) {
				break
			}
			count++
		}
		if count >= p.Proclitics.MinFirstRun {
			maxPrefix = p.Proclitics.MaxDepth
		}
	}
	for start := range prepared {
		if start > 0 {
			r, width := utf8.DecodeLastRuneInString(prepared[:start])
			if width > 0 && textnorm.IsWord(r) {
				continue
			}
		}
		pos := start
		for depth := 0; depth <= maxPrefix; depth++ {
			if strings.HasPrefix(prepared[pos:], needle) {
				end := pos + len(needle)
				if end == len(prepared) {
					return true
				}
				r, width := utf8.DecodeRuneInString(prepared[end:])
				if width > 0 && !textnorm.IsWord(r) {
					return true
				}
			}
			if pos == len(prepared) {
				break
			}
			r, width := utf8.DecodeRuneInString(prepared[pos:])
			if !strings.ContainsRune(p.Proclitics.Letters, r) {
				break
			}
			pos += width
		}
	}
	return false
}

func FuzzContainsLockReference(f *testing.F) {
	f.Fuzz(func(t *testing.T, text, term, lang string) {
		got := ContainsLock(text, term, lang)
		want := refContains(text, term, lang)
		if got != want {
			t.Fatalf("match=%v reference=%v text=%q term=%q lang=%q", got, want, text, term, lang)
		}
		if (!utf8.ValidString(text) || !utf8.ValidString(term)) && (got || want) {
			t.Fatal("invalid UTF-8 matched")
		}
	})
}

func FuzzSelfMatch(f *testing.F) {
	f.Fuzz(func(t *testing.T, term string) {
		for _, lang := range []string{"en", "he", "fr"} {
			got := ContainsLock(term, term, lang)
			if !utf8.ValidString(term) {
				if got {
					t.Fatal("invalid UTF-8 matched itself")
				}
				continue
			}
			if !textnorm.IsBlank(textnorm.Unpoint(term)) && !got {
				t.Fatalf("self match failed for %q in %s", term, lang)
			}
		}
	})
}

func TestFuzzCorpora(t *testing.T) {
	t.Parallel()
	checkFuzzCorpora(t, []string{"FuzzContainsLockReference", "FuzzSelfMatch"})
}
