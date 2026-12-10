// Package wordset implements wordset validation, normalisation and the prompt block of the reference for English/Hebrew, extended to language-tagged pairs (docs/EXPOSITION.md sections 1.1-1.5 and 2.6).
package wordset

import (
	"encoding/hex"
	"slices"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
)

// Wordset holds one normalised, expiring set of language-tagged pairs.
type Wordset struct {
	ID, JobID            string
	Languages            [2]string
	CreatedAt, ExpiresAt int64
	Pairs                []lockmatch.Pair
}

// CreateInput supplies user values and an explicit expiry interval.
type CreateInput struct {
	JobID     string
	Languages [2]string
	Entries   []lockmatch.Pair
	ExpiresIn int64
}

// NewID returns ws_ followed by the lowercase hexadecimal entropy bytes.
func NewID(random [16]byte) string { return "ws_" + hex.EncodeToString(random[:]) }

// ValidID checks the exact wordset identifier grammar.
func ValidID(id string) bool {
	if len(id) != 35 || id[:3] != "ws_" {
		return false
	}
	for i := 3; i < len(id); i++ {
		if !(id[i] >= '0' && id[i] <= '9' || id[i] >= 'a' && id[i] <= 'f') {
			return false
		}
	}
	return true
}

// Create validates and normalises a wordset using supplied time and ID.
func Create(in CreateInput, now int64, id string) (Wordset, error) {
	langs, err := LangPair(in.Languages[0], in.Languages[1])
	if err != nil {
		return Wordset{}, err
	}
	if err := ValidateString(in.JobID, JobIDLimit, false); err != nil {
		return Wordset{}, err
	}
	jobID := Normalize(in.JobID)
	if err := ValidateString(jobID, JobIDLimit, false); err != nil {
		return Wordset{}, err
	}
	if in.ExpiresIn < MinExpiresIn || in.ExpiresIn > MaxExpiresIn {
		return Wordset{}, ErrExpiryRange
	}
	pairs, err := NormalizedPairs(langs, in.Entries)
	if err != nil {
		return Wordset{}, err
	}
	return Wordset{
		ID:        id,
		JobID:     jobID,
		Languages: langs,
		CreatedAt: now,
		ExpiresAt: now + in.ExpiresIn,
		Pairs:     pairs,
	}, nil
}

// Verify checks stored fields without changing them.
func Verify(w Wordset) error {
	if !ValidID(w.ID) {
		return ErrCorrupt
	}
	langs, err := LangPair(w.Languages[0], w.Languages[1])
	if err != nil || langs != w.Languages {
		return ErrCorrupt
	}
	if ValidateString(w.JobID, JobIDLimit, false) != nil || Normalize(w.JobID) != w.JobID {
		return ErrCorrupt
	}
	pairs, err := NormalizedPairs(w.Languages, w.Pairs)
	if err != nil || !slices.Equal(pairs, w.Pairs) {
		return ErrCorrupt
	}
	if w.ExpiresAt <= w.CreatedAt {
		return ErrCorrupt
	}
	return nil
}

// Live reports whether now precedes the expiry boundary.
func (w Wordset) Live(now int64) bool { return now < w.ExpiresAt }
