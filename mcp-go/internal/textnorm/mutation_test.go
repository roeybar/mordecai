package textnorm

import (
	"testing"
)

// Cases that close gaps found by a mutation pass on 2026-12-02. Expected values for NFC, NFKD, Unpoint, ScanNormalizeHe and PyLower are Python 3.12.13 (unicodedata 15.0.0) outputs.

func TestNFCExactPathOrdering(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		fn   func(string) string
		in   string
		want string
	}{
		{"nfc", NFC, "\u0301\u0323\u0dcf", "\u0323\u0301\u0dcf"},
		{"nfkd", NFKD, "\u0301\u0323\u0dcf", "\u0323\u0301\u0dcf"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := c.fn(c.in); got != c.want {
				t.Fatalf("got %+q, want %+q", got, c.want)
			}
		})
	}
}

func TestNFCExactPathBlocking(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"equal-class-blocks", "a\u0305\u0301\u0dcf", "a\u0305\u0301\u0dcf"},
		{"class-1-does-not-block", "a\u0334\u0301\u0dcf", "\u00e1\u0334\u0dcf"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := NFC(c.in); got != c.want {
				t.Fatalf("got %+q, want %+q", got, c.want)
			}
		})
	}
}

func TestUnpointRangeEnds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"range-ends", "\u05d0\u0591\u05d1\u05c7", "\u05d0\u05d1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := Unpoint(c.in); got != c.want {
				t.Fatalf("got %+q, want %+q", got, c.want)
			}
		})
	}
}

func TestScanNormalizeHeMarkSet(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		r       rune
		removed bool
	}{
		{"U+0591-removed", '\u0591', true},
		{"U+05BD-removed", '\u05bd', true},
		{"U+05BF-removed", '\u05bf', true},
		{"U+05C1-removed", '\u05c1', true},
		{"U+05C2-removed", '\u05c2', true},
		{"U+05C4-removed", '\u05c4', true},
		{"U+05C5-removed", '\u05c5', true},
		{"U+05C7-removed", '\u05c7', true},
		{"U+0590-kept", '\u0590', false},
		{"U+05BE-kept", '\u05be', false},
		{"U+05C0-kept", '\u05c0', false},
		{"U+05C3-kept", '\u05c3', false},
		{"U+05C6-kept", '\u05c6', false},
		{"U+05C8-kept", '\u05c8', false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			in := "\u05d0" + string(c.r)
			want := in
			if c.removed {
				want = "\u05d0"
			}
			if got := ScanNormalizeHe(in); got != want {
				t.Fatalf("got %+q, want %+q", got, want)
			}
		})
	}
}

func TestPyLowerFinalSigma(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"final", "\u0391\u03a3", "\u03b1\u03c2"},
		{"final-after-apostrophe", "\u0391'\u03a3", "\u03b1'\u03c2"},
		{"medial", "\u0391\u03a3\u0391", "\u03b1\u03c3\u03b1"},
		{"modifier-letter-then-sigma", "\u02b0\u03a3", "\u02b0\u03c3"},
		{"apostrophe-only-then-sigma", "'\u03a3", "'\u03c3"},
		{"modifier-letter-then-final", "\u02b0\u0391\u03a3", "\u02b0\u03b1\u03c2"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := PyLower(c.in); got != c.want {
				t.Fatalf("got %+q, want %+q", got, c.want)
			}
		})
	}
}

func TestCanonLangEdges(t *testing.T) {
	t.Parallel()
	accepted := []struct {
		in   string
		want string
	}{
		{"AB", "ab"},
		{"yz", "yz"},
		{"en-0", "en-0"},
		{"en-x", "en-x"},
		{"ZZ-Z9", "zz-z9"},
	}
	for _, c := range accepted {
		t.Run("accept-"+c.in, func(t *testing.T) {
			t.Parallel()
			got, err := CanonLang(c.in)
			if err != nil || got != c.want {
				t.Fatalf("got %q, %v; want %q, nil", got, err, c.want)
			}
		})
	}
	for _, in := range []string{"e-gb", "a", "e1", "en-", "-en", "1e", "en-_b"} {
		t.Run("reject-"+in, func(t *testing.T) {
			t.Parallel()
			if got, err := CanonLang(in); err == nil {
				t.Fatalf("got %q, nil; want error", got)
			}
		})
	}
}
