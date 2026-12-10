package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/scan"
	"github.com/roeybar/mordecai/mcp-go/internal/store"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

const fixedNow int64 = 1790000000
const ht1 = "\u05d6\u05e7\u05d6\u05e7"
const gt1 = "\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba"
const rt1 = "\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
const rt1c = "\u041b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"

type entropy struct{ offset int }

func (r *entropy) Read(p []byte) (int, error) {
	for i := range p {
		block := sha256.Sum256([]byte(fmt.Sprintf("tools:%d", r.offset/32)))
		p[i] = block[r.offset%32]
		r.offset++
	}
	return len(p), nil
}

func predictedID(index int) string {
	r := &entropy{offset: 16 + index*24}
	var b [16]byte
	_, _ = io.ReadFull(r, b[:])
	return wordset.NewID(b)
}

func testStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(store.Options{Dir: t.TempDir(), Now: func() time.Time { return time.Unix(fixedNow, 0) }, Random: &entropy{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func input(langs [2]string, a, b string) wordset.CreateInput {
	return wordset.CreateInput{JobID: "J1", Languages: langs, Entries: []lockmatch.Pair{{A: a, B: b}}, ExpiresIn: 600}
}

func seed(t *testing.T, s *store.Store, in wordset.CreateInput) wordset.Wordset {
	t.Helper()
	w, err := s.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

type listInput struct {
	Lang, Category string
	Lines          []string
}

func scanner(t *testing.T, lists []listInput) *scan.Scanner {
	t.Helper()
	parsed := []scan.List{}
	for _, in := range lists {
		list, ok, err := scan.ParseList(in.Lang+"."+in.Category+".txt", []byte(strings.Join(in.Lines, "\n")))
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			parsed = append(parsed, list)
		}
	}
	return scan.New(parsed)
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

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type resultView struct {
	IsError bool           `json:"is_error"`
	Body    map[string]any `json:"body"`
}

func view(t *testing.T, r *mcp.CallToolResult) resultView {
	t.Helper()
	if r == nil || len(r.Content) != 1 {
		t.Fatalf("expected one tool text item: %#v", r)
	}
	text, ok := r.Content[0].(*mcp.TextContent)
	if !ok || text == nil {
		t.Fatalf("expected TextContent: %#v", r.Content[0])
	}
	structured := marshal(t, r.StructuredContent)
	if string(structured) != text.Text {
		t.Fatalf("text and structured JSON differ: %s / %s", text.Text, structured)
	}
	var body map[string]any
	decode(t, structured, &body)
	return resultView{IsError: r.IsError, Body: body}
}

func call(t *testing.T, d Deps, name string, args any) *mcp.CallToolResult {
	t.Helper()
	r, err := Dispatch(t.Context(), d, name, marshal(t, args))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func assertCode(t *testing.T, r *mcp.CallToolResult, code string, status int) {
	t.Helper()
	got := view(t, r)
	want := fmt.Sprintf(`{"error":{"code":%q,"status":%d}}`, code, status)
	if !got.IsError || r.Content[0].(*mcp.TextContent).Text != want || string(marshal(t, r.StructuredContent)) != want {
		t.Fatalf("error result differs: %#v, want %s", got, want)
	}
	var keys map[string]json.RawMessage
	decode(t, marshal(t, r), &keys)
	if len(keys) != 3 || keys["content"] == nil || keys["structuredContent"] == nil || keys["isError"] == nil {
		t.Fatalf("error result has extra/missing fields: %s", marshal(t, r))
	}
}

func sdkSession(t *testing.T, server *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "tools-test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func newServer() *mcp.Server {
	return mcp.NewServer(&mcp.Implementation{Name: "tools-test", Version: "1"}, nil)
}

func toolNames(t *testing.T, server *mcp.Server) []string {
	t.Helper()
	list, err := sdkSession(t, server).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	return names
}

func rawBytes(t *testing.T, raw, b64 string) []byte {
	t.Helper()
	if b64 == "" {
		return []byte(raw)
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sameJSON(t *testing.T, got any, want json.RawMessage) {
	t.Helper()
	var actual, expected any
	decode(t, marshal(t, got), &actual)
	decode(t, want, &expected)
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s\nwant %s", marshal(t, got), want)
	}
}
