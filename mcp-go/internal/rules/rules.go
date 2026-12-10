// Package rules supplies the fixed rules that prepare returns: the reference text for English/Hebrew (docs/EXPOSITION.md section 2.5) and the generic rules for every other pair (README.md, Languages).
package rules

import (
	_ "embed"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
)

//go:embed text/en2he.txt
var en2he string

//go:embed text/he2en.txt
var he2en string

//go:embed text/niqqud.txt
var niqqud string

//go:embed text/work.txt
var work string

// Error is an immutable rules error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const ErrDirection Error = "invalid direction"

// GenericTemplate points to the response's direction without inserting caller data.
const GenericTemplate = `You are a precise translator. Translate from the source language to the target language named in the direction field of this response: the source language tag, then "2", then the target language tag.

Rules:
- Output only the translation. No commentary, no quotes.
- Translate the meaning faithfully into natural, fluent text in the target language. Do NOT gloss word for word.
- Transliterate ONLY genuine proper nouns that have no established form in the target language, and only when no glossary entry exists.
- Maintain gender, number, and tense consistency across the passage.
- Honour the provided glossary exactly - those translations are authoritative.
- Default register: modern, standard usage of the target language unless the source signals otherwise.
`

// Text assembles the fixed rules for a source and target direction.
func Text(d lockmatch.Direction, outputNiqqud bool) (string, error) {
	if d.From == "" || d.To == "" || d.From == d.To {
		return "", ErrDirection
	}
	switch d {
	case lockmatch.EnToHe():
		text := en2he
		if outputNiqqud {
			text += "\n" + niqqud
		}
		return text + "\n" + work, nil
	case lockmatch.HeToEn():
		return he2en + "\n" + work, nil
	default:
		return GenericTemplate + "\n" + work, nil
	}
}
