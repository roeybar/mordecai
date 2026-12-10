package main

import (
	"bytes"
	"encoding/json"
	"fmt"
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

type treeInput struct {
	Rule   string            `json:"rule"`
	Landed string            `json:"landed"`
	Files  map[string]string `json:"files"`
	Large  map[string]int    `json:"large"`
}

func decode(t *testing.T, data []byte, target any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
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

func checkError(t *testing.T, err error, want *string) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if err == nil || "type:"+strings.TrimPrefix(fmt.Sprintf("%T", err), "*") != *want {
		t.Fatalf("error=%v (%T), want %s", err, err, *want)
	}
}

func tree(t *testing.T, in treeInput) string {
	t.Helper()
	root := t.TempDir()
	write := func(name, data string) {
		if filepath.IsAbs(name) || strings.Contains(name, "..") {
			t.Fatalf("unsafe fixture path %q", name)
		}
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range in.Files {
		write(name, data)
	}
	for name, size := range in.Large {
		write(name, strings.Repeat("x", size))
	}
	return root
}

func TestCheck(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Check") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in treeInput
			var want []string
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			got, err := Check(in.Rule, tree(t, in), in.Landed)
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestGoFiles(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "GoFiles") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in treeInput
			var want []string
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			got, err := GoFiles(tree(t, in))
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestParsePins(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "ParsePins") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in string
			var want map[string]string
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			got, err := ParsePins(in)
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestSummarize(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Summarize") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in SummaryInput
			var want Summary
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			before := in
			got, err := Summarize(in)
			checkError(t, err, c.Err)
			if in != before {
				t.Fatal("input changed")
			}
			if got != want || len(got.Text) > 4096 {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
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
	consumers := map[string]bool{"Check": true, "GoFiles": true, "ParsePins": true, "Summarize": true}
	if !reflect.DeepEqual(exported, consumers) {
		t.Fatalf("exported functions differ from case consumers: %v", exported)
	}
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !consumers[entry.Name()] {
			t.Fatalf("orphan testdata: %s", entry.Name())
		}
	}
	for function := range consumers {
		loaded := cases(t, function)
		all := []string{}
		err := filepath.WalkDir(filepath.Join("testdata", function), func(name string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				all = append(all, name)
			}
			return err
		})
		if err != nil || len(all) != len(loaded) {
			t.Fatalf("unconsumed fixtures for %s: %v", function, err)
		}
	}
}
