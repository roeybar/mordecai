package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/scan"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func TestEnvelopeExact(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Fail") {
		var want resultView
		decode(t, c.Want, &want)
		err := want.Body["error"].(map[string]any)
		assertCode(t, Fail(c.In.Code), err["code"].(string), int(err["status"].(float64)))
	}
	value := map[string]any{"text": "<Lumen>&", "empty": []string{}, "null": nil}
	got := succeed(value)
	if v := view(t, got); v.IsError || !reflect.DeepEqual(v.Body["empty"], []any{}) {
		t.Fatalf("success shape: %#v", v)
	}
	if got.Content[0].(*mcp.TextContent).Text != string(marshal(t, value)) {
		t.Fatal("success does not use compact encoding/json")
	}
	assertCode(t, succeed(make(chan int)), "TOOL_FAILED", 500)
}

func TestCheckRaw(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "CheckRaw") {
		b := rawBytes(t, c.In.Raw, c.In.RawB64)
		before := append([]byte(nil), b...)
		err := CheckRaw(b)
		if (err != nil) != (c.Err != nil) || err != nil && !errors.Is(err, errInvalid) {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !bytes.Equal(before, b) {
			t.Fatalf("%s: CheckRaw mutated input", c.Name)
		}
	}
}

func TestArgumentCap(t *testing.T) {
	t.Parallel()
	d := Deps{Store: testStore(t), Scanner: scan.New(nil)}
	for _, size := range []int{131072, 131073} {
		raw := append([]byte("{}"), []byte(strings.Repeat(" ", size-2))...)
		r, err := Dispatch(t.Context(), d, "list-wordsets", raw)
		if err != nil {
			t.Fatal(err)
		}
		if size == 131073 {
			assertCode(t, r, "BODY_TOO_LARGE", 413)
		} else if view(t, r).IsError {
			t.Fatal("inclusive argument cap rejected a valid list call")
		}
	}
}

func TestDescriptionsExact(t *testing.T) {
	t.Parallel()
	server := newServer()
	if err := Register(server, Deps{Store: testStore(t), Scanner: scan.New(nil)}); err != nil {
		t.Fatal(err)
	}
	list, err := sdkSession(t, server).ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	repair := "If check-translation reports any applicable_missing index, revise your translation so each listed pair's target appears, then submit it to check-translation again. Mordecai never repairs text."
	want := map[string]string{
		"make-wordset":      "Create a private, expiring job wordset of locked English/Hebrew terms.",
		"translate":         "Prepare short English or Hebrew text, private locked terms and fixed rules for you to translate in this session. This tool does not translate the text. " + repair,
		"check-translation": "Check a session-written translation for locked-term presence. This tool does not translate, repair or store the translation. " + repair,
		"list-wordsets":     "List your saved wordsets that have not expired: id, job id, entry count and times. Returns no terms.",
		"read-wordset":      "Read one of your saved wordsets, with every locked English/Hebrew pair in stored order.",
	}
	if len(list.Tools) != 5 {
		t.Fatalf("tool count=%d", len(list.Tools))
	}
	for _, tool := range list.Tools {
		if tool.Description != want[tool.Name] || want[tool.Name] == "" {
			t.Fatalf("description differs for %s", tool.Name)
		}
		var fields map[string]any
		decode(t, marshal(t, tool), &fields)
		if _, exists := fields["annotations"]; exists {
			t.Fatal("unexpected tool annotations")
		}
	}
}

func TestSchemas(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"make-wordset", "translate", "check-translation", "list-wordsets", "read-wordset"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var schema struct {
				Type                 string                    `json:"type"`
				AdditionalProperties bool                      `json:"additionalProperties"`
				Properties           map[string]map[string]any `json:"properties"`
				Required             []string                  `json:"required"`
			}
			decode(t, inputSchema(name), &schema)
			if schema.Type != "object" || schema.AdditionalProperties || !bytes.Contains(inputSchema(name), []byte(`"additionalProperties":false`)) {
				t.Fatal("schema must be a closed object")
			}
			keys := []string{}
			for key := range schema.Properties {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			want := map[string][]string{
				"make-wordset":      {"correlation_id", "entries", "expires_in", "job_id", "languages"},
				"translate":         {"context", "correlation_id", "direction", "domain", "output_niqqud", "text", "wordset_id"},
				"check-translation": {"correlation_id", "direction", "text", "translation", "wordset_id"},
				"list-wordsets":     {},
				"read-wordset":      {"wordset_id"},
			}
			if !reflect.DeepEqual(keys, want[name]) {
				t.Fatalf("schema properties: %v", keys)
			}
			if name == "make-wordset" {
				if schema.Properties["languages"]["description"] != `Two different language tags for the two sides of each pair, for example ["en","he"] (the default). English and Hebrew follow the reference rules; any other tag uses the generic rules.` || schema.Properties["entries"]["description"] != "Locked pairs. Each object has exactly two keys: the two language tags." {
					t.Fatal("language/entry schema descriptions differ")
				}
			}
			if name == "translate" || name == "check-translation" {
				if schema.Properties["direction"]["description"] != `"auto" (English/Hebrew wordsets only) or "<source tag>2<target tag>", for example "en2he" or "el2ru".` {
					t.Fatal("direction schema description differs")
				}
			}
		})
	}
}

