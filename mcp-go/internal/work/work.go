// Package work assembles the prepare and check results for any language pair (docs/EXPOSITION.md sections 2.3, 2.7, 4.2-4.3 and 5).
package work

import (
	"errors"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/rules"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

// Error is an immutable work error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const ErrDirection Error = "invalid direction"

// ResolveDirection resolves auto or an explicit name against the stored languages.
func ResolveDirection(requested string, langs [2]string, text string) (lockmatch.Direction, error) {
	if requested == "auto" {
		d, err := lockmatch.ResolveDirection(lockmatch.Request{Auto: true}, langs, text)
		if err != nil {
			return lockmatch.Direction{}, ErrDirection
		}
		return d, nil
	}
	d, err := wordset.ParseDirection(requested, langs)
	if err != nil {
		return lockmatch.Direction{}, ErrDirection
	}
	return d, nil
}

// Source retains the caller's raw text and optional context and domain.
type Source struct {
	Text    string  `json:"text"`
	Context *string `json:"context"`
	Domain  *string `json:"domain"`
}

// PrepareInput supplies caller data and an already resolved direction.
type PrepareInput struct {
	Text            string
	Context, Domain *string
	Direction       lockmatch.Direction
	OutputNiqqud    bool
}

// Prepared supplies fixed rules and private locked terms for the calling session.
type Prepared struct {
	WordsetID          string `json:"wordset_id"`
	ExpiresAt          int64  `json:"expires_at"`
	Direction          string `json:"direction"`
	Source             Source `json:"source"`
	Rules              string `json:"rules"`
	PrivateLockedTerms string `json:"private_locked_terms"`
}

// Prepare assembles a response without translating the caller's text.
func Prepare(w wordset.Wordset, in PrepareInput) (Prepared, error) {
	text, err := rules.Text(in.Direction, in.OutputNiqqud)
	if err != nil {
		return Prepared{}, ErrDirection
	}
	terms, err := wordset.PromptBlock(w, in.Direction)
	if err != nil {
		if errors.Is(err, wordset.ErrDirection) {
			return Prepared{}, ErrDirection
		}
		return Prepared{}, err
	}
	return Prepared{
		WordsetID:          w.ID,
		ExpiresAt:          w.ExpiresAt,
		Direction:          wordset.DirectionName(in.Direction),
		Source:             Source{Text: in.Text, Context: in.Context, Domain: in.Domain},
		Rules:              text,
		PrivateLockedTerms: terms,
	}, nil
}

// CheckInput supplies the source, session-written translation and resolved direction.
type CheckInput struct {
	Text, Translation string
	Direction         lockmatch.Direction
}

// Checked reports every pair and the applicable missing indexes in stored order.
type Checked struct {
	WordsetID         string            `json:"wordset_id"`
	Direction         string            `json:"direction"`
	Entries           []lockmatch.Entry `json:"entries"`
	Landed            int               `json:"landed"`
	Missing           int               `json:"missing"`
	ApplicableMissing []int             `json:"applicable_missing"`
}

// Check checks locked-term presence without repairing or storing a translation.
func Check(w wordset.Wordset, in CheckInput) (Checked, error) {
	locks, err := lockmatch.Orient(w.Languages, w.Pairs, in.Direction)
	if err != nil {
		return Checked{}, ErrDirection
	}
	result, err := lockmatch.Check(in.Text, in.Translation, locks)
	if err != nil {
		return Checked{}, err
	}
	return Checked{
		WordsetID:         w.ID,
		Direction:         wordset.DirectionName(in.Direction),
		Entries:           result.Entries,
		Landed:            result.Landed,
		Missing:           result.Missing,
		ApplicableMissing: result.ApplicableMissing,
	}, nil
}

// PrepareFields returns prepare gate values in reference order.
func PrepareFields(w wordset.Wordset, text string, context, domain, correlation *string) []string {
	fields := make([]string, 0, 5+2*len(w.Pairs))
	fields = append(fields, text)
	for _, value := range []*string{context, domain, correlation} {
		if value != nil {
			fields = append(fields, *value)
		}
	}
	fields = append(fields, w.JobID)
	for _, pair := range w.Pairs {
		fields = append(fields, pair.A, pair.B)
	}
	return fields
}

// CheckFields returns check gate values in reference order.
func CheckFields(w wordset.Wordset, text, translation string, correlation *string) []string {
	fields := make([]string, 0, 4+2*len(w.Pairs))
	fields = append(fields, text, translation)
	if correlation != nil {
		fields = append(fields, *correlation)
	}
	fields = append(fields, w.JobID)
	for _, pair := range w.Pairs {
		fields = append(fields, pair.A, pair.B)
	}
	return fields
}
