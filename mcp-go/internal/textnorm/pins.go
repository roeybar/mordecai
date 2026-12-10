// Package textnorm implements the Python-compatible Unicode operations of the reference: strip, lower, NFC, NFKD, word characters and unpointing (docs/EXPOSITION.md sections 1.4, 4.4-4.6 and 7.2; "Differences seen but not decided" 2-5 and 12).
package textnorm

import (
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// UnicodeVersion is the Unicode database version required by the contracts.
const UnicodeVersion = "15.0.0"

// Versions reports the Unicode versions of Go and the normalization tables.
func Versions() (goUnicode, normTables string) {
	return unicode.Version, norm.Version
}
