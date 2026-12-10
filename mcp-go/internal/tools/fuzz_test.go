package tools

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func hasReplacement(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.ContainsRune(v, utf8.RuneError)
	case []any:
		for _, item := range v {
			if hasReplacement(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range v {
			if strings.ContainsRune(key, utf8.RuneError) || hasReplacement(item) {
				return true
			}
		}
	}
	return false
}

func FuzzCheckRaw(f *testing.F) {
	f.Fuzz(func(t *testing.T, raw []byte) {
		// A panic fails this fuzz input; CheckRaw must never panic.
		err := CheckRaw(raw)
		if err != nil {
			if !errors.Is(err, errInvalid) || err.Error() != "invalid arguments" {
				t.Fatal("raw check returned a non-fixed error")
			}
			return
		}
		var decoded any
		if json.Unmarshal(raw, &decoded) != nil {
			return // CheckRaw does not judge JSON syntax; decodeObject rejects malformed JSON later.
		}
		lower := strings.ToLower(string(raw))
		if hasReplacement(decoded) && !strings.Contains(lower, `\ufffd`) && !strings.ContainsRune(string(raw), utf8.RuneError) {
			t.Fatal("accepted raw input introduced a replacement character")
		}
	})
}
