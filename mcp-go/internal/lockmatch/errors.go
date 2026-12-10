// Package lockmatch decides deterministically whether locked pairs landed, for English/Hebrew as contains_lock and check_locks do and for other languages by its generic profile (docs/EXPOSITION.md sections 2.4 and 4.3-4.7).
package lockmatch

// Error is an immutable, comparable sentinel error.
type Error string

// Error returns the fixed sentinel message.
func (e Error) Error() string {
	return string(e)
}

const (
	ErrInvalidText       = Error("lockmatch: invalid text encoding")
	ErrDirectionName     = Error("lockmatch: invalid direction")
	ErrDirectionRequired = Error("lockmatch: direction required for this language pair")
	ErrDirectionMismatch = Error("lockmatch: direction does not match the language pair")
	ErrSameLanguage      = Error("lockmatch: source and target language are the same")
)
