// x/text v0.28.0 can compose across a class-zero character that combines
// backward: NFC("a\u0DCF\u0300") incorrectly becomes "\u00E0\u0DCF".
// Such inputs use the exact path to preserve Python's composition blocking.

package textnorm

import (
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const cgj = "\u034F"

// NFC implements Python NFC without inserting stream-safe grapheme joiners.
func NFC(s string) string {
	out := norm.NFC.String(s)
	if strings.Count(out, cgj) == strings.Count(s, cgj) &&
		!hasBackwardCombiningStarter(s) && !hasSupplementaryRune(s) {
		return out
	}
	return exactCompose(exactDecompose(s, norm.NFD))
}

// NFKD implements Python NFKD without inserting stream-safe grapheme joiners.
func NFKD(s string) string {
	out := norm.NFKD.String(s)
	if strings.Count(out, cgj) == strings.Count(s, cgj) && !hasBackwardCombiningStarter(s) {
		return out
	}
	return string(exactDecompose(s, norm.NFKD))
}

func hasBackwardCombiningStarter(s string) bool {
	for _, r := range s {
		p := norm.NFC.PropertiesString(string(r))
		if p.CCC() == 0 && !p.BoundaryBefore() {
			return true
		}
	}
	return false
}

func hasSupplementaryRune(s string) bool {
	for _, r := range s {
		if r >= 0x10000 {
			return true
		}
	}
	return false
}

func exactDecompose(s string, f norm.Form) []rune {
	rs := []rune{}
	for _, r := range s {
		rs = append(rs, []rune(f.String(string(r)))...)
	}
	return canonicalReorder(rs)
}

func canonicalReorder(rs []rune) []rune {
	out := append([]rune{}, rs...)
	for i := 1; i < len(out); i++ {
		k := ccc(out[i])
		if k == 0 {
			continue
		}
		for j := i; j > 0; j-- {
			previous := ccc(out[j-1])
			if previous == 0 || previous <= k {
				break
			}
			out[j-1], out[j] = out[j], out[j-1]
		}
	}
	return out
}

func ccc(r rune) uint8 {
	return norm.NFD.PropertiesString(string(r)).CCC()
}

func exactCompose(d []rune) string {
	input := append([]rune{}, d...)
	out := []rune{}
	starter := -1
	last := -1
	for _, c := range input {
		k := int(ccc(c))
		if starter >= 0 && (last == -1 || last > 0 && last < k) {
			if p, ok := composePair(out[starter], c); ok {
				out[starter] = p
				continue
			}
		}
		if k == 0 {
			starter = len(out)
			last = -1
		} else {
			last = k
		}
		out = append(out, c)
	}
	return string(out)
}

func composePair(a, b rune) (rune, bool) {
	pair := string([]rune{a, b})
	x := norm.NFC.String(pair)
	r, size := utf8.DecodeRuneInString(x)
	// Canonical equivalence rejects truncated supplementary look-alikes.
	if size == len(x) && norm.NFD.String(string(r)) == norm.NFD.String(pair) {
		return r, true
	}
	return 0, false
}
