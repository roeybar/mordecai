package lockmatch

import (
	"strings"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

type termPlan struct {
	needle   string
	blank    bool
	prefixOK bool
	prof     textnorm.Profile
}

func planTerm(term string, p textnorm.Profile) termPlan {
	u := textnorm.Unpoint(term)
	if textnorm.IsBlank(u) {
		return termPlan{blank: true}
	}
	if p.Fold == textnorm.FoldPyLower {
		u = textnorm.PyLower(u)
	}
	prefixOK := p.HasProclitics() && firstRun(u, p.Proclitics.Letter) >= p.Proclitics.MinFirstRun
	return termPlan{needle: u, prefixOK: prefixOK, prof: p}
}

func firstRun(u string, letter func(rune) bool) int {
	n := 0
	for _, r := range u {
		if !letter(r) {
			break
		}
		n++
	}
	return n
}

func prepareText(text string, p textnorm.Profile) string {
	u := textnorm.Unpoint(text)
	if p.Fold == textnorm.FoldPyLower {
		u = textnorm.PyLower(u)
	}
	return u
}

func findLock(prepared string, t termPlan) bool {
	if t.blank {
		return false
	}
	for off := 0; off <= len(prepared); {
		i := strings.Index(prepared[off:], t.needle)
		if i < 0 {
			return false
		}
		j := off + i
		e := j + len(t.needle)
		afterOK := e == len(prepared)
		if !afterOK {
			r, size := utf8.DecodeRuneInString(prepared[e:])
			if size > 0 {
				afterOK = !textnorm.IsWord(r)
			}
		}
		beforeOK := false
		pos := j
		for k := 0; ; k++ {
			if pos == 0 {
				beforeOK = true
				break
			}
			r, size := utf8.DecodeLastRuneInString(prepared[:pos])
			if !textnorm.IsWord(r) {
				beforeOK = true
				break
			}
			if !t.prefixOK || k == t.prof.Proclitics.MaxDepth || !strings.ContainsRune(t.prof.Proclitics.Letters, r) {
				break
			}
			pos -= size
		}
		if afterOK && beforeOK {
			return true
		}
		r, size := utf8.DecodeRuneInString(prepared[j:])
		if r == utf8.RuneError && size == 0 {
			return false
		}
		off = j + size
	}
	return false
}

// ContainsLock reports a literal lock with Python word boundaries and profiles.
// Invalid UTF-8 in either text or term returns false.
func ContainsLock(text, term, lang string) bool {
	if !utf8.ValidString(text) || !utf8.ValidString(term) {
		return false
	}
	p := textnorm.Lookup(lang)
	return findLock(prepareText(text, p), planTerm(term, p))
}
