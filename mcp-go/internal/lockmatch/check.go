package lockmatch

import (
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/textnorm"
)

// Status reports whether a target lock landed in the translation.
type Status string

const (
	Landed  Status = "landed"
	Missing Status = "missing"
)

// Entry is the check result for one lock in stored order.
type Entry struct {
	Index         int    `json:"index"`
	SourcePresent bool   `json:"source_present"`
	Status        Status `json:"status"`
}

// Result includes every lock, including locks absent from the source.
type Result struct {
	Entries           []Entry `json:"entries"`
	Landed            int     `json:"landed"`
	Missing           int     `json:"missing"`
	ApplicableMissing []int   `json:"applicable_missing"`
}

// Check checks source presence and target landing independently for every lock.
func Check(source, translation string, locks []Lock) (Result, error) {
	if !utf8.ValidString(source) || !utf8.ValidString(translation) {
		return Result{}, ErrInvalidText
	}
	for _, lock := range locks {
		if !utf8.ValidString(lock.Source.Term) || !utf8.ValidString(lock.Target.Term) {
			return Result{}, ErrInvalidText
		}
	}
	prepSource := map[string]string{}
	prepTranslation := map[string]string{}
	result := Result{Entries: make([]Entry, 0, len(locks)), ApplicableMissing: []int{}}
	for i, lock := range locks {
		sp := textnorm.Lookup(lock.Source.Lang)
		tp := textnorm.Lookup(lock.Target.Lang)
		s, ok := prepSource[sp.Code]
		if !ok {
			s = prepareText(source, sp)
			prepSource[sp.Code] = s
		}
		translationText, ok := prepTranslation[tp.Code]
		if !ok {
			translationText = prepareText(translation, tp)
			prepTranslation[tp.Code] = translationText
		}
		entry := Entry{Index: i, SourcePresent: findLock(s, planTerm(lock.Source.Term, sp)), Status: Missing}
		if findLock(translationText, planTerm(lock.Target.Term, tp)) {
			entry.Status = Landed
			result.Landed++
		} else {
			result.Missing++
			if entry.SourcePresent {
				result.ApplicableMissing = append(result.ApplicableMissing, i)
			}
		}
		result.Entries = append(result.Entries, entry)
	}
	return result, nil
}
