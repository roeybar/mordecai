package textnorm

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizationInputsUnchanged(t *testing.T) {
	t.Parallel()
	input := []rune{'a', '\u0301', '\u0323'}
	before := append([]rune{}, input...)
	ordered := canonicalReorder(input)
	if !reflect.DeepEqual(input, before) || string(ordered) != "a\u0323\u0301" {
		t.Fatalf("reorder: input=%U output=%U", input, ordered)
	}
	orderedBefore := append([]rune{}, ordered...)
	if got := exactCompose(ordered); got != "\u1EA1\u0301" {
		t.Fatalf("compose=%q", got)
	}
	if !reflect.DeepEqual(ordered, orderedBefore) {
		t.Fatal("exactCompose changed its input")
	}
	ordered[0] = 'z'
	if !reflect.DeepEqual(input, before) {
		t.Fatal("canonicalReorder returned caller storage")
	}
}

func TestNFCOverflow(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "NFC") {
		if !strings.HasPrefix(c.Name, "overflow-") {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in, want string
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			if got := NFC(in); got != want || strings.Contains(got, cgj) {
				t.Fatalf("NFC overflow=%q, want %q without CGJ", got, want)
			}
		})
	}
}

func TestNFKDOverflow(t *testing.T) {
	t.Parallel()
	in := "a" + strings.Repeat("\u0301", 31)
	if got := NFKD(in); got != in || strings.Contains(got, cgj) {
		t.Fatalf("NFKD overflow=%q", got)
	}
}
