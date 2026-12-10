package tools

import "unicode/utf8"

const MaxArgumentBytes = 131072

// CheckRaw rejects invalid UTF-8 and unpaired UTF-16 escapes, including keys.
func CheckRaw(b []byte) error {
	if !utf8.Valid(b) {
		return errInvalid
	}
	inString := false
	for i := 0; i < len(b); i++ {
		if b[i] == '"' {
			inString = !inString
			continue
		}
		if !inString || b[i] != '\\' || i+1 >= len(b) {
			continue
		}
		i++
		if b[i] != 'u' {
			continue
		}
		u, ok := hexUnit(b[i+1:])
		if !ok {
			// Malformed JSON escapes are left to decodeObject.
			continue
		}
		i += 4
		if u >= 0xdc00 && u <= 0xdfff {
			return errInvalid
		}
		if u < 0xd800 || u > 0xdbff {
			continue
		}
		if i+6 >= len(b) || b[i+1] != '\\' || b[i+2] != 'u' {
			return errInvalid
		}
		low, ok := hexUnit(b[i+3:])
		if !ok || low < 0xdc00 || low > 0xdfff {
			return errInvalid
		}
		i += 6
	}
	return nil
}

func hexUnit(b []byte) (uint16, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var value uint16
	for _, c := range b[:4] {
		value <<= 4
		switch {
		case c >= '0' && c <= '9':
			value |= uint16(c - '0')
		case c >= 'a' && c <= 'f':
			value |= uint16(c-'a') + 10
		case c >= 'A' && c <= 'F':
			value |= uint16(c-'A') + 10
		default:
			return 0, false
		}
	}
	return value, true
}
