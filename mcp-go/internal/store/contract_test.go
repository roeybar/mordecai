package store

import (
	"bytes"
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

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type contractCase struct {
	Schema string          `json:"schema"`
	Name   string          `json:"name"`
	In     caseInput       `json:"in"`
	Want   json.RawMessage `json:"want"`
	Err    *string         `json:"err"`
}

type setupEntry struct {
	Path    string `json:"path"`
	Data    string `json:"data,omitempty"`
	DataB64 string `json:"data_b64,omitempty"`
	Dir     bool   `json:"dir,omitempty"`
	Age     int64  `json:"age,omitempty"`
}

type caseInput struct {
	Setup    []setupEntry        `json:"setup"`
	Alive    []int               `json:"alive"`
	Seed     int                 `json:"seed"`
	Relative bool                `json:"relative,omitempty"`
	Closed   bool                `json:"closed,omitempty"`
	Fault    string              `json:"fault,omitempty"`
	ID       string              `json:"id,omitempty"`
	Input    wordset.CreateInput `json:"input,omitempty"`
	Text     string              `json:"text,omitempty"`
	Path     string              `json:"path,omitempty"`
	Target   string              `json:"target,omitempty"`
}

type caseResult struct {
	Value    any               `json:"value"`
	Files    map[string]string `json:"files"`
	Dirs     []string          `json:"dirs"`
	Renamed  *bool             `json:"renamed,omitempty"`
	FilesB64 map[string]string `json:"files_b64,omitempty"`
	Sleeps   []int64           `json:"sleeps_ms,omitempty"`
}

func TestMain(m *testing.M) {
	if mode := os.Getenv("MORDECAI_STORE_HELPER"); mode != "" {
		os.Exit(runHelper(mode))
	}
	os.Exit(m.Run())
}

func strictDecode(t *testing.T, data []byte, target any) {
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
		t.Fatalf("no cases for %s: %v", function, err)
	}
	result := []contractCase{}
	seen := map[string]bool{}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var c contractCase
		strictDecode(t, data, &c)
		if c.Schema != "mordecai-case/1" || c.Name == "" || seen[c.Name] || len(c.Want) == 0 || !bytes.Contains(data, []byte(`"err"`)) {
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
		"sentinel:store.ErrDataDir":       ErrDataDir,
		"sentinel:store.ErrFolderBusy":    ErrFolderBusy,
		"sentinel:store.ErrExists":        ErrExists,
		"sentinel:store.ErrClosed":        ErrClosed,
		"sentinel:wordset.ErrUnavailable": wordset.ErrUnavailable,
		"sentinel:wordset.ErrCorrupt":     wordset.ErrCorrupt,
		"sentinel:io.EOF":                 io.EOF,
		"sentinel:io.ErrUnexpectedEOF":    io.ErrUnexpectedEOF,
		"sentinel:io.ErrShortWrite":       io.ErrShortWrite,
		"sentinel:os.ErrExist":            os.ErrExist,
		"sentinel:os.ErrNotExist":         os.ErrNotExist,
		"type:store.faultError":           injectedFault,
	}
	expected, ok := sentinels[*want]
	if !ok || !errors.Is(got, expected) {
		t.Fatalf("error=%v, want %s", got, *want)
	}
}

func TestRecordedContracts(t *testing.T) {
	t.Parallel()
	functions := []string{"Error", "Open", "Close", "Create", "Get", "List", "Mkdir", "MkdirTemp", "CreateExcl", "Rename", "Remove", "RemoveAll", "ReadFile", "ReadDir", "Stat", "SyncDir"}
	for _, function := range functions {
		t.Run(function, func(t *testing.T) {
			t.Parallel()
			for _, c := range cases(t, function) {
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					got, err := runCase(t, function, c.In)
					checkError(t, err, c.Err)
					if function == "Create" && c.In.Fault != "" {
						checkWriteRecordCase(t, c)
					}
					data, err := json.Marshal(got)
					if err != nil {
						t.Fatal(err)
					}
					var actual, expected any
					strictDecode(t, data, &actual)
					strictDecode(t, c.Want, &expected)
					if !reflect.DeepEqual(actual, expected) {
						t.Fatalf("got %s\nwant %s", data, c.Want)
					}
				})
			}
		})
	}
}

func TestNoOrphanCases(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{}
	for _, name := range []string{"Error", "Open", "Close", "Create", "Get", "List", "Mkdir", "MkdirTemp", "CreateExcl", "Rename", "Remove", "RemoveAll", "ReadFile", "ReadDir", "Stat", "SyncDir"} {
		consumers[name] = true
	}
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
		t.Fatalf("exported functions differ from consumers: %v", exported)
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
		count := 0
		err := filepath.WalkDir(filepath.Join("testdata", function), func(_ string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				count++
			}
			return err
		})
		if err != nil || count != len(loaded) {
			t.Fatalf("unconsumed files for %s: %v", function, err)
		}
	}
}
