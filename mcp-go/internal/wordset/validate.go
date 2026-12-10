package wordset

import (
	"unicode"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// Normalize strips Python whitespace and applies NFC.
func Normalize(s string) string { return textnorm.NFC(textnorm.PyStrip(s)) }

// ValidateString checks rune length, blankness and controls in that order.
func ValidateString(s string, limit int, allowEmpty bool) error {
	if utf8.RuneCountInString(s) > limit {
		return ErrLength
	}
	if !allowEmpty && textnorm.IsBlank(s) {
		return ErrBlank
	}
	if !utf8.ValidString(s) {
		return ErrControl
	}
	for _, r := range s {
		if unicode.In(r, unicode.Cc, unicode.Cf) {
			return ErrControl
		}
	}
	return nil
}
