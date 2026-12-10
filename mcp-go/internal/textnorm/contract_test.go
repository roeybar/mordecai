package textnorm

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
	if *want != "sentinel:textnorm.ErrLangCode" || !errors.Is(got, ErrLangCode) {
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

func TestIsWord(t *testing.T) {
	t.Parallel()
	contract(t, "IsWord", func(in rune, invalid []byte) (bool, error) {
		return IsWord(in), nil
	})
}

func TestIsPySpace(t *testing.T) {
	t.Parallel()
	contract(t, "IsPySpace", func(in rune, invalid []byte) (bool, error) {
		return IsPySpace(in), nil
	})
}

func TestIsHebrewLetter(t *testing.T) {
	t.Parallel()
	contract(t, "IsHebrewLetter", func(in rune, invalid []byte) (bool, error) {
		return IsHebrewLetter(in), nil
	})
}

func TestPyStrip(t *testing.T) {
	t.Parallel()
	contract(t, "PyStrip", func(in string, invalid []byte) (string, error) {
		return PyStrip(in), nil
	})
}

func TestIsBlank(t *testing.T) {
	t.Parallel()
	contract(t, "IsBlank", func(in string, invalid []byte) (bool, error) {
		return IsBlank(in), nil
	})
}

func TestPyLower(t *testing.T) {
	t.Parallel()
	contract(t, "PyLower", func(in string, invalid []byte) (string, error) {
		return PyLower(in), nil
	})
}

func TestNFC(t *testing.T) {
	t.Parallel()
	contract(t, "NFC", func(in string, invalid []byte) (string, error) {
		return NFC(in), nil
	})
}

func TestNFKD(t *testing.T) {
	t.Parallel()
	contract(t, "NFKD", func(in string, invalid []byte) (string, error) {
		return NFKD(in), nil
	})
}

func TestUnpoint(t *testing.T) {
	t.Parallel()
	contract(t, "Unpoint", func(in string, invalid []byte) (string, error) {
		return Unpoint(in), nil
	})
}

func TestScanNormalizeHe(t *testing.T) {
	t.Parallel()
	contract(t, "ScanNormalizeHe", func(in string, invalid []byte) (string, error) {
		return ScanNormalizeHe(in), nil
	})
}

type profileView struct {
	Code        string `json:"code"`
	Fold        Fold   `json:"fold"`
	Letters     string `json:"letters"`
	MaxDepth    int    `json:"max_depth"`
	MinFirstRun int    `json:"min_first_run"`
	HasLetter   bool   `json:"has_letter"`
}

func TestLookup(t *testing.T) {
	t.Parallel()
	contract(t, "Lookup", func(in string, invalid []byte) (profileView, error) {
		p := Lookup(in)
		if p.Proclitics.Letter != nil {
			for _, r := range []rune{'a', '\u05B0', '\u05D0', '\u05EF', '\u05F0', '\uFB2C'} {
				if p.Proclitics.Letter(r) != IsHebrewLetter(r) {
					t.Fatalf("wrong letter predicate at U+%04X", r)
				}
			}
		}
		return profileView{
			Code: p.Code, Fold: p.Fold, Letters: p.Proclitics.Letters,
			MaxDepth: p.Proclitics.MaxDepth, MinFirstRun: p.Proclitics.MinFirstRun,
			HasLetter: p.Proclitics.Letter != nil,
		}, nil
	})
}

func TestHasProclitics(t *testing.T) {
	t.Parallel()
	contract(t, "HasProclitics", func(in int, invalid []byte) (bool, error) {
		return (Profile{Proclitics: Proclitics{MaxDepth: in}}).HasProclitics(), nil
	})
}

func TestCanonLang(t *testing.T) {
	t.Parallel()
	contract(t, "CanonLang", func(in string, invalid []byte) (string, error) {
		return CanonLang(in)
	})
}

type foldInput struct {
	Lang  string `json:"lang"`
	Value string `json:"value"`
}

func TestFoldKey(t *testing.T) {
	t.Parallel()
	contract(t, "FoldKey", func(in foldInput, invalid []byte) (string, error) {
		return FoldKey(in.Lang, in.Value), nil
	})
}

func TestVersions(t *testing.T) {
	t.Parallel()
	contract(t, "Versions", func(in struct{}, invalid []byte) ([2]string, error) {
		a, b := Versions()
		return [2]string{a, b}, nil
	})
}

func TestUnicodePins(t *testing.T) {
	t.Parallel()
	a, b := Versions()
	if UnicodeVersion != "15.0.0" || a != UnicodeVersion || b != UnicodeVersion {
		t.Fatalf("Unicode pins: constant=%s Go=%s norm=%s", UnicodeVersion, a, b)
	}
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{
		"IsWord": true, "IsPySpace": true, "PyStrip": true, "IsBlank": true,
		"IsHebrewLetter": true, "PyLower": true, "NFC": true, "NFKD": true,
		"Unpoint": true, "ScanNormalizeHe": true, "Lookup": true, "CanonLang": true,
		"FoldKey": true, "Versions": true, "HasProclitics": true, "Error": true,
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
