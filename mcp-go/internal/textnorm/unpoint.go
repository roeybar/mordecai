package textnorm

import (
	"strings"
	"unicode"
)

// Unpoint applies NFC and removes Hebrew nonspacing marks in U+0591-U+05C7.
func Unpoint(s string) string {
	var out strings.Builder
	for _, r := range NFC(s) {
		if r >= 0x0591 && r <= 0x05C7 && unicode.Is(unicode.Mn, r) {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// ScanNormalizeHe applies NFKD and the scanner's explicit Hebrew mark filter.
func ScanNormalizeHe(s string) string {
	var out strings.Builder
	for _, r := range NFKD(s) {
		if r >= 0x0591 && r <= 0x05BD || r == 0x05BF ||
			r >= 0x05C1 && r <= 0x05C2 || r >= 0x05C4 && r <= 0x05C5 || r == 0x05C7 {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}
