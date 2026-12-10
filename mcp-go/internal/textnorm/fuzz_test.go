package textnorm

import (
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

func assertNormalization(t *testing.T, s string) {
	t.Helper()
	nfc := NFC(s)
	nfkd := NFKD(s)
	if !utf8.ValidString(s) {
		return
	}
	exactNFC := exactCompose(exactDecompose(s, norm.NFD))
	if exactNFC != nfc {
		t.Fatalf("NFC differential input=%q exact=%q public=%q", s, exactNFC, nfc)
	}
	exactNFKD := string(exactDecompose(s, norm.NFKD))
	if exactNFKD != nfkd {
		t.Fatalf("NFKD differential input=%q exact=%q public=%q", s, exactNFKD, nfkd)
	}
	backward := hasBackwardCombiningStarter(s)
	standard := norm.NFC.String(s)
	if strings.Count(standard, cgj) == strings.Count(s, cgj) && !backward && exactNFC != standard {
		t.Fatalf("NFC differential input=%q exact=%q public=%q norm=%q", s, exactNFC, nfc, standard)
	}
	standard = norm.NFKD.String(s)
	if strings.Count(standard, cgj) == strings.Count(s, cgj) && !backward && exactNFKD != standard {
		t.Fatalf("NFKD differential input=%q exact=%q public=%q norm=%q", s, exactNFKD, nfkd, standard)
	}
	if NFC(nfc) != nfc {
		t.Fatalf("NFC is not idempotent for %q", s)
	}
}

func FuzzNFCDifferential(f *testing.F) {
	f.Fuzz(func(t *testing.T, s string) {
		assertNormalization(t, s)
	})
}

func FuzzPyLower(f *testing.F) {
	f.Fuzz(func(t *testing.T, s string) {
		got := PyLower(s)
		if utf8.ValidString(s) && !utf8.ValidString(got) {
			t.Fatalf("lower produced invalid UTF-8 for %q", s)
		}
	})
}

func TestFuzzCorpora(t *testing.T) {
	t.Parallel()
	checkFuzzCorpora(t, []string{"FuzzNFCDifferential", "FuzzPyLower"})
}
