// Package scan implements the content filter of the reference (docs/EXPOSITION.md section 7) over the four embedded public floor lists. Off means fully off: no list applies, the floor lists included.
package scan

import (
	"path"
	"strings"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// List holds normalized terms from one language and category.
type List struct {
	Lang, Category string
	Terms          []string
}

// Error is an immutable list error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const ErrNotUTF8 Error = "scan: list is not UTF-8"

// ParseList parses one named UTF-8 list without reading the filesystem.
func ParseList(name string, data []byte) (List, bool, error) {
	stem := path.Base(name)
	if dot := strings.LastIndexByte(stem, '.'); dot > 0 && dot < len(stem)-1 {
		stem = stem[:dot]
	}
	lang, category, ok := strings.Cut(stem, ".")
	if !ok {
		return List{}, false, nil
	}
	if !utf8.Valid(data) {
		return List{}, false, ErrNotUTF8
	}
	terms := make([]string, 0)
	for _, line := range splitLines(string(data)) {
		term := textnorm.PyLower(textnorm.PyStrip(line))
		if term == "" || strings.HasPrefix(term, "#") {
			continue
		}
		if lang == "he" {
			term = textnorm.ScanNormalizeHe(term)
		}
		terms = append(terms, term)
	}
	if len(terms) == 0 {
		return List{}, false, nil
	}
	return List{Lang: lang, Category: category, Terms: terms}, true, nil
}

// Scanner holds the English terms and Hebrew term set for an enabled filter.
type Scanner struct {
	english [][]rune
	hebrew  map[string]struct{}
}

// New copies the supported language lists; nil or empty lists turn scanning off.
func New(lists []List) *Scanner {
	scanner := &Scanner{hebrew: make(map[string]struct{})}
	for _, list := range lists {
		switch list.Lang {
		case "en":
			for _, term := range list.Terms {
				scanner.english = append(scanner.english, []rune(term))
			}
		case "he":
			for _, term := range list.Terms {
				scanner.hebrew[term] = struct{}{}
			}
		}
	}
	return scanner
}

// Rejects scans every enabled English and Hebrew term, regardless of text language.
func (s *Scanner) Rejects(text string) bool {
	if text == "" {
		return false
	}
	if len(s.english) > 0 {
		lowered := []rune(textnorm.PyLower(text))
		for _, term := range s.english {
			if matchEnglish(lowered, term) {
				return true
			}
		}
	}
	return len(s.hebrew) > 0 && scanHebrew(text, s.hebrew)
}

func matchEnglish(lowered, term []rune) bool {
	for start := 0; start+len(term) <= len(lowered); start++ {
		end := start + len(term)
		left := start > 0 && textnorm.IsWord(lowered[start-1])
		first := start < len(lowered) && textnorm.IsWord(lowered[start])
		last := end > 0 && textnorm.IsWord(lowered[end-1])
		right := end < len(lowered) && textnorm.IsWord(lowered[end])
		if left == first || last == right {
			continue
		}
		matched := true
		for i, r := range term {
			if lowered[start+i] != r {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func scanHebrew(text string, terms map[string]struct{}) bool {
	for _, token := range hebrewTokens(textnorm.ScanNormalizeHe(text)) {
		if _, ok := terms[token]; ok {
			return true
		}
		for _, reading := range stripPrefixes(token) {
			if _, ok := terms[reading]; ok {
				return true
			}
		}
	}
	return false
}

func hebrewTokens(normalized string) []string {
	return strings.FieldsFunc(normalized, func(r rune) bool {
		if textnorm.IsPySpace(r) {
			return true
		}
		switch r {
		case ',', '.', ';', ':', '!', '?', '"', '(', ')', '[', ']', '{', '}', '-', '\u05f3', '\u05f4', '\u2014', '\u05be':
			return true
		default:
			return false
		}
	})
}

func stripPrefixes(token string) []string {
	const prefixes = "\u05d5\u05d4\u05d1\u05db\u05dc\u05de\u05e9"
	rest := []rune(token)
	readings := make([]string, 0, 4)
	for depth := 0; depth < 4 && len(rest) > 2; depth++ {
		if !strings.ContainsRune(prefixes, rest[0]) {
			break
		}
		rest = rest[1:]
		readings = append(readings, string(rest))
	}
	return readings
}

func splitLines(s string) []string {
	lines := make([]string, 0)
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\r', '\v', '\f', '\u001c', '\u001d', '\u001e', '\u0085', '\u2028', '\u2029':
			lines = append(lines, s[start:i])
			i += size
			if r == '\r' && i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
		default:
			i += size
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}
