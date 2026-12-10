package lockmatch

// Direction gives the canonical source and target language codes.
type Direction struct{ From, To string }

// EnToHe returns the legacy English-to-Hebrew direction.
func EnToHe() Direction {
	return Direction{From: "en", To: "he"}
}

// HeToEn returns the legacy Hebrew-to-English direction.
func HeToEn() Direction {
	return Direction{From: "he", To: "en"}
}

// LegacyName returns the legacy wire name for a Hebrew/English direction.
func (d Direction) LegacyName() (string, bool) {
	switch d {
	case EnToHe():
		return "en2he", true
	case HeToEn():
		return "he2en", true
	default:
		return "", false
	}
}

// Request specifies automatic detection or an explicit direction.
type Request struct {
	Auto bool
	Dir  Direction
}

// ParseLegacy accepts exactly auto, en2he and he2en.
func ParseLegacy(name string) (Request, error) {
	switch name {
	case "auto":
		return Request{Auto: true}, nil
	case "en2he":
		return Request{Dir: EnToHe()}, nil
	case "he2en":
		return Request{Dir: HeToEn()}, nil
	default:
		return Request{}, ErrDirectionName
	}
}

// DetectHeEn checks the raw text for any code point in the Hebrew block.
func DetectHeEn(text string) Direction {
	for _, r := range text {
		if r >= 0x0590 && r <= 0x05FF {
			return HeToEn()
		}
	}
	return EnToHe()
}

// ResolveDirection resolves a request against one stored language pair.
func ResolveDirection(req Request, langs [2]string, text string) (Direction, error) {
	if langs[0] == langs[1] {
		return Direction{}, ErrSameLanguage
	}
	if req.Auto {
		if langs == [2]string{"en", "he"} || langs == [2]string{"he", "en"} {
			return DetectHeEn(text), nil
		}
		return Direction{}, ErrDirectionRequired
	}
	if req.Dir.From == req.Dir.To {
		return Direction{}, ErrSameLanguage
	}
	if req.Dir == (Direction{From: langs[0], To: langs[1]}) ||
		req.Dir == (Direction{From: langs[1], To: langs[0]}) {
		return req.Dir, nil
	}
	return Direction{}, ErrDirectionMismatch
}
