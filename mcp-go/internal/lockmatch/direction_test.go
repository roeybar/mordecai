package lockmatch

import "testing"

func TestEnToHe(t *testing.T) {
	t.Parallel()
	contract(t, "EnToHe", func(in struct{}, invalid []byte) (Direction, error) {
		return EnToHe(), nil
	})
}

func TestHeToEn(t *testing.T) {
	t.Parallel()
	contract(t, "HeToEn", func(in struct{}, invalid []byte) (Direction, error) {
		return HeToEn(), nil
	})
}

type legacyOutput struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

func TestLegacyName(t *testing.T) {
	t.Parallel()
	contract(t, "LegacyName", func(in Direction, invalid []byte) (legacyOutput, error) {
		name, ok := in.LegacyName()
		return legacyOutput{Name: name, OK: ok}, nil
	})
}

func TestParseLegacy(t *testing.T) {
	t.Parallel()
	contract(t, "ParseLegacy", func(in string, invalid []byte) (Request, error) {
		return ParseLegacy(in)
	})
}

func TestDetectHeEn(t *testing.T) {
	t.Parallel()
	contract(t, "DetectHeEn", func(in string, invalid []byte) (Direction, error) {
		return DetectHeEn(in), nil
	})
}

type resolveInput struct {
	Request Request   `json:"request"`
	Langs   [2]string `json:"langs"`
	Text    string    `json:"text"`
}

func TestResolveDirection(t *testing.T) {
	t.Parallel()
	contract(t, "ResolveDirection", func(in resolveInput, invalid []byte) (Direction, error) {
		return ResolveDirection(in.Request, in.Langs, in.Text)
	})
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{
		"EnToHe": true, "HeToEn": true, "LegacyName": true, "ParseLegacy": true,
		"DetectHeEn": true, "ResolveDirection": true, "Orient": true,
		"ContainsLock": true, "Check": true, "Error": true,
	})
}
