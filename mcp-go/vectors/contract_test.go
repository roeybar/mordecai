package vectors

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
	var sentinel Error
	switch *want {
	case "sentinel:vectors.ErrManifest":
		sentinel = ErrManifest
	case "sentinel:vectors.ErrRecord":
		sentinel = ErrRecord
	case "sentinel:vectors.ErrCount":
		sentinel = ErrCount
	default:
		t.Fatalf("unknown error identity: %s", *want)
	}
	if !errors.Is(got, sentinel) {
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

type treeInput struct {
	Kind  string            `json:"kind"`
	ID    string            `json:"id"`
	Owner string            `json:"owner"`
	Files map[string]string `json:"files"`
	Large map[string]int    `json:"large"`
}

func tree(t *testing.T, in treeInput) string {
	t.Helper()
	root := t.TempDir()
	write := func(name string, data []byte) {
		if filepath.IsAbs(name) || strings.Contains(name, "..") {
			t.Fatalf("unsafe fixture path %q", name)
		}
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range in.Files {
		write(name, []byte(data))
	}
	for name, size := range in.Large {
		write(name, bytes.Repeat([]byte{'x'}, size))
	}
	return root
}

func TestOwners(t *testing.T) {
	t.Parallel()
	contract(t, "Owners", func(in struct{}, invalid []byte) (map[string]string, error) {
		return Owners(), nil
	})
}

func TestRead(t *testing.T) {
	t.Parallel()
	contract(t, "Read", func(in treeInput, invalid []byte) ([]Case, error) {
		return Read(tree(t, in), in.Kind)
	})
}

func TestReadAdapter(t *testing.T) {
	t.Parallel()
	contract(t, "ReadAdapter", func(in treeInput, invalid []byte) (bool, error) {
		return ReadAdapter(tree(t, in), in.ID)
	})
}

func TestLoad(t *testing.T) {
	t.Parallel()
	contract(t, "Load", func(in treeInput, invalid []byte) ([]Case, error) {
		return Load(t, tree(t, in), in.Kind), nil
	})
}

func TestOwned(t *testing.T) {
	t.Parallel()
	contract(t, "Owned", func(in treeInput, invalid []byte) ([]string, error) {
		return Owned(t, tree(t, in), in.Owner), nil
	})
}

func TestAdapter(t *testing.T) {
	t.Parallel()
	contract(t, "Adapter", func(in treeInput, invalid []byte) (bool, error) {
		return Adapter(t, tree(t, in), in.ID), nil
	})
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestRulesASCII(t *testing.T) {
	t.Parallel()
	contract(t, "RulesASCII", func(in string, invalid []byte) (string, error) {
		return RulesASCII(in), nil
	})
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{
		"Owners": true, "Read": true, "ReadAdapter": true, "Load": true,
		"Owned": true, "Adapter": true, "Error": true, "RulesASCII": true,
	}
	checkOrphans(t, consumers)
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
		// testdata/reference holds the Python-generated vectors, which TestManifest consumes.
		if !entry.IsDir() || entry.Name() != "reference" && !consumers[entry.Name()] {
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
