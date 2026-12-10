package textnorm

import "strings"

// Error is an immutable, comparable sentinel error.
type Error string

// Error returns the fixed sentinel message.
func (e Error) Error() string {
	return string(e)
}

// ErrLangCode indicates a code outside the supported language-code grammar.
const ErrLangCode = Error("textnorm: invalid language code")

// Fold selects the profile's case normalization.
type Fold uint8

const (
	FoldNone    Fold = 0
	FoldPyLower Fold = 1
)

// Proclitics describes optional single-rune prefixes before a locked term.
type Proclitics struct {
	Letters     string
	MaxDepth    int
	MinFirstRun int
	Letter      func(rune) bool
}

// Profile describes the matching behavior for an exact language code.
type Profile struct {
	Code       string
	Fold       Fold
	Proclitics Proclitics
}

// HasProclitics reports whether this profile allows prefixes.
func (p Profile) HasProclitics() bool {
	return p.Proclitics.MaxDepth > 0
}

// Lookup returns the exact registered profile, or the generic profile.
func Lookup(code string) Profile {
	switch code {
	case "he":
		return Profile{
			Code: "he",
			Fold: FoldNone,
			Proclitics: Proclitics{
				Letters:     "\u05D5\u05D4\u05D1\u05DB\u05DC\u05DE\u05E9",
				MaxDepth:    4,
				MinFirstRun: 2,
				Letter:      IsHebrewLetter,
			},
		}
	case "en":
		return Profile{Code: "en", Fold: FoldPyLower}
	default:
		return Profile{}
	}
}

// FoldKey folds a duplicate key only for profiles opting into Python lower.
func FoldKey(lang, s string) string {
	if Lookup(lang).Fold == FoldPyLower {
		return PyLower(s)
	}
	return s
}

// CanonLang validates a language code and returns its ASCII lowercase form.
func CanonLang(code string) (string, error) {
	if len(code) < 2 || len(code) > 35 {
		return "", ErrLangCode
	}
	for i, subtag := range strings.Split(code, "-") {
		if len(subtag) == 0 || len(subtag) > 8 || i == 0 && len(subtag) < 2 {
			return "", ErrLangCode
		}
		for j := 0; j < len(subtag); j++ {
			c := subtag[j]
			if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || i > 0 && c >= '0' && c <= '9' {
				continue
			}
			return "", ErrLangCode
		}
	}
	return strings.ToLower(code), nil
}
