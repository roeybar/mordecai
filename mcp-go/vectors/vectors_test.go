package vectors

import (
	"reflect"
	"testing"
)

func TestManifest(t *testing.T) {
	t.Parallel()
	root := "testdata/reference"
	m, err := readManifest(root)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	owners := Owners()
	for kind := range m.Counts {
		kinds[kind] = owners[kind]
	}
	if !reflect.DeepEqual(kinds, owners) {
		t.Fatal("manifest kinds differ from Owners")
	}
	toolCount := m.Counts["tool_make"] + m.Counts["tool_prepare"] + m.Counts["tool_check"] + m.Counts["tool_repair"]
	if m.Counts["adapter"] != toolCount {
		t.Fatal("adapter count differs from tool count")
	}
	for kind := range owners {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			Load(t, root, kind)
		})
	}
}

func TestScanLoneSurrogate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		raw  string
		bad  bool
	}{
		{"pair", `"\ud83d\ude00"`, false},
		{"escaped", `"\\ud800"`, false},
		{"high", `"\ud800"`, true},
		{"low", `"\udc00"`, true},
		{"broken", `"\ud83dx"`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := scanLoneSurrogate([]byte(c.raw)); (got != nil) != c.bad {
				t.Fatalf("error=%v, want bad=%v", got, c.bad)
			}
		})
	}
}
