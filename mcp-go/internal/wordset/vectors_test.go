package wordset

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func compareReference(t *testing.T, c vectors.Case, value any, err error) {
	t.Helper()
	var want struct {
		OK     json.RawMessage `json:"ok"`
		Raises string          `json:"raises"`
	}
	decode(t, c.Expected, &want)
	if err != nil {
		if want.Raises == "" || err.Error() != want.Raises {
			t.Fatalf("%s %s error differs: %v", c.Kind, c.ID, err)
		}
		return
	}
	if want.Raises != "" {
		t.Fatalf("%s %s did not return the reference error", c.Kind, c.ID)
	}
	var expected any
	decode(t, want.OK, &expected)
	data, marshalErr := json.Marshal(value)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	var got any
	decode(t, data, &got)
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("%s %s output differs", c.Kind, c.ID)
	}
}

func referenceControls(t *testing.T, c vectors.Case) {
	t.Helper()
	var in struct {
		Fn    string `json:"fn"`
		Chunk int    `json:"chunk"`
	}
	var want struct {
		OK []string `json:"ok"`
	}
	decode(t, c.Args, &in)
	decode(t, c.Expected, &want)
	if in.Fn != "control" || in.Chunk != 4096 || len(want.OK) != 272 {
		t.Fatalf("sweep_control %s: invalid sweep description", c.ID)
	}
	for lo := 0; lo < 0x110000; lo += in.Chunk {
		hi := min(lo+in.Chunk, 0x110000)
		digest := sha256.New()
		for r := rune(lo); r < rune(hi); r++ {
			if r >= 0xd800 && r <= 0xdfff {
				continue
			}
			value := byte('0')
			err := ValidateString(string(r), 1, true)
			if errors.Is(err, ErrControl) {
				value = '1'
			} else if err != nil {
				t.Fatalf("sweep_control %s U+%06X unexpected error: %v", c.ID, r, err)
			}
			digest.Write([]byte{value})
		}
		if hex.EncodeToString(digest.Sum(nil)) != want.OK[lo/in.Chunk] {
			t.Errorf("sweep_control %s chunk %06X-%06X differs", c.ID, lo, hi-1)
		}
	}
}

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	root := "../../vectors/testdata/reference"
	for _, kind := range vectors.Owned(t, root, "internal/wordset") {
		for _, c := range vectors.Load(t, root, kind) {
			t.Run(kind+"/"+c.ID, func(t *testing.T) {
				t.Parallel()
				switch kind {
				case "normalize":
					var in struct {
						Value string `json:"value"`
					}
					decode(t, c.Args, &in)
					compareReference(t, c, Normalize(in.Value), nil)
				case "validate_string":
					var in struct {
						Value      string `json:"value"`
						Limit      int    `json:"limit"`
						AllowEmpty bool   `json:"allow_empty"`
					}
					decode(t, c.Args, &in)
					compareReference(t, c, nil, ValidateString(in.Value, in.Limit, in.AllowEmpty))
				case "normalized_pairs", "prompt_block":
					var in struct {
						Pairs     [][2]string `json:"pairs"`
						Direction string      `json:"direction,omitempty"`
					}
					decode(t, c.Args, &in)
					pairs := make([]lockmatch.Pair, len(in.Pairs))
					for i, p := range in.Pairs {
						pairs[i] = lockmatch.Pair{A: p[0], B: p[1]}
					}
					langs := [2]string{"en", "he"}
					if kind == "normalized_pairs" {
						got, err := NormalizedPairs(langs, pairs)
						var output [][2]string
						if got != nil {
							output = make([][2]string, len(got))
							for i, p := range got {
								output[i] = [2]string{p.A, p.B}
							}
						}
						compareReference(t, c, output, err)
					} else {
						dir, err := ParseDirection(in.Direction, langs)
						if err != nil {
							var want struct {
								OK     json.RawMessage `json:"ok"`
								Raises string          `json:"raises"`
							}
							decode(t, c.Expected, &want)
							if want.Raises != "invalid direction" {
								t.Fatalf("prompt_block %s direction unexpectedly rejected", c.ID)
							}
							return
						}
						got, err := PromptBlock(Wordset{Languages: langs, Pairs: pairs}, dir)
						compareReference(t, c, got, err)
					}
				case "sweep_control":
					referenceControls(t, c)
				default:
					t.Fatalf("unknown reference kind %q (case %s)", kind, c.ID)
				}
			})
		}
	}
}
