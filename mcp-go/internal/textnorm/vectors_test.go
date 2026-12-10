package textnorm

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func TestReferenceSweeps(t *testing.T) {
	t.Parallel()
	for _, c := range vectors.Load(t, "../../vectors/testdata/reference", "sweep_text") {
		t.Run(c.ID, func(t *testing.T) {
			t.Parallel()
			var in struct {
				Fn    string `json:"fn"`
				Chunk int    `json:"chunk"`
			}
			var want struct {
				OK []string `json:"ok"`
			}
			decode(t, c.Args, &in)
			decode(t, c.Expected, &want)
			if in.Chunk != 4096 || len(want.OK) != 272 {
				t.Fatalf("sweep_text %s: invalid chunk size or digest count", c.ID)
			}
			var stringFn func(string) string
			var runeFn func(rune) bool
			switch in.Fn {
			case "nfc":
				stringFn = NFC
			case "nfkd":
				stringFn = NFKD
			case "lower":
				stringFn = PyLower
			case "word":
				runeFn = IsWord
			case "space":
				runeFn = IsPySpace
			case "scan_he":
				stringFn = ScanNormalizeHe
			case "unpoint":
				stringFn = Unpoint
			case "hebrew_letter":
				runeFn = IsHebrewLetter
			case "nfc_acute":
				stringFn = func(s string) string { return NFC(s + "\u0301") }
			case "nfc_hebrew":
				stringFn = func(s string) string { return NFC("\u05d1" + s + "\u05bc") }
			default:
				t.Fatalf("sweep_text %s: unknown function %q", c.ID, in.Fn)
			}
			for lo := 0; lo < 0x110000; lo += in.Chunk {
				hi := min(lo+in.Chunk, 0x110000)
				digest := sha256.New()
				for r := rune(lo); r < rune(hi); r++ {
					if r >= 0xd800 && r <= 0xdfff {
						continue
					}
					if runeFn != nil {
						value := byte('0')
						if runeFn(r) {
							value = '1'
						}
						digest.Write([]byte{value})
					} else {
						data := []byte(stringFn(string(r)))
						var length [4]byte
						binary.BigEndian.PutUint32(length[:], uint32(len(data)))
						digest.Write(length[:])
						digest.Write(data)
					}
				}
				if got := hex.EncodeToString(digest.Sum(nil)); got != want.OK[lo/in.Chunk] {
					t.Errorf("sweep %s chunk %06X-%06X differs (case %s)", in.Fn, lo, hi-1, c.ID)
				}
			}
		})
	}
}

func TestReferenceSequences(t *testing.T) {
	t.Parallel()
	for _, c := range vectors.Load(t, "../../vectors/testdata/reference", "nfc_sequence") {
		t.Run(c.ID, func(t *testing.T) {
			t.Parallel()
			var in struct {
				Text string `json:"text"`
			}
			var want struct {
				OK struct {
					NFC  string `json:"nfc"`
					NFKD string `json:"nfkd"`
				} `json:"ok"`
			}
			decode(t, c.Args, &in)
			decode(t, c.Expected, &want)
			if NFC(in.Text) != want.OK.NFC {
				t.Errorf("nfc_sequence %s NFC differs", c.ID)
			}
			if NFKD(in.Text) != want.OK.NFKD {
				t.Errorf("nfc_sequence %s NFKD differs", c.ID)
			}
		})
	}
}
