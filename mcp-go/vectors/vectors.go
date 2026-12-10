// Package vectors loads the reference vectors generated from the Python reference (docs/EXPOSITION.md, header and sections 1-7) for the owner packages' tests.
package vectors

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Case is one input and expected result from the Python reference.
type Case struct {
	ID, Kind       string
	Args, Expected json.RawMessage
}

// Error is an immutable loader error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const (
	ErrManifest Error = "vectors: manifest invalid"
	ErrRecord   Error = "vectors: record invalid"
	ErrCount    Error = "vectors: count differs from manifest"
)

// RulesASCII applies to Python rules text the substitution the Go copy uses:
// the Go rules text is ASCII, so U+2192 becomes "->" and U+2014 becomes " - ".
func RulesASCII(s string) string {
	s = strings.ReplaceAll(s, "\u2192", "->")
	s = strings.ReplaceAll(s, " \u2014 ", " - ")
	return strings.ReplaceAll(s, "\u2014", " - ")
}

type manifest struct {
	Schema          string         `json:"schema"`
	Python          string         `json:"python"`
	Unidata         string         `json:"unidata"`
	SourceCommit    string         `json:"source_commit"`
	GeneratorSHA256 string         `json:"generator_sha256"`
	Images          images         `json:"images"`
	Counts          map[string]int `json:"counts"`
}

type images struct {
	API     string `json:"api"`
	Adapter string `json:"adapter"`
}

type record struct {
	Schema          string          `json:"schema"`
	Python          string          `json:"python"`
	Unidata         string          `json:"unidata"`
	SourceCommit    string          `json:"source_commit"`
	GeneratorSHA256 string          `json:"generator_sha256"`
	Kind            string          `json:"kind"`
	ID              string          `json:"id"`
	Args            json.RawMessage `json:"args"`
	Expected        json.RawMessage `json:"expected"`
}

// Owners returns a fresh kind-to-owner table.
func Owners() map[string]string {
	return map[string]string{
		"sweep_text": "internal/textnorm", "nfc_sequence": "internal/textnorm",
		"sweep_control": "internal/wordset", "contains_lock": "internal/lockmatch",
		"detect_direction": "internal/lockmatch", "check_locks": "internal/lockmatch",
		"normalize": "internal/wordset", "validate_string": "internal/wordset",
		"normalized_pairs": "internal/wordset", "prompt_block": "internal/wordset",
		"py_json": "internal/pyjson", "rules_text": "internal/rules",
		"scan_list": "internal/scan", "scan_en": "internal/scan",
		"scan_he": "internal/scan", "scan_check": "internal/scan",
		"tool_make": "internal/tools", "tool_prepare": "internal/tools",
		"tool_check": "internal/tools", "tool_repair": "internal/tools",
		"adapter": "internal/tools",
	}
}

func strictJSON(data []byte, target any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return ErrRecord
	}
	return nil
}

func readManifest(root string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(root, "MANIFEST.json"))
	if err != nil || strictJSON(data, &m) != nil || m.Schema != "mordecai-vectors/1" ||
		m.Python != "3.12.13" || m.Unidata != "15.0.0" || len(m.SourceCommit) != 40 {
		return manifest{}, ErrManifest
	}
	if _, err := hex.DecodeString(m.SourceCommit); err != nil {
		return manifest{}, ErrManifest
	}
	return m, nil
}

func scanLoneSurrogate(data []byte) error {
	for i := 0; i < len(data); {
		if data[i] != '\\' {
			i++
			continue
		}
		if i+1 >= len(data) {
			return ErrRecord
		}
		if data[i+1] != 'u' {
			i += 2
			continue
		}
		if i+6 > len(data) {
			return ErrRecord
		}
		unit, err := hex.DecodeString(string(data[i+2 : i+6]))
		if err != nil {
			return ErrRecord
		}
		value := uint16(unit[0])<<8 | uint16(unit[1])
		i += 6
		if value >= 0xdc00 && value <= 0xdfff {
			return ErrRecord
		}
		if value < 0xd800 || value > 0xdbff {
			continue
		}
		if i+6 > len(data) || data[i] != '\\' || data[i+1] != 'u' {
			return ErrRecord
		}
		unit, err = hex.DecodeString(string(data[i+2 : i+6]))
		if err != nil {
			return ErrRecord
		}
		value = uint16(unit[0])<<8 | uint16(unit[1])
		if value < 0xdc00 || value > 0xdfff {
			return ErrRecord
		}
		i += 6
	}
	return nil
}

// Read loads a kind, validating its manifest, records and count.
func Read(root, kind string) ([]Case, error) {
	m, err := readManifest(root)
	if err != nil {
		return nil, err
	}
	if m.Counts[kind] <= 0 {
		return nil, ErrCount
	}
	if kind == "" || strings.ContainsAny(kind, "/\\") || kind == "." || kind == ".." {
		return nil, ErrRecord
	}
	files, err := filepath.Glob(filepath.Join(root, kind, "*.json"))
	if err != nil {
		return nil, ErrRecord
	}
	result := []Case{}
	seen := map[string]bool{}
	for _, name := range files {
		file, err := os.Open(name)
		if err != nil {
			return nil, ErrRecord
		}
		data, readErr := io.ReadAll(io.LimitReader(file, 1048577))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || len(data) > 1048576 {
			return nil, ErrRecord
		}
		for _, b := range data {
			if b > 127 {
				return nil, ErrRecord
			}
		}
		var r record
		if scanLoneSurrogate(data) != nil || strictJSON(data, &r) != nil ||
			r.Schema != "mordecai-vector/1" || r.Python != m.Python || r.Unidata != m.Unidata ||
			r.SourceCommit != m.SourceCommit || r.GeneratorSHA256 != m.GeneratorSHA256 ||
			r.Kind != kind || r.ID == "" || seen[r.ID] || len(r.Args) == 0 || len(r.Expected) == 0 {
			return nil, ErrRecord
		}
		seen[r.ID] = true
		result = append(result, Case{ID: r.ID, Kind: r.Kind, Args: r.Args, Expected: r.Expected})
	}
	if len(result) != m.Counts[kind] || len(result) == 0 {
		return nil, ErrCount
	}
	return result, nil
}

// ReadAdapter returns the adapter's validation verdict for one tool record.
func ReadAdapter(root, id string) (bool, error) {
	cases, err := Read(root, "adapter")
	if err != nil {
		return false, err
	}
	for _, c := range cases {
		if c.ID == id {
			var verdict struct {
				Accept *bool `json:"accept"`
			}
			if strictJSON(c.Expected, &verdict) != nil || verdict.Accept == nil {
				return false, ErrRecord
			}
			return *verdict.Accept, nil
		}
	}
	return false, ErrRecord
}

// Load loads a kind or fails the calling test.
func Load(t testing.TB, root, kind string) []Case {
	t.Helper()
	cases, err := Read(root, kind)
	if err != nil {
		t.Fatal(err)
	}
	return cases
}

// Owned returns sorted kinds owned by one package, checking each kind.
func Owned(t testing.TB, root, owner string) []string {
	t.Helper()
	kinds := []string{}
	for kind, pkg := range Owners() {
		if pkg == owner {
			kinds = append(kinds, kind)
		}
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		Load(t, root, kind)
	}
	return kinds
}

// Adapter returns a validation verdict or fails the calling test.
func Adapter(t testing.TB, root, id string) bool {
	t.Helper()
	accept, err := ReadAdapter(root, id)
	if err != nil {
		t.Fatal(err)
	}
	return accept
}
