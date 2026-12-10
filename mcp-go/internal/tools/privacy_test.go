package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/scan"
)

func assertPrivateError(t *testing.T, rBytes []byte, marker string) {
	t.Helper()
	// Check literal UTF-8 and the ASCII JSON escape representation.
	escaped := strconv.QuoteToASCII(marker)
	escaped = escaped[1 : len(escaped)-1]
	if bytes.Contains(rBytes, []byte(marker)) || bytes.Contains(rBytes, []byte(escaped)) {
		t.Fatal("tool error echoed a private marker")
	}
}

func TestNoEcho(t *testing.T) {
	t.Parallel()
	for _, marker := range []string{"PRIVATE-7f3a", "\u05e1\u05d5\u05d3-7f3a"} {
		for _, tool := range []string{"make-wordset", "translate", "check-translation", "list-wordsets", "read-wordset"} {
			t.Run(tool+"/"+marker, func(t *testing.T) {
				t.Parallel()
				s := testStore(t)
				w := seed(t, s, input([2]string{"en", "he"}, "Lumen", ht1))
				d := Deps{Store: s, Scanner: scanner(t, []listInput{{Lang: "en", Category: "synthetic", Lines: []string{"zorvak"}}})}
				fields := map[string][]string{
					"make-wordset":      {"job_id", "languages", "entry-key", "entry-en", "entry-he", "expires_in", "correlation_id"},
					"translate":         {"text", "wordset_id", "direction", "context", "domain", "output_niqqud", "correlation_id"},
					"check-translation": {"text", "translation", "wordset_id", "direction", "correlation_id"},
					"list-wordsets":     {},
					"read-wordset":      {"wordset_id"},
				}
				base := func() map[string]any {
					switch tool {
					case "make-wordset":
						return map[string]any{"job_id": "J1", "entries": []any{map[string]string{"en": "Lumen", "he": ht1}}, "expires_in": 600}
					case "translate":
						return map[string]any{"text": "Lumen", "wordset_id": w.ID, "direction": "en2he"}
					case "check-translation":
						return map[string]any{"text": "Lumen", "translation": ht1, "wordset_id": w.ID, "direction": "en2he"}
					case "read-wordset":
						return map[string]any{"wordset_id": w.ID}
					default:
						return map[string]any{}
					}
				}
				for _, field := range fields[tool] {
					body := base()
					if tool == "make-wordset" {
						body["expires_in"] = true // Invalid sibling; never a successful echo.
					} else if tool == "translate" || tool == "check-translation" {
						body["direction"] = nil
					}
					switch field {
					case "entry-key":
						body["entries"] = []any{map[string]string{marker: "Lumen", "he": ht1}}
					case "entry-en":
						body["entries"] = []any{map[string]string{"en": marker, "he": ht1}}
					case "entry-he":
						body["entries"] = []any{map[string]string{"en": "Lumen", "he": marker}}
					case "languages":
						body[field] = []string{"en", marker}
					default:
						body[field] = marker
					}
					r := call(t, d, tool, body)
					assertCode(t, r, "INVALID_ARGUMENTS", 422)
					assertPrivateError(t, marshal(t, r), marker)
				}
				unknown := base()
				unknown[marker] = marker
				r := call(t, d, tool, unknown)
				assertCode(t, r, "INVALID_ARGUMENTS", 422)
				assertPrivateError(t, marshal(t, r), marker)
				// Both key and value pass through CheckRaw before any SDK decoder.
				for _, raw := range []string{
					fmt.Sprintf(`{%q:"\ud800"}`, marker),
					fmt.Sprintf(`{"%s\ud800":"Lumen"}`, marker),
				} {
					r, err := Dispatch(t.Context(), d, tool, []byte(raw))
					if err != nil {
						t.Fatal(err)
					}
					assertCode(t, r, "INVALID_ARGUMENTS", 422)
					assertPrivateError(t, marshal(t, r), marker)
				}
				body := base()
				switch tool {
				case "make-wordset":
					body["job_id"] = "zorvak " + marker
				case "translate", "check-translation":
					body["text"] = "zorvak " + marker
				default:
					in := input([2]string{"en", "he"}, "Lumen", ht1)
					in.JobID = "zorvak " + marker
					blocked := seed(t, s, in)
					if tool == "read-wordset" {
						body["wordset_id"] = blocked.ID
					}
				}
				r = call(t, d, tool, body)
				assertCode(t, r, "CONTENT_REJECTED", 422)
				assertPrivateError(t, marshal(t, r), marker)
			})
		}
	}
}

func TestNoEchoStoredPairs(t *testing.T) {
	t.Parallel()
	for _, tool := range []string{"translate", "check-translation", "read-wordset"} {
		s := testStore(t)
		w := seed(t, s, input([2]string{"en", "he"}, "zorvak PRIVATE-7f3a", ht1))
		d := Deps{Store: s, Scanner: scanner(t, []listInput{{Lang: "en", Category: "synthetic", Lines: []string{"zorvak"}}})}
		body := map[string]any{"wordset_id": w.ID}
		if tool != "read-wordset" {
			body["text"], body["direction"] = "Lumen", "en2he"
		}
		if tool == "check-translation" {
			body["translation"] = ""
		}
		r := call(t, d, tool, body)
		assertCode(t, r, "CONTENT_REJECTED", 422)
		assertPrivateError(t, marshal(t, r), "PRIVATE-7f3a")
	}
}

