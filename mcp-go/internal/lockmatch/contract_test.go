package lockmatch

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type contractCase struct {
	Schema string          `json:"schema"`
	Name   string          `json:"name"`
	In     json.RawMessage `json:"in"`
	Want   json.RawMessage `json:"want"`
	Err    *string         `json:"err"`
	InB64  string          `json:"in_b64,omitempty"`
}

func decode(t *testing.T, data []byte, target any) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing JSON: %v", err)
	}
}

func cases(t *testing.T, function string) []contractCase {
	t.Helper()
	names, err := filepath.Glob(filepath.Join("testdata", function, "*.json"))
	if err != nil || len(names) == 0 {
		t.Fatalf("empty case set for %s: %v", function, err)
	}
	result := []contractCase{}
	seen := map[string]bool{}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var c contractCase
		decode(t, data, &c)
		if c.Schema != "mordecai-case/1" || c.Name == "" || seen[c.Name] || len(c.In) == 0 || len(c.Want) == 0 || !bytes.Contains(data, []byte(`"err"`)) {
			t.Fatalf("invalid or duplicate case: %s", name)
		}
		seen[c.Name] = true
		result = append(result, c)
	}
	return result
}

func checkError(t *testing.T, got error, want *string) {
	t.Helper()
	if want == nil {
		if got != nil {
			t.Fatal(got)
		}
		return
	}
	sentinels := map[string]error{
		"sentinel:lockmatch.ErrInvalidText":       ErrInvalidText,
		"sentinel:lockmatch.ErrDirectionName":     ErrDirectionName,
		"sentinel:lockmatch.ErrDirectionRequired": ErrDirectionRequired,
		"sentinel:lockmatch.ErrDirectionMismatch": ErrDirectionMismatch,
		"sentinel:lockmatch.ErrSameLanguage":      ErrSameLanguage,
	}
	expected, ok := sentinels[*want]
	if !ok || !errors.Is(got, expected) {
		t.Fatalf("error=%v, want %s", got, *want)
	}
}

func contract[I, W any](t *testing.T, function string, call func(I, []byte) (W, error)) {
	t.Helper()
	for _, c := range cases(t, function) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in I
			var want W
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			invalid, err := base64.StdEncoding.DecodeString(c.InB64)
			if err != nil {
				t.Fatal(err)
			}
			got, err := call(in, invalid)
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func checkOrphans(t *testing.T, consumers map[string]bool) {
	t.Helper()
	exported := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.IsExported() {
				exported[fn.Name.Name] = true
			}
		}
	}
	if !reflect.DeepEqual(exported, consumers) {
		t.Fatalf("exported functions differ from case consumers: %v", exported)
	}
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() != "fuzz" && !consumers[entry.Name()] {
			t.Fatalf("orphan testdata: %s", entry.Name())
		}
	}
	for function := range consumers {
		loaded := cases(t, function)
		count := 0
		err := filepath.WalkDir(filepath.Join("testdata", function), func(name string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				count++
			}
			return err
		})
		if err != nil || count != len(loaded) {
			t.Fatalf("unconsumed fixtures for %s: %v", function, err)
		}
	}
}

func checkFuzzCorpora(t *testing.T, targets []string) {
	t.Helper()
	allowed := map[string]bool{}
	for _, target := range targets {
		allowed[target] = true
	}
	entries, err := os.ReadDir(filepath.Join("testdata", "fuzz"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(allowed) {
		t.Fatal("fuzz corpus target set differs")
	}
	for _, entry := range entries {
		if !entry.IsDir() || !allowed[entry.Name()] {
			t.Fatalf("unconsumed fuzz corpus: %s", entry.Name())
		}
		seeds, err := os.ReadDir(filepath.Join("testdata", "fuzz", entry.Name()))
		if err != nil || len(seeds) == 0 {
			t.Fatalf("empty fuzz corpus for %s: %v", entry.Name(), err)
		}
		for _, seed := range seeds {
			if !seed.Type().IsRegular() {
				t.Fatalf("unconsumed fuzz seed: %s/%s", entry.Name(), seed.Name())
			}
		}
	}
}