func TestAnyLanguageRepairLoop(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	w := seed(t, s, input([2]string{"el", "ru"}, gt1, rt1))
	d := Deps{Store: s, Scanner: scan.New(nil)}
	prepared := view(t, call(t, d, "translate", map[string]any{"text": gt1, "wordset_id": w.ID, "direction": "el2ru"}))
	if prepared.IsError || prepared.Body["direction"] != "el2ru" {
		t.Fatalf("generic prepare: %#v", prepared)
	}
	rules, ok := prepared.Body["rules"].(string)
	if !ok {
		t.Fatal("missing generic rules")
	}
	hash := sha256.Sum256([]byte(rules))
	if hex.EncodeToString(hash[:]) != "5b6c71105389538f908291ef8bedb4c127c51703ec124799bf8bcd5f176d99ee" {
		t.Fatal("generic rules hash differs")
	}
	for _, step := range []struct {
		text    string
		missing []any
	}{{rt1c, []any{float64(0)}}, {rt1, []any{}}} {
		got := view(t, call(t, d, "check-translation", map[string]any{"text": gt1, "translation": step.text, "wordset_id": w.ID, "direction": "el2ru"}))
		if got.IsError || !reflect.DeepEqual(got.Body["applicable_missing"], step.missing) {
			t.Fatalf("repair result: %#v", got)
		}
	}
}

func TestMixedPairs(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		langs [2]string
		a, b  string
	}{{[2]string{"en", "ru"}, "Lumen", rt1}, {[2]string{"he", "el"}, ht1, gt1}} {
		s := testStore(t)
		d := Deps{Store: s, Scanner: scan.New(nil)}
		made := view(t, call(t, d, "make-wordset", map[string]any{"job_id": "J1", "languages": test.langs, "entries": []any{map[string]string{test.langs[0]: test.a, test.langs[1]: test.b}}}))
		if made.IsError {
			t.Fatal("mixed make rejected")
		}
		id := made.Body["wordset_id"].(string)
		direction := test.langs[0] + "2" + test.langs[1]
		got := view(t, call(t, d, "check-translation", map[string]any{"text": test.a, "translation": test.b, "wordset_id": id, "direction": direction}))
		if got.IsError || !reflect.DeepEqual(got.Body["applicable_missing"], []any{}) {
			t.Fatalf("mixed check: %#v", got)
		}
	}
}

type faultStore struct {
	Store
	createErr error
	getErr    error
	listErr   error
	panicGet  bool
	bad       *wordset.Wordset
	cancel    context.CancelFunc
}

func (s *faultStore) Create(in wordset.CreateInput) (wordset.Wordset, error) {
	if s.createErr != nil {
		return wordset.Wordset{}, s.createErr
	}
	return s.Store.Create(in)
}

func (s *faultStore) Get(id string) (wordset.Wordset, error) {
	if s.panicGet {
		panic("PRIVATE-7f3a")
	}
	if s.cancel != nil {
		s.cancel()
	}
	if s.getErr != nil {
		return wordset.Wordset{}, s.getErr
	}
	if s.bad != nil {
		return *s.bad, nil
	}
	return s.Store.Get(id)
}

func (s *faultStore) List() ([]wordset.Wordset, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	return s.Store.List()
}

