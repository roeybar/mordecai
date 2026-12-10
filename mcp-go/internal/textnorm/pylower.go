package textnorm

import (
	"strings"
	"unicode"
)

// PyLower implements Python str.lower, including dotted I and final sigma.
func PyLower(s string) string {
	rs := []rune(s)
	var out strings.Builder
	out.Grow(len(s))
	for i, r := range rs {
		switch r {
		case 0x0130:
			out.WriteString("i\u0307")
		case 0x03A3:
			out.WriteRune(finalSigma(rs, i))
		default:
			out.WriteRune(unicode.ToLower(r))
		}
	}
	return out.String()
}

func finalSigma(rs []rune, i int) rune {
	j := i - 1
	for j >= 0 && isCaseIgnorable(rs[j]) {
		j--
	}
	final := j >= 0 && isCased(rs[j])
	if final {
		j = i + 1
		for j < len(rs) && isCaseIgnorable(rs[j]) {
			j++
		}
		final = j == len(rs) || !isCased(rs[j])
	}
	if final {
		return 0x03C2
	}
	return 0x03C3
}
