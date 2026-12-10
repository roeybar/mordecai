package tools

import (
	"encoding/json"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type makeArgs struct {
	JobID       string
	Languages   [2]string
	Entries     []lockmatch.Pair
	ExpiresIn   int64
	Correlation *string
}

type workArgs struct {
	Text, Translation, WordsetID, Direction string
	Context, Domain, Correlation            *string
	OutputNiqqud                            bool
}

func parseMake(raw json.RawMessage) (makeArgs, error) {
	o, err := decodeObject(raw, "job_id", "languages", "entries", "expires_in", "correlation_id")
	if err != nil {
		return makeArgs{}, errInvalid
	}
	jobID, _, err := o.str("job_id", true)
	if err != nil || !validField(jobID, 128, false, wordset.Normalize) {
		return makeArgs{}, errInvalid
	}
	langs := [2]string{"en", "he"}
	values, present, err := o.array("languages")
	if err != nil {
		return makeArgs{}, errInvalid
	}
	if present {
		if len(values) != 2 {
			return makeArgs{}, errInvalid
		}
		for i, value := range values {
			lang, _, err := (object{"language": value}).str("language", true)
			if err != nil {
				return makeArgs{}, errInvalid
			}
			langs[i] = lang
		}
		langs, err = wordset.LangPair(langs[0], langs[1])
		if err != nil {
			return makeArgs{}, errInvalid
		}
	}
	values, present, err = o.array("entries")
	if err != nil || !present || len(values) < 1 || len(values) > 100 {
		return makeArgs{}, errInvalid
	}
	entries := make([]lockmatch.Pair, 0, len(values))
	for _, value := range values {
		var entry object
		if json.Unmarshal(value, &entry) != nil || len(entry) != 2 {
			return makeArgs{}, errInvalid
		}
		var pair lockmatch.Pair
		var seen [2]bool
		for key := range entry {
			lang, err := textnorm.CanonLang(key)
			if err != nil {
				return makeArgs{}, errInvalid
			}
			text, _, err := entry.str(key, true)
			if err != nil {
				return makeArgs{}, errInvalid
			}
			switch lang {
			case langs[0]:
				if seen[0] {
					return makeArgs{}, errInvalid
				}
				seen[0], pair.A = true, text
			case langs[1]:
				if seen[1] {
					return makeArgs{}, errInvalid
				}
				seen[1], pair.B = true, text
			default:
				return makeArgs{}, errInvalid
			}
		}
		if !seen[0] || !seen[1] {
			return makeArgs{}, errInvalid
		}
		entries = append(entries, pair)
	}
	expires, present, null, err := o.integer("expires_in")
	if err != nil || null {
		return makeArgs{}, errInvalid
	}
	if !present {
		expires = 86400
	}
	if expires < 60 || expires > 604800 {
		return makeArgs{}, errInvalid
	}
	correlation, err := optionalField(o, "correlation_id", 512, wordset.Normalize)
	if err != nil {
		return makeArgs{}, errInvalid
	}
	// The adapter validates normalised pairs but forwards the raw values.
	// Store.Create performs the API's normalisation after the raw/NFC gate.
	if _, err := wordset.NormalizedPairs(langs, entries); err != nil {
		return makeArgs{}, errInvalid
	}
	return makeArgs{JobID: jobID, Languages: langs, Entries: entries, ExpiresIn: expires, Correlation: correlation}, nil
}

func parseWork(raw json.RawMessage, check bool) (workArgs, error) {
	allowed := []string{"text", "wordset_id", "direction", "context", "domain", "output_niqqud", "correlation_id"}
	if check {
		allowed = []string{"text", "translation", "wordset_id", "direction", "correlation_id"}
	}
	o, err := decodeObject(raw, allowed...)
	if err != nil {
		return workArgs{}, errInvalid
	}
	var a workArgs
	a.Text, _, err = o.str("text", true)
	if err != nil || !validField(a.Text, 2000, false, textnorm.NFC) {
		return workArgs{}, errInvalid
	}
	a.WordsetID, _, err = o.str("wordset_id", true)
	if err != nil || !wordset.ValidID(a.WordsetID) {
		return workArgs{}, errInvalid
	}
	direction, present, err := o.str("direction", false)
	if err != nil {
		return workArgs{}, errInvalid
	}
	if !present {
		direction = "auto"
	}
	if !directionSyntax(direction) {
		return workArgs{}, errInvalid
	}
	a.Direction = direction
	a.Correlation, err = optionalField(o, "correlation_id", 512, textnorm.NFC)
	if err != nil {
		return workArgs{}, errInvalid
	}
	if check {
		a.Translation, _, err = o.str("translation", true)
		if err != nil || !validField(a.Translation, 2000, true, textnorm.NFC) {
			return workArgs{}, errInvalid
		}
	} else {
		a.Context, err = optionalField(o, "context", 2000, textnorm.NFC)
		if err != nil {
			return workArgs{}, errInvalid
		}
		a.Domain, err = optionalField(o, "domain", 128, textnorm.NFC)
		if err != nil {
			return workArgs{}, errInvalid
		}
		a.OutputNiqqud, err = o.boolean("output_niqqud", true)
		if err != nil {
			return workArgs{}, errInvalid
		}
	}
	return a, nil
}

func parseRead(raw json.RawMessage) (string, error) {
	o, err := decodeObject(raw, "wordset_id")
	if err != nil {
		return "", errInvalid
	}
	id, _, err := o.str("wordset_id", true)
	if err != nil || !wordset.ValidID(id) {
		return "", errInvalid
	}
	return id, nil
}

func parseList(raw json.RawMessage) error {
	_, err := decodeObject(raw)
	return err
}

func directionSyntax(s string) bool {
	if s == "auto" {
		return true
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '2' {
			continue
		}
		left, leftErr := textnorm.CanonLang(s[:i])
		right, rightErr := textnorm.CanonLang(s[i+1:])
		if leftErr == nil && rightErr == nil && left == s[:i] && right == s[i+1:] {
			return true
		}
	}
	return false
}

func validField(s string, limit int, allowEmpty bool, normalize func(string) string) bool {
	return wordset.ValidateString(s, limit, allowEmpty) == nil &&
		wordset.ValidateString(normalize(s), limit, allowEmpty) == nil
}

func optionalField(o object, key string, limit int, normalize func(string) string) (*string, error) {
	value, err := o.nullableStr(key)
	if err != nil || value != nil && !validField(*value, limit, true, normalize) {
		return nil, errInvalid
	}
	return value, nil
}