func TestStoreErrors(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	w := seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1))
	for _, test := range []struct {
		tool string
		fs   *faultStore
		args any
		code string
		stat int
	}{
		{"translate", &faultStore{Store: s, getErr: errors.New("PRIVATE-7f3a")}, map[string]any{"text": "Lumen", "wordset_id": w.ID}, "WORDSET_STORE_UNAVAILABLE", 503},
		{"translate", &faultStore{Store: s, getErr: wordset.ErrUnavailable}, map[string]any{"text": "Lumen", "wordset_id": w.ID}, "WORDSET_UNAVAILABLE", 404},
		{"read-wordset", &faultStore{Store: s, getErr: errors.New("PRIVATE-7f3a")}, map[string]any{"wordset_id": w.ID}, "WORDSET_STORE_UNAVAILABLE", 503},
		{"list-wordsets", &faultStore{Store: s, listErr: errors.New("PRIVATE-7f3a")}, map[string]any{}, "WORDSET_STORE_UNAVAILABLE", 503},
		{"make-wordset", &faultStore{Store: s, createErr: errors.New("PRIVATE-7f3a")}, map[string]any{"job_id": "J1", "entries": []any{map[string]string{"en": "Lumen", "he": ht1}}}, "WORDSET_STORE_UNAVAILABLE", 503},
	} {
		r := call(t, Deps{Store: test.fs, Scanner: scan.New(nil)}, test.tool, test.args)
		assertCode(t, r, test.code, test.stat)
		if bytes.Contains(marshal(t, r), []byte("PRIVATE-7f3a")) {
			t.Fatal("store error echoed private text")
		}
	}
}

func TestWorkBuildError(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	w := seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1))
	w.Pairs = []lockmatch.Pair{{A: string([]byte{0xff}), B: ht1}}
	r := call(t, Deps{Store: &faultStore{Store: s, bad: &w}, Scanner: scan.New(nil)}, "translate", map[string]any{"text": "Lumen", "wordset_id": w.ID, "direction": "en2he"})
	assertCode(t, r, "WORK_UNAVAILABLE", 503)
}

func TestPanicRecovered(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	w := seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1))
	r := call(t, Deps{Store: &faultStore{Store: s, panicGet: true}, Scanner: scan.New(nil)}, "translate", map[string]any{"text": "Lumen", "wordset_id": w.ID})
	assertCode(t, r, "TOOL_FAILED", 500)
}

func TestCancelled(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	w := seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r, err := Dispatch(ctx, Deps{Store: s, Scanner: scan.New(nil)}, "translate", []byte(strings.Repeat(" ", MaxArgumentBytes+1)))
	if r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancel did not take precedence: %#v, %v", r, err)
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	r, err = Dispatch(ctx, Deps{Store: &faultStore{Store: s, cancel: cancel}, Scanner: scan.New(nil)}, "translate", marshal(t, map[string]any{"text": "Lumen", "wordset_id": w.ID}))
	if r != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("post-handler cancel: %#v, %v", r, err)
	}
}

func TestUnknownToolThroughSDK(t *testing.T) {
	t.Parallel()
	impl := &mcp.Implementation{Name: "tools-test", Version: "1"}
	server := mcp.NewServer(impl, nil)
	if err := Register(server, Deps{Store: testStore(t), Scanner: scan.New(nil)}); err != nil {
		t.Fatal(err)
	}
	middleware := CallGuard()
	if middleware == nil {
		t.Fatal("nil CallGuard")
	}
	server.AddReceivingMiddleware(middleware)
	r, err := sdkSession(t, server).CallTool(t.Context(), &mcp.CallToolParams{Name: "PRIVATE-7f3a", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	// The SDK adds only the server's own identity (server.go:2042-2067).
	// Validate that metadata before applying the exact direct-envelope check.
	var fields map[string]any
	decode(t, marshal(t, r), &fields)
	meta, ok := fields["_meta"].(map[string]any)
	if len(fields) != 4 || !ok || len(meta) != 1 {
		t.Fatalf("SDK result must add exactly the serverInfo metadata: %s", marshal(t, r))
	}
	sameJSON(t, meta, marshal(t, map[string]any{mcp.MetaKeyServerInfo: impl}))
	assertPrivateError(t, marshal(t, meta), "PRIVATE-7f3a")
	withoutMeta := *r
	withoutMeta.SetMeta(nil)
	assertCode(t, &withoutMeta, "UNKNOWN_TOOL", 404)
	if bytes.Contains(marshal(t, r), []byte("PRIVATE-7f3a")) {
		t.Fatal("SDK echoed unknown private tool name")
	}
}
