package pyjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
	"unicode/utf8"
)

type canonicalInput struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
}

type canonicalOutput struct {
	Text string `json:"text"`
	Nil  bool   `json:"nil"`
}

func useNumbers(t *testing.T, data []byte) any {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var value any
	if err := d.Decode(&value); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing JSON: %v", err)
	}
	return value
}

func canonicalValue(t *testing.T, in canonicalInput, invalid []byte) any {
	t.Helper()
	switch in.Type {
	case "json":
		return useNumbers(t, in.Value)
	case "int":
		var value int
		decode(t, in.Value, &value)
		return value
	case "int64":
		var value int64
		decode(t, in.Value, &value)
		return value
	case "number":
		var value string
		decode(t, in.Value, &value)
		return json.Number(value)
	case "strings":
		var value []string
		decode(t, in.Value, &value)
		return value
	case "string-map":
		var value map[string]string
		decode(t, in.Value, &value)
		return value
	case "float64":
		var value float64
		decode(t, in.Value, &value)
		return value
	case "int-map":
		var value map[int]string
		decode(t, in.Value, &value)
		return value
	case "invalid-string":
		return string(invalid)
	case "invalid-key":
		return map[string]any{string(invalid): "Lumen"}
	case "invalid-nested":
		return []any{"Lumen", string(invalid)}
	default:
		t.Fatalf("unknown canonical input type %q", in.Type)
		return nil
	}
}

func TestCanonical(t *testing.T) {
	t.Parallel()
	contract(t, "Canonical", func(in canonicalInput, invalid []byte) (canonicalOutput, error) {
		data, err := Canonical(canonicalValue(t, in, invalid))
		return canonicalOutput{Text: string(data), Nil: data == nil}, err
	})
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestCanonicalErrors(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		value any
		err   error
	}{
		{"float", 1.5, ErrUnsupported},
		{"map-key", map[int]string{1: "Lumen"}, ErrUnsupported},
		{"invalid-utf8", "\xff", ErrInvalidUTF8},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := Canonical(c.value)
			if !errors.Is(err, c.err) || got != nil {
				t.Fatalf("output=%v error=%v, want nil and %v", got, err, c.err)
			}
		})
	}
}

func TestInputUnchanged(t *testing.T) {
	t.Parallel()
	in := map[string]any{"z": []any{map[string]any{"b": "<>&"}}, "a": []string{"Lumen", "Zorvak"}}
	before := map[string]any{"z": []any{map[string]any{"b": "<>&"}}, "a": []string{"Lumen", "Zorvak"}}
	if _, err := Canonical(in); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("Canonical changed caller-owned inputs")
	}
}

func FuzzCanonicalString(f *testing.F) {
	f.Fuzz(func(t *testing.T, s string) {
		got, err := Canonical(s)
		if !utf8.ValidString(s) {
			if !errors.Is(err, ErrInvalidUTF8) || got != nil {
				t.Fatal("invalid UTF-8 must return nil and ErrInvalidUTF8")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range got {
			if b > 127 {
				t.Fatal("output is not ASCII")
			}
		}
		var decoded string
		if err := json.Unmarshal(got, &decoded); err != nil || decoded != s {
			t.Fatalf("string did not round-trip: %v", err)
		}
	})
}

func TestFuzzCorpora(t *testing.T) {
	t.Parallel()
	checkFuzzCorpora(t, []string{"FuzzCanonicalString"})
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{"Canonical": true, "Error": true})
}
