package work

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type prepareCaseInput struct {
	Wordset wordset.Wordset `json:"wordset"`
	Input   PrepareInput    `json:"input"`
}

type prepareOutput struct {
	Result Prepared `json:"result"`
	JSON   string   `json:"json"`
}

type checkCaseInput struct {
	Wordset wordset.Wordset `json:"wordset"`
	Input   CheckInput      `json:"input"`
}

type checkOutput struct {
	Result Checked `json:"result"`
	JSON   string  `json:"json"`
}

func TestError(t *testing.T) {
	t.Parallel()
	contract(t, "Error", func(in Error, invalid []byte) (string, error) {
		return in.Error(), nil
	})
}

func TestResolveDirection(t *testing.T) {
	t.Parallel()
	type input struct {
		Requested string    `json:"requested"`
		Languages [2]string `json:"languages"`
		Text      string    `json:"text"`
	}
	contract(t, "ResolveDirection", func(in input, invalid []byte) (lockmatch.Direction, error) {
		return ResolveDirection(in.Requested, in.Languages, in.Text)
	})
}

func TestPrepare(t *testing.T) {
	t.Parallel()
	contract(t, "Prepare", func(in prepareCaseInput, invalid []byte) (prepareOutput, error) {
		if len(invalid) > 0 {
			if len(in.Wordset.Pairs) != 1 {
				t.Fatal("invalid-text fixture must have exactly one pair")
			}
			in.Wordset.Pairs[0].A = string(invalid)
		}
		got, err := Prepare(in.Wordset, in.Input)
		data, marshalErr := json.Marshal(got)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return prepareOutput{Result: got, JSON: string(data)}, err
	})
}

func TestCheck(t *testing.T) {
	t.Parallel()
	contract(t, "Check", func(in checkCaseInput, invalid []byte) (checkOutput, error) {
		if len(invalid) > 0 {
			in.Input.Text = string(invalid)
		}
		got, err := Check(in.Wordset, in.Input)
		if err == nil && (got.Entries == nil || got.ApplicableMissing == nil ||
			got.Landed+got.Missing != len(in.Wordset.Pairs)) {
			t.Fatal("successful check must include every pair and non-nil result slices")
		}
		data, marshalErr := json.Marshal(got)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		return checkOutput{Result: got, JSON: string(data)}, err
	})
}

func TestPrepareFields(t *testing.T) {
	t.Parallel()
	type input struct {
		Wordset     wordset.Wordset `json:"wordset"`
		Text        string          `json:"text"`
		Context     *string         `json:"context"`
		Domain      *string         `json:"domain"`
		Correlation *string         `json:"correlation"`
	}
	contract(t, "PrepareFields", func(in input, invalid []byte) ([]string, error) {
		return PrepareFields(in.Wordset, in.Text, in.Context, in.Domain, in.Correlation), nil
	})
}

func TestCheckFields(t *testing.T) {
	t.Parallel()
	type input struct {
		Wordset     wordset.Wordset `json:"wordset"`
		Text        string          `json:"text"`
		Translation string          `json:"translation"`
		Correlation *string         `json:"correlation"`
	}
	contract(t, "CheckFields", func(in input, invalid []byte) ([]string, error) {
		return CheckFields(in.Wordset, in.Text, in.Translation, in.Correlation), nil
	})
}

func TestInputsUnchanged(t *testing.T) {
	t.Parallel()
	context, domain := " context ", " domain "
	w := wordset.Wordset{
		ID:        "ws_00000000000000000000000000000000",
		JobID:     "J1",
		Languages: [2]string{"en", "he"},
		ExpiresAt: 1790086400,
		Pairs:     []lockmatch.Pair{{A: "Lumen", B: "\u05d6\u05e7\u05d6\u05e7"}},
	}
	before := w
	before.Pairs = append([]lockmatch.Pair{}, w.Pairs...)
	in := PrepareInput{Text: " raw Lumen ", Context: &context, Domain: &domain, Direction: lockmatch.EnToHe(), OutputNiqqud: true}
	if _, err := Prepare(w, in); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(w, CheckInput{Text: "Lumen", Translation: "\u05d6\u05e7\u05d6\u05e7", Direction: lockmatch.EnToHe()}); err != nil {
		t.Fatal(err)
	}
	PrepareFields(w, in.Text, &context, &domain, nil)
	CheckFields(w, "Lumen", "\u05d6\u05e7\u05d6\u05e7", nil)
	if !reflect.DeepEqual(w, before) || context != " context " || domain != " domain " || in.Text != " raw Lumen " {
		t.Fatal("work functions changed caller-owned inputs")
	}
}

func TestNoOrphans(t *testing.T) {
	t.Parallel()
	checkOrphans(t, map[string]bool{
		"Error": true, "ResolveDirection": true, "Prepare": true, "Check": true,
		"PrepareFields": true, "CheckFields": true,
	})
}
