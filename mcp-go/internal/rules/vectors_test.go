package rules

import (
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	for _, c := range vectors.Load(t, "../../vectors/testdata/reference", "rules_text") {
		t.Run(c.ID, func(t *testing.T) {
			t.Parallel()
			var in struct {
				Direction    string `json:"direction"`
				OutputNiqqud bool   `json:"output_niqqud"`
			}
			var want struct {
				OK     *string `json:"ok"`
				Raises string  `json:"raises"`
			}
			decode(t, c.Args, &in)
			decode(t, c.Expected, &want)
			request, err := lockmatch.ParseLegacy(in.Direction)
			if err != nil || request.Auto {
				if want.Raises != "invalid direction" || want.OK != nil {
					t.Fatalf("rules_text %s: unexpected direction rejection", c.ID)
				}
				return
			}
			got, err := Text(request.Dir, in.OutputNiqqud)
			if err != nil {
				if want.Raises == "" || err.Error() != want.Raises || got != "" {
					t.Fatalf("rules_text %s: error differs: %v", c.ID, err)
				}
				return
			}
			if want.Raises != "" || want.OK == nil || got != vectors.RulesASCII(*want.OK) {
				t.Fatalf("rules_text %s: output differs", c.ID)
			}
		})
	}
}
