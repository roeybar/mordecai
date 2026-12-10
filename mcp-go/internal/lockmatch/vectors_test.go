package lockmatch

import (
	"reflect"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	root := "../../vectors/testdata/reference"
	for _, kind := range vectors.Owned(t, root, "internal/lockmatch") {
		for _, c := range vectors.Load(t, root, kind) {
			t.Run(kind+"/"+c.ID, func(t *testing.T) {
				t.Parallel()
				switch kind {
				case "contains_lock":
					var in struct {
						Text     string `json:"text"`
						Term     string `json:"term"`
						Language string `json:"language"`
					}
					var want struct {
						OK bool `json:"ok"`
					}
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					if ContainsLock(in.Text, in.Term, in.Language) != want.OK {
						t.Fatalf("contains_lock %s differs", c.ID)
					}
				case "detect_direction":
					var in struct {
						Text string `json:"text"`
					}
					var want struct {
						OK string `json:"ok"`
					}
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					got, ok := DetectHeEn(in.Text).LegacyName()
					if !ok || got != want.OK {
						t.Fatalf("detect_direction %s differs", c.ID)
					}
				case "check_locks":
					var in struct {
						Source      string      `json:"source"`
						Translation string      `json:"translation"`
						Pairs       [][2]string `json:"pairs"`
						Direction   string      `json:"direction"`
					}
					type outcome struct {
						OK     []Entry `json:"ok"`
						Raises string  `json:"raises"`
					}
					var want outcome
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					var got outcome
					req, err := ParseLegacy(in.Direction)
					if err != nil || req.Auto {
						got.Raises = "invalid direction"
					} else {
						pairs := make([]Pair, len(in.Pairs))
						for i, p := range in.Pairs {
							pairs[i] = Pair{A: p[0], B: p[1]}
						}
						locks, err := Orient([2]string{"en", "he"}, pairs, req.Dir)
						if err != nil {
							t.Fatalf("check_locks %s Orient: %v", c.ID, err)
						}
						result, err := Check(in.Source, in.Translation, locks)
						if err != nil {
							t.Fatalf("check_locks %s Check: %v", c.ID, err)
						}
						got.OK = result.Entries
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("check_locks %s differs", c.ID)
					}
				default:
					t.Fatalf("unknown reference kind %q (case %s)", kind, c.ID)
				}
			})
		}
	}
}
