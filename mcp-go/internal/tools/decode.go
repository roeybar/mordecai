package tools

import (
	"bytes"
	"encoding/json"
	"strconv"
)

type invalidError string

func (e invalidError) Error() string { return string(e) }

const errInvalid invalidError = "invalid arguments"
const errDependencies invalidError = "tools: store and scanner are required"

type object map[string]json.RawMessage

func decodeObject(raw json.RawMessage, allowed ...string) (object, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return object{}, nil
	}
	if raw[0] != '{' {
		return nil, errInvalid
	}
	var o object
	if json.Unmarshal(raw, &o) != nil {
		return nil, errInvalid
	}
	for key := range o {
		found := false
		for _, name := range allowed {
			if key == name {
				found = true
				break
			}
		}
		if !found {
			return nil, errInvalid
		}
	}
	return o, nil
}

func (o object) str(key string, required bool) (s string, present bool, err error) {
	raw, ok := o[key]
	if !ok {
		if required {
			return "", false, errInvalid
		}
		return "", false, nil
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' || json.Unmarshal(raw, &s) != nil {
		return "", false, errInvalid
	}
	return s, true, nil
}

func (o object) nullableStr(key string) (*string, error) {
	raw, ok := o[key]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	s, _, err := o.str(key, true)
	if err != nil {
		return nil, errInvalid
	}
	return &s, nil
}

func (o object) integer(key string) (v int64, present, null bool, err error) {
	raw, ok := o[key]
	if !ok {
		return 0, false, false, nil
	}
	raw = bytes.TrimSpace(raw)
	if bytes.Equal(raw, []byte("null")) {
		return 0, true, true, nil
	}
	digits := raw
	if len(digits) > 0 && digits[0] == '-' {
		digits = digits[1:]
	}
	if len(digits) == 0 || len(digits) > 1 && digits[0] == '0' {
		return 0, false, false, errInvalid
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false, false, errInvalid
		}
	}
	v, err = strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return 0, false, false, errInvalid
	}
	return v, true, false, nil
}

func (o object) boolean(key string, def bool) (bool, error) {
	raw, ok := o[key]
	if !ok {
		return def, nil
	}
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, errInvalid
	}
}

func (o object) array(key string) ([]json.RawMessage, bool, error) {
	raw, ok := o[key]
	if !ok {
		return nil, false, nil
	}
	raw = bytes.TrimSpace(raw)
	var values []json.RawMessage
	if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &values) != nil {
		return nil, false, errInvalid
	}
	return values, true, nil
}
