package wordset

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
)

type aggregateFixture struct {
	Fixture   string `json:"fixture"`
	Pairs     int    `json:"pairs"`
	SourceLen int    `json:"source_len"`
	TargetLen int    `json:"target_len"`
	Extra     int    `json:"extra"`
}

func aggregatePairs(t *testing.T, in aggregateFixture) []lockmatch.Pair {
	t.Helper()
	// The aggregate fixture is built from bounded parameters so recorded cases stay under 64 KiB.
	if in.Fixture != "aggregate" || in.Pairs < 1 || in.Pairs > 100 ||
		in.SourceLen < 4 || in.SourceLen > 256 || in.TargetLen < 4 || in.TargetLen > 512 ||
		in.Extra < 0 || in.Extra > 1 {
		t.Fatal("invalid aggregate fixture parameters")
	}
	pairs := make([]lockmatch.Pair, in.Pairs)
	for i := range pairs {
		pairs[i] = lockmatch.Pair{
			A: strings.Repeat("x", in.SourceLen-4) + fmt.Sprintf("%04d", i),
			B: strings.Repeat("\u05d6", in.TargetLen-4) + fmt.Sprintf("%04d", i),
		}
	}
	pairs[len(pairs)-1].B += strings.Repeat("\u05d6", in.Extra)
	return pairs
}

type pairsInput struct {
	Languages [2]string         `json:"languages"`
	Entries   []lockmatch.Pair  `json:"entries"`
	Aggregate *aggregateFixture `json:"aggregate,omitempty"`
}

type createCaseInput struct {
	Input     CreateInput       `json:"input"`
	Now       int64             `json:"now"`
	ID        string            `json:"id"`
	Aggregate *aggregateFixture `json:"aggregate,omitempty"`
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	contract(t, "Normalize", func(in string, invalid []byte) (string, error) {
		return Normalize(in), nil
	})
}

func TestValidateString(t *testing.T) {
	t.Parallel()
	type input struct {
		Value      string `json:"value"`
		Limit      int    `json:"limit"`
		AllowEmpty bool   `json:"allow_empty"`
	}
	contract(t, "ValidateString", func(in input, invalid []byte) (any, error) {
		if len(invalid) > 0 {
			in.Value = string(invalid)
		}
		return nil, ValidateString(in.Value, in.Limit, in.AllowEmpty)
	})
}

func TestLangPair(t *testing.T) {
	t.Parallel()
	contract(t, "LangPair", func(in [2]string, invalid []byte) ([2]string, error) {
		return LangPair(in[0], in[1])
	})
}

func TestTermLimit(t *testing.T) {
	t.Parallel()
	contract(t, "TermLimit", func(in string, invalid []byte) (int, error) {
		return TermLimit(in), nil
	})
}

func TestParseDirection(t *testing.T) {
	t.Parallel()
	type input struct {
		Name      string    `json:"name"`
		Languages [2]string `json:"languages"`
	}
	contract(t, "ParseDirection", func(in input, invalid []byte) (lockmatch.Direction, error) {
		return ParseDirection(in.Name, in.Languages)
	})
}

func TestDirectionName(t *testing.T) {
	t.Parallel()
	contract(t, "DirectionName", func(in lockmatch.Direction, invalid []byte) (string, error) {
		return DirectionName(in), nil
	})
}

func TestNormalizedPairs(t *testing.T) {
	t.Parallel()
	contract(t, "NormalizedPairs", func(in pairsInput, invalid []byte) ([]lockmatch.Pair, error) {
		if in.Aggregate != nil {
			in.Entries = aggregatePairs(t, *in.Aggregate)
		}
		return NormalizedPairs(in.Languages, in.Entries)
	})
}

func TestPromptBlock(t *testing.T) {
	t.Parallel()
	type input struct {
		Wordset   Wordset             `json:"wordset"`
		Direction lockmatch.Direction `json:"direction"`
	}
	contract(t, "PromptBlock", func(in input, invalid []byte) (string, error) {
		return PromptBlock(in.Wordset, in.Direction)
	})
}

func TestNewID(t *testing.T) {
	t.Parallel()
	contract(t, "NewID", func(in [16]byte, invalid []byte) (string, error) {
		return NewID(in), nil
	})
}

func TestValidID(t *testing.T) {
	t.Parallel()
	contract(t, "ValidID", func(in string, invalid []byte) (bool, error) {
		return ValidID(in), nil
	})
}

func TestCreate(t *testing.T) {
	t.Parallel()
	contract(t, "Create", func(in createCaseInput, invalid []byte) (Wordset, error) {
		if in.Aggregate != nil {
			in.Input.Entries = aggregatePairs(t, *in.Aggregate)
		}
		return Create(in.Input, in.Now, in.ID)
	})
}

func TestVerify(t *testing.T) {
	t.Parallel()
	contract(t, "Verify", func(in Wordset, invalid []byte) (any, error) {
		return nil, Verify(in)
	})
}

func TestLive(t *testing.T) {
	t.Parallel()
	type input struct {
		Wordset Wordset `json:"wordset"`
		Now     int64   `json:"now"`
	}
	contract(t, "Live", func(in input, invalid []byte) (bool, error) {
		return in.Wordset.Live(in.Now), nil
	})
}

func TestInputsUnchanged(t *testing.T) {
	t.Parallel()
	entries := []lockmatch.Pair{{A: " Lumen ", B: " \u05d6\u05e7\u05d6\u05e7 "}}
	before := append([]lockmatch.Pair{}, entries...)
	langs := [2]string{"en", "he"}
	pairs, err := NormalizedPairs(langs, entries)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != len(entries) {
		t.Fatal("NormalizedPairs changed the entry count")
	}
	if !reflect.DeepEqual(entries, before) {
		t.Fatal("NormalizedPairs changed caller-owned entries")
	}
	pairs[0].A = "Zorvak"
	if !reflect.DeepEqual(entries, before) {
		t.Fatal("NormalizedPairs returned caller-owned storage")
	}
	in := CreateInput{JobID: " J1 ", Languages: langs, Entries: entries, ExpiresIn: 86400}
	inBefore := in
	inBefore.Entries = append([]lockmatch.Pair{}, entries...)
	w, err := Create(in, 1790000000, "ws_00000000000000000000000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Pairs) != len(entries) {
		t.Fatal("Create changed the entry count")
	}
	if !reflect.DeepEqual(in, inBefore) {
		t.Fatal("Create changed caller-owned inputs")
	}
	wBefore := w
	wBefore.Pairs = append([]lockmatch.Pair{}, w.Pairs...)
	if _, err := PromptBlock(w, lockmatch.EnToHe()); err != nil {
		t.Fatal(err)
	}
	if err := Verify(w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(w, wBefore) {
		t.Fatal("PromptBlock or Verify changed caller-owned fields")
	}
	w.Pairs[0].A = "Zorvak"
	if !reflect.DeepEqual(in, inBefore) {
		t.Fatal("Create returned caller-owned storage")
	}
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{
		"Error": true, "Normalize": true, "ValidateString": true, "LangPair": true,
		"TermLimit": true, "ParseDirection": true, "DirectionName": true,
		"NormalizedPairs": true, "PromptBlock": true, "NewID": true, "ValidID": true,
		"Create": true, "Verify": true, "Live": true,
	})
}
