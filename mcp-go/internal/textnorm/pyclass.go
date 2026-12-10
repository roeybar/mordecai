package textnorm

import (
	"strings"
	"unicode"
)

// IsWord implements Python's Unicode regular-expression word class.
func IsWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

// IsPySpace implements Python's str.isspace predicate.
func IsPySpace(r rune) bool {
	return unicode.IsSpace(r) || r >= 0x1C && r <= 0x1F
}

// PyStrip removes Python whitespace at both ends of s.
func PyStrip(s string) string {
	return strings.TrimFunc(s, IsPySpace)
}

// IsBlank reports whether s contains only Python whitespace.
func IsBlank(s string) bool {
	return PyStrip(s) == ""
}

// IsHebrewLetter reports letters in the Hebrew block, including Yiddish letters.
func IsHebrewLetter(r rune) bool {
	return r >= 0x0590 && r <= 0x05FF && unicode.IsLetter(r)
}

func isCased(r rune) bool {
	return unicode.In(r, unicode.Lu, unicode.Ll, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

func isCaseIgnorable(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) || caseIgnorableExtra(r)
}

func caseIgnorableExtra(r rune) bool {
	switch r {
	case 0x0027, 0x002E, 0x003A, 0x00B7, 0x0387, 0x055F, 0x05F4,
		0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55,
		0xFF07, 0xFF0E, 0xFF1A:
		return true
	default:
		return false
	}
}
