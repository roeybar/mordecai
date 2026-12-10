package wordset

import (
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// NormalizedPairs validates and copies pairs in stored language order.
func NormalizedPairs(langs [2]string, entries []lockmatch.Pair) ([]lockmatch.Pair, error) {
	if len(entries) < 1 || len(entries) > MaxEntries {
		return nil, ErrEntryCount
	}
	pairs := make([]lockmatch.Pair, 0, len(entries))
	seenA := make(map[string]bool, len(entries))
	seenB := make(map[string]bool, len(entries))
	aggregate := 0
	for _, p := range entries {
		if err := ValidateString(p.A, TermLimit(langs[0]), false); err != nil {
			return nil, err
		}
		if err := ValidateString(p.B, TermLimit(langs[1]), false); err != nil {
			return nil, err
		}
		p = lockmatch.Pair{A: Normalize(p.A), B: Normalize(p.B)}
		if err := ValidateString(p.A, TermLimit(langs[0]), false); err != nil {
			return nil, err
		}
		if err := ValidateString(p.B, TermLimit(langs[1]), false); err != nil {
			return nil, err
		}
		keyA := textnorm.FoldKey(langs[0], p.A)
		keyB := textnorm.FoldKey(langs[1], p.B)
		if seenA[keyA] {
			return nil, duplicateError(langs[0])
		}
		if seenB[keyB] {
			return nil, duplicateError(langs[1])
		}
		seenA[keyA] = true
		seenB[keyB] = true
		pairs = append(pairs, p)
		aggregate += utf8.RuneCountInString(p.A) + utf8.RuneCountInString(p.B)
	}
	if aggregate > MaxAggregate {
		return nil, ErrAggregate
	}
	return pairs, nil
}

func duplicateError(lang string) error {
	switch lang {
	case "en":
		return ErrDuplicateEnglish
	case "he":
		return ErrDuplicateHebrew
	default:
		return ErrDuplicateTerm
	}
}
