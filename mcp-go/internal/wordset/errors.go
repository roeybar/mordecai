package wordset

// Error is an immutable validation error.
type Error string

// Error returns the fixed error message.
func (e Error) Error() string { return string(e) }

const (
	ErrLength           Error = "string length"
	ErrBlank            Error = "blank string"
	ErrControl          Error = "control character"
	ErrEntryCount       Error = "entry count"
	ErrDuplicateEnglish Error = "duplicate English"
	ErrDuplicateHebrew  Error = "duplicate Hebrew"
	ErrDuplicateTerm    Error = "duplicate term"
	ErrAggregate        Error = "aggregate length"
	ErrExpiryRange      Error = "invalid expiry range"
	ErrLanguage         Error = "invalid language"
	ErrSameLanguage     Error = "same language"
	ErrDirection        Error = "invalid direction"
	ErrUnavailable      Error = "WORDSET_UNAVAILABLE"
	ErrCorrupt          Error = "stored wordset invalid"
)

const (
	MaxEntries       = 100
	MaxAggregate     = 16000
	JobIDLimit       = 128
	CorrelationLimit = 512
	MinExpiresIn     = 60
	MaxExpiresIn     = 604800
	DefaultExpiresIn = 86400
)
