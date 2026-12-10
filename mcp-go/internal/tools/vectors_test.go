package tools

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
	"github.com/roeybar/mordecai/mcp-go/vectors"
)

type toolVectorInput struct {
	Body        string      `json:"body"`
	PrepareBody string      `json:"prepare_body"`
	CheckBody   string      `json:"check_body"`
	Lists       []listInput `json:"lists"`
	Stored      struct {
		JobID string      `json:"job_id"`
		Pairs [][2]string `json:"pairs"`
	} `json:"stored"`
}

func vectorAccepted(in toolVectorInput, kind string) bool {
	if kind == "tool_repair" {
		return vectorAccepted(toolVectorInput{Body: in.PrepareBody}, "tool_prepare") && vectorAccepted(toolVectorInput{Body: in.CheckBody}, "tool_check")
	}
	raw := []byte(in.Body)
	if CheckRaw(raw) != nil {
		return false
	}
	if kind == "tool_make" {
		_, err := parseMake(raw)
		return err == nil
	}
	_, err := parseWork(raw, kind == "tool_check")
	return err == nil
}

func vectorKind(t *testing.T, id string) string {
	t.Helper()
	for _, kind := range []string{"tool_make", "tool_prepare", "tool_check", "tool_repair"} {
		if strings.HasPrefix(id, kind+"-") {
			return kind
		}
	}
	t.Fatalf("unknown adapter id %s", id)
	return ""
}

func vectorResult(t *testing.T, result *mcp.CallToolResult, expected json.RawMessage) {
	t.Helper()
	var want struct {
		OK    json.RawMessage `json:"ok"`
		Error json.RawMessage `json:"error"`
	}
	decode(t, expected, &want)
	got := view(t, result)
	if len(want.Error) != 0 {
		var err struct {
			Code   string `json:"code"`
			Status int    `json:"status"`
		}
		decode(t, want.Error, &err)
		assertCode(t, result, err.Code, err.Status)
		return
	}
	if got.IsError || len(want.OK) == 0 {
		t.Fatalf("reference success differs: %#v", got)
	}
	delete(got.Body, "wordset_id")
	delete(got.Body, "expires_at")
	var expectedBody map[string]any
	decode(t, want.OK, &expectedBody)
	if text, ok := expectedBody["rules"].(string); ok {
		expectedBody["rules"] = vectors.RulesASCII(text)
	}
	sameJSON(t, got.Body, marshal(t, expectedBody))
}

