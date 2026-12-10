package lockmatch

import (
	"encoding/base64"
	"strings"
	"testing"
)

type matchInput struct {
	Text         string `json:"text"`
	Term         string `json:"term"`
	Lang         string `json:"lang"`
	InvalidField string `json:"invalid_field,omitempty"`
}

func TestContainsLock(t *testing.T) {
	t.Parallel()
	contract(t, "ContainsLock", func(in matchInput, invalid []byte) (bool, error) {
		if len(invalid) > 0 {
			if in.InvalidField == "term" {
				in.Term = string(invalid)
			} else {
				in.Text = string(invalid)
			}
		}
		return ContainsLock(in.Text, in.Term, in.Lang), nil
	})
}

func TestBoundaries(t *testing.T) {
	t.Parallel()
	count := 0
	for _, c := range cases(t, "ContainsLock") {
		if !strings.HasPrefix(c.Name, "boundary-") {
			continue
		}
		count++
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			var in matchInput
			var want bool
			decode(t, c.In, &in)
			decode(t, c.Want, &want)
			checkError(t, nil, c.Err)
			if got := ContainsLock(in.Text, in.Term, in.Lang); got != want {
				t.Fatalf("match=%v, want %v", got, want)
			}
		})
	}
	if count == 0 {
		t.Fatal("empty boundary case set")
	}
}

func applyInvalidCheck(t *testing.T, in *checkInput, c contractCase) {
	t.Helper()
	if c.InB64 == "" {
		return
	}
	b, err := base64.StdEncoding.DecodeString(c.InB64)
	if err != nil {
		t.Fatal(err)
	}
	switch in.InvalidField {
	case "source":
		in.Source = string(b)
	case "translation":
		in.Translation = string(b)
	case "source_term":
		in.Locks[len(in.Locks)-1].Source.Term = string(b)
	case "target_term":
		in.Locks[len(in.Locks)-1].Target.Term = string(b)
	default:
		t.Fatalf("unknown invalid field: %s", in.InvalidField)
	}
}
