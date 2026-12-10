package tools

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/scan"
)

func TestDecodeObject(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"", " \t\n", "null", "{}"} {
		got, err := decodeObject([]byte(raw))
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty object form %q: %#v, %v", raw, got, err)
		}
	}
	got, err := decodeObject([]byte(`{"job_id":"Lumen","job_id":"Absentix"}`), "job_id")
	if err != nil || string(got["job_id"]) != `"Absentix"` {
		t.Fatalf("last duplicate did not win: %#v, %v", got, err)
	}
	for _, raw := range []string{`[]`, `1`, `true`, `"Lumen"`, `{"Job_id":"J1"}`, `{"PRIVATE-7f3a":1}`, `{} {}`, `{`} {
		got, err := decodeObject([]byte(raw), "job_id")
		if got != nil || !errors.Is(err, errInvalid) {
			t.Fatalf("invalid object accepted: %#v, %v", got, err)
		}
	}
}

func TestLeafReaders(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"1.0", "1e2", "+1", "01", "-01", "true", `"1"`, "9223372036854775808", "-9223372036854775809"} {
		v, present, null, err := (object{"x": json.RawMessage(raw)}).integer("x")
		if !errors.Is(err, errInvalid) || v != 0 || present || null {
			t.Fatalf("integer %q: %d %v %v %v", raw, v, present, null, err)
		}
	}
	for _, raw := range []string{"0", "-0", "60", "-9223372036854775808", "9223372036854775807"} {
		_, present, null, err := (object{"x": json.RawMessage(raw)}).integer("x")
		if err != nil || !present || null {
			t.Fatalf("valid integer rejected: %q, %v", raw, err)
		}
	}
	if v, present, null, err := (object{"x": json.RawMessage("null")}).integer("x"); err != nil || v != 0 || !present || !null {
		t.Fatalf("nullable integer shape: %d %v %v %v", v, present, null, err)
	}
	if v, present, null, err := (object{}).integer("x"); err != nil || v != 0 || present || null {
		t.Fatalf("missing integer shape: %d %v %v %v", v, present, null, err)
	}
	for _, raw := range []string{"null", "1", `"true"`} {
		if v, err := (object{"x": json.RawMessage(raw)}).boolean("x", true); !errors.Is(err, errInvalid) || v {
			t.Fatalf("invalid boolean: %v %v", v, err)
		}
	}
	if v, err := (object{}).boolean("x", true); err != nil || !v {
		t.Fatalf("boolean default: %v %v", v, err)
	}
	if v, err := (object{"x": json.RawMessage("false")}).boolean("x", true); err != nil || v {
		t.Fatalf("boolean false: %v %v", v, err)
	}
	if s, present, err := (object{"x": json.RawMessage("null")}).str("x", false); !errors.Is(err, errInvalid) || s != "" || present {
		t.Fatalf("null string: %q %v %v", s, present, err)
	}
	if s, present, err := (object{}).str("x", true); !errors.Is(err, errInvalid) || s != "" || present {
		t.Fatalf("required string: %q %v %v", s, present, err)
	}
	if s, present, err := (object{"x": json.RawMessage(`" Lumen "`)}).str("x", true); err != nil || s != " Lumen " || !present {
		t.Fatalf("raw string changed: %q %v %v", s, present, err)
	}
	if s, err := (object{"x": json.RawMessage("null")}).nullableStr("x"); err != nil || s != nil {
		t.Fatalf("null nullable string: %v %v", s, err)
	}
	if s, err := (object{"x": json.RawMessage("7")}).nullableStr("x"); !errors.Is(err, errInvalid) || s != nil {
		t.Fatalf("numeric nullable string: %v %v", s, err)
	}
	if a, present, err := (object{"x": json.RawMessage("null")}).array("x"); !errors.Is(err, errInvalid) || a != nil || present {
		t.Fatalf("null array: %#v %v %v", a, present, err)
	}
	if a, present, err := (object{"x": json.RawMessage("[]")}).array("x"); err != nil || a == nil || len(a) != 0 || !present {
		t.Fatalf("empty array: %#v %v %v", a, present, err)
	}
}

