package pyjson

import (
	"testing"

	"github.com/roeybar/mordecai/mcp-go/vectors"
)

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	for _, c := range vectors.Load(t, "../../vectors/testdata/reference", "py_json") {
		t.Run(c.ID, func(t *testing.T) {
			t.Parallel()
			var in struct {
				Value any `json:"value"`
			}
			value := useNumbers(t, c.Args).(map[string]any)
			in.Value = value["value"]
			var want struct {
				OK string `json:"ok"`
			}
			decode(t, c.Expected, &want)
			got, err := Canonical(in.Value)
			if err != nil || string(got) != want.OK {
				t.Fatalf("py_json %s differs: %v", c.ID, err)
			}
		})
	}
}
