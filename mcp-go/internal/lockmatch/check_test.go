package lockmatch

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type orientInput struct {
	Langs     [2]string `json:"langs"`
	Pairs     []Pair    `json:"pairs"`
	Direction Direction `json:"direction"`
}

func TestOrient(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Orient") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in orientInput
			var want []Lock
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			before := slices.Clone(in.Pairs)
			got, err := Orient(in.Langs, in.Pairs, in.Direction)
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(before, in.Pairs) {
				t.Fatal("Orient changed pairs")
			}
			if got == nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v (non-nil)", got, want)
			}
		})
	}
}

type checkInput struct {
	Source       string `json:"source"`
	Translation  string `json:"translation"`
	Locks        []Lock `json:"locks"`
	InvalidField string `json:"invalid_field,omitempty"`
}

func TestCheck(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Check") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in checkInput
			var want Result
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			applyInvalidCheck(t, &in, c)
			before := slices.Clone(in.Locks)
			got, err := Check(in.Source, in.Translation, in.Locks)
			checkError(t, err, c.Err)
			if !reflect.DeepEqual(before, in.Locks) {
				t.Fatal("Check changed locks")
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
			if err == nil {
				if got.Entries == nil || got.ApplicableMissing == nil {
					t.Fatal("successful result contains nil slices")
				}
				encoded, err := json.Marshal(got)
				if err != nil || strings.Contains(string(encoded), "null") {
					t.Fatalf("result JSON=%s, error=%v", encoded, err)
				}
			}
		})
	}
}

func TestErrorsNoEcho(t *testing.T) {
	t.Parallel()
	input := "synthetic-input-never-echo-42"
	for _, err := range []error{ErrInvalidText, ErrDirectionName, ErrDirectionRequired, ErrDirectionMismatch, ErrSameLanguage} {
		if strings.Contains(err.Error(), input) || !errors.Is(err, err) {
			t.Fatalf("invalid sentinel: %v", err)
		}
	}
	if _, err := ParseLegacy(input); err != ErrDirectionName || strings.Contains(err.Error(), input) {
		t.Fatalf("ParseLegacy error=%v", err)
	}
}
