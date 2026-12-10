package lockmatch

import (
	"testing"
)

// Cases that close gaps found by a mutation pass on 2026-12-02.

func TestContainsLockInvalidUTF8OneSide(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		term string
		want bool
	}{
		{"control", "x Lock", "Lock", true},
		{"invalid-text", "\xff x Lock", "Lock", false},
		{"invalid-term", "x Lock", "Lock\xff", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := ContainsLock(c.text, c.term, "en"); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}
