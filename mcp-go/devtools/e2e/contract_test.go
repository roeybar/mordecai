package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type driverCase struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	In     struct {
		Body    string `json:"body,omitempty"`
		Fixture string `json:"fixture,omitempty"`
	} `json:"in"`
	Want json.RawMessage `json:"want"`
	Err  *string         `json:"err"`
}

func driverCases(t *testing.T, function string) []driverCase {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", function, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatal("missing driver owner cases")
	}
	result := []driverCase{}
	seen := map[string]bool{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var c driverCase
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || c.Schema != "mordecai-case/1" || c.Name == "" || seen[c.Name] || len(c.Want) == 0 || !bytes.Contains(b, []byte(`"err"`)) || bytes.ContainsRune(b, '\r') {
			t.Fatal("invalid driver owner case")
		}
		seen[c.Name] = true
		result = append(result, c)
	}
	return result
}

type transportFailure string

func (e transportFailure) Error() string { return string(e) }

const errTransport transportFailure = "synthetic transport failure"

type failedTransport struct{}

func (failedTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, errTransport }

func TestRecordedContracts(t *testing.T) {
	t.Parallel()
	for _, function := range []string{"Write", "RoundTrip"} {
		t.Run(function, func(t *testing.T) {
			t.Parallel()
			for _, c := range driverCases(t, function) {
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					var got any
					var err error
					if function == "Write" {
						b := &logBuffer{}
						input := []byte(c.In.Body)
						if c.In.Fixture == "over-capture-cap" {
							input = bytes.Repeat([]byte("x"), (2<<20)+1)
						}
						n, writeErr := b.Write(input)
						err = writeErr
						got = map[string]any{"n": n, "buffered": len(b.bytes()), "overflow": b.overflowed()}
					} else {
						// The key fixture is synthetic and stays in memory.
						key := strings.Repeat("k", 32)
						server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
							if r.Header.Get("Authorization") != "Bearer "+key {
								t.Error("driver did not send its in-memory bearer key")
							}
							w.WriteHeader(204)
						}))
						defer server.Close()
						var base http.RoundTripper = server.Client().Transport
						if c.In.Fixture == "transport-error" {
							base = failedTransport{}
						}
						r, requestErr := http.NewRequestWithContext(t.Context(), "GET", server.URL, nil)
						if requestErr != nil {
							t.Fatal(requestErr)
						}
						r.Header.Set("Authorization", "Basic Lumen")
						response, callErr := (bearerTransport{base: base, key: key}).RoundTrip(r)
						err = callErr
						if r.Header.Get("Authorization") != "Basic Lumen" {
							t.Fatal("driver mutated the caller's request headers")
						}
						if response != nil {
							defer response.Body.Close()
							got = map[string]any{"status": response.StatusCode, "request_unchanged": true}
						}
					}
					if c.Err == nil {
						if err != nil {
							t.Fatal("unexpected driver helper error")
						}
					} else if *c.Err != "sentinel:e2e.test.transport" || !errors.Is(err, errTransport) {
						t.Fatal("driver lost the injected transport error identity")
					}
					b, marshalErr := json.Marshal(got)
					if marshalErr != nil || !jsonEqual(b, c.Want) {
						t.Fatal("driver helper output differs from its owner case")
					}
				})
			}
		})
	}
}

func TestNoOrphanCases(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{"Write": true, "RoundTrip": true}
	exported := map[string]bool{}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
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
		t.Fatal("driver exported methods differ from owner consumers")
	}
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !consumers[entry.Name()] {
			t.Fatal("orphan driver case directory")
		}
	}
	for name := range consumers {
		cases := driverCases(t, name)
		count := 0
		err := filepath.WalkDir(filepath.Join("testdata", name), func(_ string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				count++
			}
			return err
		})
		if err != nil || count != len(cases) {
			t.Fatal("unconsumed driver owner files")
		}
	}
}
