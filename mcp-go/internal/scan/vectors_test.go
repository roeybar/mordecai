package scan

import (
	"reflect"
	"strings"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	root := "../../vectors/testdata/reference"
	for _, kind := range vectors.Owned(t, root, "internal/scan") {
		for _, c := range vectors.Load(t, root, kind) {
			t.Run(kind+"/"+c.ID, func(t *testing.T) {
				t.Parallel()
				switch kind {
				case "scan_list":
					var in struct {
						Lang, Category string
						Lines          []string
					}
					var want struct {
						OK []string `json:"ok"`
					}
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					got, ok, err := ParseList(in.Lang+"."+in.Category+".txt", []byte(strings.Join(in.Lines, "\n")+"\n"))
					if err != nil || ok != (len(want.OK) > 0) {
						t.Fatalf("scan_list %s differs: %v", c.ID, err)
					}
					if ok {
						if got.Lang != in.Lang || got.Category != in.Category || !reflect.DeepEqual(got.Terms, want.OK) {
							t.Fatalf("scan_list %s list differs", c.ID)
						}
					} else if got.Lang != "" || got.Category != "" || got.Terms != nil {
						t.Fatalf("scan_list %s skip must return a zero List", c.ID)
					}
				case "scan_en", "scan_he":
					var in struct {
						Terms []string `json:"terms"`
						Text  string   `json:"text"`
					}
					var want struct {
						OK *string `json:"ok"`
					}
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					lang := "en"
					if kind == "scan_he" {
						lang = "he"
					}
					got := New([]List{{Lang: lang, Category: "synthetic", Terms: in.Terms}}).Rejects(in.Text)
					if got != (want.OK != nil) {
						t.Fatalf("%s %s differs", kind, c.ID)
					}
				case "scan_check":
					var in struct {
						Lists []struct {
							Lang, Category string
							Lines          []string
						} `json:"lists"`
						Text string `json:"text"`
					}
					var want struct {
						OK bool `json:"ok"`
					}
					decode(t, c.Args, &in)
					decode(t, c.Expected, &want)
					lists := make([]List, 0, len(in.Lists))
					for _, input := range in.Lists {
						list, ok, err := ParseList(input.Lang+"."+input.Category+".txt", []byte(strings.Join(input.Lines, "\n")+"\n"))
						if err != nil {
							t.Fatal(err)
						}
						if ok {
							lists = append(lists, list)
						}
					}
					if New(lists).Rejects(in.Text) != want.OK {
						t.Fatalf("scan_check %s differs", c.ID)
					}
				default:
					t.Fatalf("unknown reference kind %q", kind)
				}
			})
		}
	}
}
