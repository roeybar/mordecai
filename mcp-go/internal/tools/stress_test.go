package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/scan"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

const aggregateRule = "100 unique pairs: repeat Lumen/HT1, take 77 code points, append a zero-padded 3-digit index; each side is exactly 80 code points."

func aggregateInput() wordset.CreateInput {
	pairs := make([]lockmatch.Pair, 100)
	a := strings.Repeat("Lumen", 16)[:77]
	b := string([]rune(strings.Repeat(ht1, 20))[:77])
	for i := range pairs {
		suffix := fmt.Sprintf("%03d", i)
		pairs[i] = lockmatch.Pair{A: a + suffix, B: b + suffix}
	}
	return wordset.CreateInput{JobID: "J1", Languages: [2]string{"en", "he"}, Entries: pairs, ExpiresIn: 600}
}

func aggregateMake() map[string]any {
	in := aggregateInput()
	entries := make([]map[string]string, len(in.Entries))
	for i, pair := range in.Entries {
		entries[i] = map[string]string{"en": pair.A, "he": pair.B}
	}
	return map[string]any{"job_id": in.JobID, "entries": entries, "expires_in": in.ExpiresIn}
}

func TestStressToolsConcurrent(t *testing.T) {
	t.Parallel()
	switch os.Getenv("MCPGO_STRESS") {
	case "":
		t.Skip("stress: run through check stress")
	case "small", "full":
	default:
		t.Fatal("invalid MCPGO_STRESS")
	}
	in := aggregateInput()
	count := 0
	for _, pair := range in.Entries {
		if utf8.RuneCountInString(pair.A) != 80 || utf8.RuneCountInString(pair.B) != 80 {
			t.Fatal("invalid named aggregate fixture")
		}
		count += utf8.RuneCountInString(pair.A) + utf8.RuneCountInString(pair.B)
	}
	if len(in.Entries) != 100 || count != 16000 {
		t.Fatal("aggregate fixture is not at both limits")
	}
	s := testStore(t)
	w := seed(t, s, in)
	d := Deps{Store: s, Scanner: scan.New(nil)}
	words := []string{}
	for _, pair := range in.Entries[:20] {
		words = append(words, pair.A)
	}
	source := strings.Join(words, " ")
	arguments := [][]byte{
		marshal(t, map[string]any{"wordset_id": w.ID, "text": source, "direction": "en2he"}),
		marshal(t, map[string]any{"wordset_id": w.ID, "text": source, "translation": "", "direction": "en2he"}),
	}
	names := []string{"translate", "check-translation"}
	serial := make([][]byte, 2)
	for i := range names {
		r, err := Dispatch(t.Context(), d, names[i], arguments[i])
		if err != nil || view(t, r).IsError {
			t.Fatalf("serial baseline failed: %v", err)
		}
		serial[i] = marshal(t, r)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 256; n++ {
				kind := n % 2
				r, err := Dispatch(t.Context(), d, names[kind], arguments[kind])
				if err != nil {
					t.Error(err)
					return
				}
				actual, err := json.Marshal(r)
				if err != nil || !bytes.Equal(actual, serial[kind]) {
					t.Errorf("concurrent result differs from serial: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
}
