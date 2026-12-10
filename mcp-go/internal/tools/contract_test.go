package tools

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type caseInput struct {
	Code       Code                  `json:"code,omitempty"`
	Raw        string                `json:"raw,omitempty"`
	RawB64     string                `json:"raw_b64,omitempty"`
	Text       string                `json:"text,omitempty"`
	Name       string                `json:"name,omitempty"`
	Method     string                `json:"method,omitempty"`
	Request    string                `json:"request,omitempty"`
	NilStore   bool                  `json:"nil_store,omitempty"`
	NilScanner bool                  `json:"nil_scanner,omitempty"`
	Setup      []wordset.CreateInput `json:"setup,omitempty"`
	Lists      []listInput           `json:"lists,omitempty"`
	Fixture    string                `json:"fixture,omitempty"`
	Rule       string                `json:"rule,omitempty"`
	Bytes      int                   `json:"bytes,omitempty"`
	Context    string                `json:"context,omitempty"`
}

type contractCase struct {
	Schema string          `json:"schema"`
	Name   string          `json:"name"`
	In     caseInput       `json:"in"`
	Want   json.RawMessage `json:"want"`
	Err    *string         `json:"err"`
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
		decode(t, data, &c)
		if c.Schema != "mordecai-case/1" || c.Name == "" || seen[c.Name] || len(c.Want) == 0 || !strings.Contains(string(data), `"err"`) || strings.ContainsRune(string(data), '\r') {
			t.Fatalf("invalid/duplicate/non-LF case: %s", name)
		}
		seen[c.Name] = true
		result = append(result, c)
	}
	return result
}

func TestRecordedContracts(t *testing.T) {
	t.Parallel()
	for _, function := range []string{"Error", "Status", "Fail", "CheckRaw", "Register", "CallGuard", "Dispatch"} {
		t.Run(function, func(t *testing.T) {
			t.Parallel()
			for _, c := range cases(t, function) {
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					got, err := runCase(t, function, c.In)
					if c.Err == nil {
						if err != nil {
							t.Fatal(err)
						}
					} else {
						want := map[string]error{
							"sentinel:tools.errInvalid":         errInvalid,
							"sentinel:tools.errDependencies":    errDependencies,
							"sentinel:context.Canceled":         context.Canceled,
							"sentinel:context.DeadlineExceeded": context.DeadlineExceeded,
						}[*c.Err]
						if want == nil || !errors.Is(err, want) {
							t.Fatalf("error=%v, want %s", err, *c.Err)
						}
					}
					sameJSON(t, got, c.Want)
				})
			}
		})
	}
}

func runCase(t *testing.T, function string, in caseInput) (any, error) {
	t.Helper()
	switch function {
	case "Error":
		return invalidError(in.Text).Error(), nil
	case "Status":
		return in.Code.Status(), nil
	case "Fail":
		return view(t, Fail(in.Code)), nil
	case "CheckRaw":
		return nil, CheckRaw(rawBytes(t, in.Raw, in.RawB64))
	case "CallGuard":
		middleware := CallGuard()
		if middleware == nil {
			t.Fatal("nil CallGuard")
		}
		var request mcp.Request = &mcp.ListToolsRequest{}
		if in.Request == "call" {
			request = &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Name: in.Name, Arguments: json.RawMessage(`{}`)}}
		} else if in.Request == "nil-params" {
			request = &mcp.CallToolRequest{}
		}
		called := false
		pass := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"pass":true}`}}, StructuredContent: json.RawMessage(`{"pass":true}`)}
		ctx := t.Context()
		next := func(got context.Context, method string, req mcp.Request) (mcp.Result, error) {
			called = true
			if got != ctx || method != in.Method || req != request {
				t.Fatal("CallGuard changed the pass-through invocation")
			}
			return pass, nil
		}
		result, err := middleware(next)(ctx, in.Method, request)
		if err != nil {
			return nil, err
		}
		r, ok := result.(*mcp.CallToolResult)
		if !ok {
			t.Fatalf("middleware result=%T", result)
		}
		if called && r != pass {
			t.Fatal("CallGuard replaced the next handler's result")
		}
		return struct {
			Called bool       `json:"called"`
			Result resultView `json:"result"`
		}{called, view(t, r)}, nil
	}
	s := testStore(t)
	for _, setup := range in.Setup {
		seed(t, s, setup)
	}
	d := Deps{Store: s, Scanner: scanner(t, in.Lists)}
	if in.NilStore {
		d.Store = nil
	}
	if in.NilScanner {
		d.Scanner = nil
	}
	if function == "Register" {
		server := newServer()
		if err := Register(server, d); err != nil {
			return nil, err
		}
		return toolNames(t, server), nil
	}
	if function != "Dispatch" {
		t.Fatalf("unknown contract function %s", function)
	}
	raw := rawBytes(t, in.Raw, in.RawB64)
	for index := len(in.Setup); index >= 0; index-- {
		raw = []byte(strings.ReplaceAll(string(raw), placeholder(index), predictedID(index)))
	}
	if in.Fixture == "padded-arguments" {
		if len(raw) > in.Bytes {
			t.Fatal("invalid padded-arguments fixture")
		}
		raw = append(raw, []byte(strings.Repeat(" ", in.Bytes-len(raw)))...)
	} else if in.Fixture == "aggregate-100" {
		if in.Rule != aggregateRule {
			t.Fatal("unrecognised aggregate construction rule")
		}
		raw = marshal(t, aggregateMake())
	}
	before, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if in.Context == "cancelled" {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		ctx = cancelled
	} else if in.Context == "expired" {
		expired, cancel := context.WithDeadline(ctx, time.Unix(0, 0))
		defer cancel()
		ctx = expired
	}
	r, err := Dispatch(ctx, d, in.Name, raw)
	if err != nil {
		return nil, err
	}
	result := view(t, r)
	after, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "make-wordset" || result.IsError {
		if !reflect.DeepEqual(before, after) {
			t.Fatal("read-only or rejected tool changed stored records")
		}
	} else if len(after) != len(before)+1 {
		t.Fatal("successful make did not create exactly one record")
	}
	got := marshal(t, result)
	for index := 0; index <= len(in.Setup); index++ {
		got = []byte(strings.ReplaceAll(string(got), predictedID(index), placeholder(index)))
	}
	var value any
	decode(t, got, &value)
	return value, nil
}

func placeholder(index int) string { return "$ID" + strconv.Itoa(index) }

func TestNoOrphanCases(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{"Error": true, "Status": true, "Fail": true, "CheckRaw": true, "Register": true, "CallGuard": true, "Dispatch": true}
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
		if !entry.IsDir() || entry.Name() != "fuzz" && !consumers[entry.Name()] {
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
			t.Fatalf("unconsumed cases for %s: %v", function, err)
		}
	}
}