func TestReferenceVectors(t *testing.T) {
	t.Parallel()
	root := "../../vectors/testdata/reference"
	for _, kind := range vectors.Owned(t, root, "internal/tools") {
		for _, c := range vectors.Load(t, root, kind) {
			t.Run(kind+"/"+c.ID, func(t *testing.T) {
				t.Parallel()
				var in toolVectorInput
				decode(t, c.Args, &in)
				if kind == "adapter" {
					var want struct {
						Accept bool `json:"accept"`
					}
					decode(t, c.Expected, &want)
					if vectorAccepted(in, vectorKind(t, c.ID)) != want.Accept {
						t.Fatalf("adapter verdict differs: %s", c.ID)
					}
					return
				}
				s := testStore(t)
				d := Deps{Store: s, Scanner: scanner(t, in.Lists)}
				id := ""
				if kind != "tool_make" {
					pairs := make([]lockmatch.Pair, len(in.Stored.Pairs))
					for i, pair := range in.Stored.Pairs {
						pairs[i] = lockmatch.Pair{A: pair[0], B: pair[1]}
					}
					w := seed(t, s, wordset.CreateInput{JobID: in.Stored.JobID, Languages: [2]string{"en", "he"}, Entries: pairs, ExpiresIn: 86400})
					id = w.ID
				}
				body := func(raw string) []byte {
					return []byte(strings.ReplaceAll(raw, "ws_00000000000000000000000000000000", id))
				}
				if kind == "tool_repair" {
					if !vectors.Adapter(t, root, c.ID) {
						t.Fatal("repair vector unexpectedly rejected by adapter")
					}
					replayRepair(t, d, in, body, c.Expected)
					return
				}
				name := map[string]string{"tool_make": "make-wordset", "tool_prepare": "translate", "tool_check": "check-translation"}[kind]
				if name == "" {
					t.Fatalf("unhandled vector kind %s", kind)
				}
				r, err := Dispatch(t.Context(), d, name, body(in.Body))
				if err != nil {
					t.Fatal(err)
				}
				if !vectors.Adapter(t, root, c.ID) {
					assertCode(t, r, "INVALID_ARGUMENTS", 422)
					return
				}
				if kind != "tool_make" {
					vectorResult(t, r, c.Expected)
					return
				}
				var expected struct {
					OK *struct {
						JobID      string      `json:"job_id"`
						EntryCount int         `json:"entry_count"`
						ExpiresIn  int64       `json:"expires_in"`
						Pairs      [][2]string `json:"pairs"`
					} `json:"ok"`
					Error json.RawMessage `json:"error"`
				}
				decode(t, c.Expected, &expected)
				if expected.OK == nil {
					vectorResult(t, r, c.Expected)
					return
				}
				got := view(t, r)
				if got.IsError || len(got.Body) != 4 || got.Body["job_id"] != expected.OK.JobID || got.Body["entry_count"] != float64(expected.OK.EntryCount) || got.Body["expires_at"] != float64(fixedNow+expected.OK.ExpiresIn) {
					t.Fatalf("make result differs: %#v", got)
				}
				id, ok := got.Body["wordset_id"].(string)
				if !ok || !wordset.ValidID(id) {
					t.Fatal("make result has no valid id")
				}
				w, err := s.Get(id)
				if err != nil {
					t.Fatal(err)
				}
				pairs := make([][2]string, len(w.Pairs))
				for i, pair := range w.Pairs {
					pairs[i] = [2]string{pair.A, pair.B}
				}
				if !reflect.DeepEqual(pairs, expected.OK.Pairs) || w.JobID != expected.OK.JobID || w.ExpiresAt != fixedNow+expected.OK.ExpiresIn || w.Languages != [2]string{"en", "he"} {
					t.Fatal("stored make fields differ")
				}
			})
		}
	}
}

func replayRepair(t *testing.T, d Deps, in toolVectorInput, body func(string) []byte, expected json.RawMessage) {
	t.Helper()
	var want struct {
		Prepare      json.RawMessage `json:"prepare"`
		Check1       json.RawMessage `json:"check_1"`
		Translation2 string          `json:"translation_2"`
		Check2       json.RawMessage `json:"check_2"`
	}
	decode(t, expected, &want)
	prepared, err := Dispatch(t.Context(), d, "translate", body(in.PrepareBody))
	if err != nil {
		t.Fatal(err)
	}
	vectorResult(t, prepared, json.RawMessage(`{"ok":`+string(want.Prepare)+`}`))
	first, err := Dispatch(t.Context(), d, "check-translation", body(in.CheckBody))
	if err != nil {
		t.Fatal(err)
	}
	vectorResult(t, first, json.RawMessage(`{"ok":`+string(want.Check1)+`}`))
	var check map[string]any
	decode(t, body(in.CheckBody), &check)
	translation := check["translation"].(string)
	missing, ok := view(t, first).Body["applicable_missing"].([]any)
	if !ok {
		t.Fatal("missing repair indexes")
	}
	for _, value := range missing {
		index, ok := value.(float64)
		if !ok || index != float64(int(index)) || int(index) < 0 || int(index) >= len(in.Stored.Pairs) {
			t.Fatal("invalid repair index")
		}
		target := in.Stored.Pairs[int(index)][1]
		if check["direction"] == "he2en" {
			target = in.Stored.Pairs[int(index)][0]
		}
		translation += " " + target
	}
	if translation != want.Translation2 {
		t.Fatal("session repair construction differs")
	}
	check["translation"] = translation
	second := call(t, d, "check-translation", check)
	vectorResult(t, second, json.RawMessage(fmt.Sprintf(`{"ok":%s}`, want.Check2)))
}
