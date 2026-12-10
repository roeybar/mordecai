package wordset

import (
	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// LangPair validates distinct language tags, retaining their order.
func LangPair(a, b string) ([2]string, error) {
	a, err := textnorm.CanonLang(a)
	if err != nil {
		return [2]string{}, ErrLanguage
	}
	b, err = textnorm.CanonLang(b)
	if err != nil {
		return [2]string{}, ErrLanguage
	}
	if a == b {
		return [2]string{}, ErrSameLanguage
	}
	return [2]string{a, b}, nil
}

// TermLimit returns the term's limit for one canonical language tag.
func TermLimit(lang string) int {
	if lang == "he" {
		return 512
	}
	return 256
}

// ParseDirection accepts either orientation of the stored language pair.
func ParseDirection(s string, langs [2]string) (lockmatch.Direction, error) {
	if s == langs[0]+"2"+langs[1] {
		return lockmatch.Direction{From: langs[0], To: langs[1]}, nil
	}
	if s == langs[1]+"2"+langs[0] {
		return lockmatch.Direction{From: langs[1], To: langs[0]}, nil
	}
	return lockmatch.Direction{}, ErrDirection
}

// DirectionName gives a direction's source and target tags joined by 2.
func DirectionName(d lockmatch.Direction) string { return d.From + "2" + d.To }