func TestFilterOffIsFullyOff(t *testing.T) {
	t.Parallel()
	s := testStore(t)
	on := Deps{Store: s, Scanner: scanner(t, []listInput{{Lang: "en", Category: "synthetic", Lines: []string{"zorvak"}}})}
	off := Deps{Store: s, Scanner: scan.New(nil)}
	makeBody := map[string]any{"job_id": "zorvak", "entries": []any{map[string]string{"en": "zorvak", "he": ht1}}}
	assertCode(t, call(t, on, "make-wordset", makeBody), "CONTENT_REJECTED", 422)
	made := view(t, call(t, off, "make-wordset", makeBody))
	if made.IsError {
		t.Fatal("off rejected make")
	}
	id := made.Body["wordset_id"].(string)
	for _, tool := range []string{"translate", "check-translation", "read-wordset", "list-wordsets"} {
		args := map[string]any{}
		if tool != "list-wordsets" {
			args["wordset_id"] = id
		}
		if tool == "translate" || tool == "check-translation" {
			args["text"], args["direction"] = "zorvak", "en2he"
		}
		if tool == "check-translation" {
			args["translation"] = ht1
		}
		assertCode(t, call(t, on, tool, args), "CONTENT_REJECTED", 422)
		if view(t, call(t, off, tool, args)).IsError {
			t.Fatalf("off rejected %s", tool)
		}
	}
}

type observedScanner struct {
	Scanner
	seen []string
}

func (s *observedScanner) Rejects(v string) bool {
	s.seen = append(s.seen, v)
	return s.Scanner.Rejects(v)
}

func TestGateRawBeforeNormalized(t *testing.T) {
	t.Parallel()
	s := &observedScanner{Scanner: scan.New(nil)}
	raw := []string{" Lumen ", " Absentix "}
	if gate(s, raw, strings.TrimSpace) {
		t.Fatal("empty filter rejected")
	}
	if !reflect.DeepEqual(s.seen, []string{" Lumen ", " Absentix ", "Lumen", "Absentix"}) {
		t.Fatalf("gate pass order=%q", s.seen)
	}
	// Synthetic edge case: an English list holding the composed Greek gt1 distinguishes raw and NFC passes.
	s = &observedScanner{Scanner: scanner(t, []listInput{{Lang: "en", Category: "synthetic", Lines: []string{gt1}}})}
	decomposed := "\u03b6\u03bf\u03c1\u03b2\u03b1\u0301\u03ba"
	if s.Scanner.Rejects(decomposed) {
		t.Fatal("synthetic NFC-only fixture unexpectedly hits raw")
	}
	// The supplied second function models this one canonical equivalent; gate
	// itself must order the passes and invoke the caller's function.
	if !gate(s, []string{decomposed, "Lumen"}, func(v string) string { return strings.ReplaceAll(v, "\u03b1\u0301", "\u03ac") }) {
		t.Fatal("gate missed the NFC pass")
	}
	if !reflect.DeepEqual(s.seen, []string{decomposed, "Lumen", gt1}) {
		t.Fatalf("NFC hit preceded the complete raw pass: %q", s.seen)
	}
}

func TestParseMakePreservesRawAndCreateNormalizes(t *testing.T) {
	t.Parallel()
	raw := marshal(t, map[string]any{"job_id": " J1 ", "entries": []any{map[string]string{"EN": " Lumen ", "HE": " " + ht1 + " "}}, "correlation_id": " Lumen "})
	args, err := parseMake(raw)
	if err != nil {
		t.Fatal(err)
	}
	if args.JobID != " J1 " || args.Correlation == nil || *args.Correlation != " Lumen " || args.Entries[0].A != " Lumen " || args.Entries[0].B != " "+ht1+" " || args.Languages != [2]string{"en", "he"} || args.ExpiresIn != 86400 {
		t.Fatalf("parseMake changed raw strings or defaults: %#v", args)
	}
	s := testStore(t)
	r, err := Dispatch(t.Context(), Deps{Store: s, Scanner: scan.New(nil)}, "make-wordset", raw)
	if err != nil {
		t.Fatal(err)
	}
	made := view(t, r)
	if made.IsError || made.Body["job_id"] != "J1" {
		t.Fatalf("normalised make output: %#v", made)
	}
	w, err := s.Get(made.Body["wordset_id"].(string))
	if err != nil || w.Pairs[0].A != "Lumen" || w.Pairs[0].B != ht1 {
		t.Fatalf("normalised stored pairs: %#v, %v", w, err)
	}
	var decoded map[string]json.RawMessage
	decode(t, raw, &decoded)
	if string(decoded["job_id"]) != `" J1 "` {
		t.Fatal("caller raw arguments changed")
	}
}
