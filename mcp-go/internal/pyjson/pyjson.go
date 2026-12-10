// Package pyjson writes JSON as Python's json.dumps(v, ensure_ascii=True, sort_keys=True, separators=(",",":")) (docs/EXPOSITION.md section 2.6; "Differences seen but not decided" 6).
package pyjson

import (
	"encoding/json"
	"sort"
	"strconv"
	"unicode/utf8"
)

// Error is an immutable canonical-JSON error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const (
	ErrUnsupported Error = "pyjson: unsupported value"
	ErrInvalidUTF8 Error = "pyjson: invalid UTF-8"
)

// Canonical encodes the supported Go values as compact, sorted, ASCII JSON.
func Canonical(v any) ([]byte, error) {
	data, err := appendValue(nil, v)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func appendValue(dst []byte, v any) ([]byte, error) {
	switch v := v.(type) {
	case nil:
		return append(dst, "null"...), nil
	case bool:
		return strconv.AppendBool(dst, v), nil
	case int:
		return strconv.AppendInt(dst, int64(v), 10), nil
	case int64:
		return strconv.AppendInt(dst, v, 10), nil
	case json.Number:
		number := string(v)
		i := 0
		if len(number) > 0 && number[0] == '-' {
			i++
		}
		if i == len(number) || number[i] == '0' && i+1 != len(number) {
			return nil, ErrUnsupported
		}
		for ; i < len(number); i++ {
			if number[i] < '0' || number[i] > '9' {
				return nil, ErrUnsupported
			}
		}
		// Python reads the integer -0 as 0 and writes 0, so negative zero is dropped.
		if number == "-0" {
			number = "0"
		}
		return append(dst, number...), nil
	case string:
		return appendString(dst, v)
	case []any:
		// A nil []any still writes [], as Python writes an empty list; it never becomes null.
		dst = append(dst, '[')
		for i, value := range v {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			dst, err = appendValue(dst, value)
			if err != nil {
				return nil, err
			}
		}
		return append(dst, ']'), nil
	case []string:
		values := make([]any, len(v))
		for i, value := range v {
			values[i] = value
		}
		return appendValue(dst, values)
	case map[string]any:
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		dst = append(dst, '{')
		for i, key := range keys {
			if i > 0 {
				dst = append(dst, ',')
			}
			var err error
			dst, err = appendString(dst, key)
			if err != nil {
				return nil, err
			}
			dst = append(dst, ':')
			dst, err = appendValue(dst, v[key])
			if err != nil {
				return nil, err
			}
		}
		return append(dst, '}'), nil
	case map[string]string:
		values := make(map[string]any, len(v))
		for key, value := range v {
			values[key] = value
		}
		return appendValue(dst, values)
	default:
		return nil, ErrUnsupported
	}
}

func appendString(dst []byte, s string) ([]byte, error) {
	if !utf8.ValidString(s) {
		return nil, ErrInvalidUTF8
	}
	dst = append(dst, '"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			dst = append(dst, '\\', byte(r))
		case '\b':
			dst = append(dst, '\\', 'b')
		case '\f':
			dst = append(dst, '\\', 'f')
		case '\n':
			dst = append(dst, '\\', 'n')
		case '\r':
			dst = append(dst, '\\', 'r')
		case '\t':
			dst = append(dst, '\\', 't')
		default:
			if r >= 0x20 && r <= 0x7e {
				dst = append(dst, byte(r))
			} else if r <= 0xffff {
				dst = appendEscape(dst, r)
			} else {
				r -= 0x10000
				dst = appendEscape(dst, 0xd800+(r>>10))
				dst = appendEscape(dst, 0xdc00+(r&0x3ff))
			}
		}
	}
	return append(dst, '"'), nil
}

func appendEscape(dst []byte, r rune) []byte {
	const hex = "0123456789abcdef"
	return append(dst, '\\', 'u', hex[(r>>12)&15], hex[(r>>8)&15], hex[(r>>4)&15], hex[r&15])
}