func TestDirectionSyntaxBeforeGet(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"auto", "en2he", "he2en", "el2ru", "ab-22cd", "en2en"} {
		if !directionSyntax(s) {
			t.Fatalf("canonical direction syntax rejected: %s", s)
		}
	}
	for _, s := range []string{"AUTO", "EN2HE", "el2RU", "en", "en2", "2he", "en2he2ru", "en 2he"} {
		if directionSyntax(s) {
			t.Fatalf("invalid direction syntax accepted: %s", s)
		}
	}
	d := Deps{Store: &faultStore{Store: testStore(t), getErr: errors.New("PRIVATE-7f3a")}, Scanner: scan.New(nil)}
	assertCode(t, call(t, d, "translate", map[string]any{"text": "Lumen", "wordset_id": predictedID(0), "direction": "EL2RU"}), "INVALID_ARGUMENTS", 422)
}

func TestParseWorkBounds(t *testing.T) {
	t.Parallel()
	for _, text := range []string{strings.Repeat("\U0001f600", 2001), strings.Repeat("\u0958", 1001), "\u200b", "a\u0000", "   "} {
		got, err := parseWork(marshal(t, map[string]any{"text": text, "wordset_id": predictedID(0)}), false)
		if !errors.Is(err, errInvalid) || !reflect.DeepEqual(got, workArgs{}) {
			t.Fatalf("invalid work string returned partial output: %#v, %v", got, err)
		}
	}
	for _, raw := range []string{`{"text":"Lumen","translation":null,"wordset_id":"` + predictedID(0) + `"}`, `{"text":"Lumen","wordset_id":"` + predictedID(0) + `"}`} {
		got, err := parseWork([]byte(raw), true)
		if !errors.Is(err, errInvalid) || !reflect.DeepEqual(got, workArgs{}) {
			t.Fatalf("invalid check input returned partial output: %#v, %v", got, err)
		}
	}
	got, err := parseWork(marshal(t, map[string]any{"text": "Lumen", "translation": "", "wordset_id": predictedID(0)}), true)
	if err != nil || got.Translation != "" || got.Direction != "auto" {
		t.Fatalf("blank translation is valid: %#v, %v", got, err)
	}
}

func TestListAndRead(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	ids := []string{}
	for n := 0; n < 201; n++ {
		ids = append(ids, seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1)).ID)
	}
	sort.Strings(ids)
	d := Deps{Store: s, Scanner: scan.New(nil)}
	listed := view(t, call(t, d, "list-wordsets", map[string]any{}))
	rows, ok := listed.Body["wordsets"].([]any)
	if listed.IsError || !ok || len(rows) != 200 || listed.Body["truncated"] != true || len(listed.Body) != 2 {
		t.Fatalf("list truncation shape differs: %#v", listed)
	}
	for i, row := range rows {
		item := row.(map[string]any)
		if len(item) != 6 || item["wordset_id"] != ids[i] || item["entry_count"] != float64(1) || item["created_at"] != float64(fixedNow) || item["expires_at"] != float64(fixedNow+600) || !reflect.DeepEqual(item["languages"], []any{"en", "he"}) || item["job_id"] != "J1" {
			t.Fatalf("list row %d differs: %#v", i, item)
		}
	}
	read := view(t, call(t, d, "read-wordset", map[string]any{"wordset_id": ids[0]}))
	if read.IsError || len(read.Body) != 7 || !reflect.DeepEqual(read.Body["entries"], []any{map[string]any{"en": "Lumen", "he": ht1}}) || read.Body["entry_count"] != float64(1) {
		t.Fatalf("read shape differs: %#v", read)
	}
	stored, err := s.Get(ids[0])
	if err != nil || stored.Pairs[0].A != "Lumen" || stored.Languages != [2]string{"en", "he"} {
		t.Fatalf("list/read changed storage: %#v %v", stored, err)
	}
}

func TestParseMakeErrorsHaveZeroValues(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Dispatch") {
		if c.In.Name != "make-wordset" || c.Name == "lone-surrogate" {
			continue // CheckRaw, not parseMake, owns raw-byte rejection.
		}
		var want resultView
		decode(t, c.Want, &want)
		if !want.IsError || want.Body["error"].(map[string]any)["code"] != "INVALID_ARGUMENTS" {
			continue
		}
		got, err := parseMake([]byte(c.In.Raw))
		if !errors.Is(err, errInvalid) || !reflect.DeepEqual(got, makeArgs{}) {
			t.Fatalf("%s returned partial parse output: %#v, %v", c.Name, got, err)
		}
	}
	got, err := parseMake(marshal(t, map[string]any{"job_id": "J1", "languages": []string{"ru", "EL"}, "entries": []any{map[string]string{"el": gt1, "RU": rt1}}}))
	if err != nil || got.Languages != [2]string{"ru", "el"} || got.Entries[0].A != rt1 || got.Entries[0].B != gt1 {
		t.Fatalf("pair orientation differs: %#v, %v", got, err)
	}
}
