package work

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/lockmatch"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func stressSize(t *testing.T) string {
	t.Helper()
	size := os.Getenv("MCPGO_STRESS")
	switch size {
	case "":
		t.Skip("stress: run through check stress")
	case "small", "full":
		return size
	default:
		t.Fatalf("invalid MCPGO_STRESS: %q", size)
	}
	return ""
}

func TestStressConcurrentCheck(t *testing.T) {
	t.Parallel()
	size := stressSize(t)
	runs := 2
	if size == "full" {
		runs = 20
	}
	w := wordset.Wordset{
		ID:        "ws_00000000000000000000000000000000",
		JobID:     "J1",
		Languages: [2]string{"en", "he"},
		CreatedAt: 1790000000,
		ExpiresAt: 1790086400,
		Pairs:     make([]lockmatch.Pair, 100),
	}
	source, translation := []string{}, []string{}
	aggregate := 0
	for i := range w.Pairs {
		w.Pairs[i] = lockmatch.Pair{A: fmt.Sprintf("Lumen%075d", i), B: fmt.Sprintf("Zorvak%074d", i)}
		aggregate += utf8.RuneCountInString(w.Pairs[i].A) + utf8.RuneCountInString(w.Pairs[i].B)
		if i < 20 {
			source = append(source, w.Pairs[i].A)
		}
		if i < 10 {
			translation = append(translation, w.Pairs[i].B)
		}
	}
	if aggregate != 16000 || wordset.Verify(w) != nil {
		t.Fatal("invalid 100-pair aggregate fixture")
	}
	sourceText, translationText := strings.Join(source, " "), strings.Join(translation, " ")
	in := CheckInput{
		Text:        sourceText + strings.Repeat(" ", 2000-len(sourceText)),
		Translation: translationText + strings.Repeat(" ", 2000-len(translationText)),
		Direction:   lockmatch.EnToHe(),
	}
	want, err := Check(w, in)
	if err != nil || len(want.Entries) != 100 || want.Landed != 10 || want.Missing != 90 ||
		!reflect.DeepEqual(want.ApplicableMissing, []int{10, 11, 12, 13, 14, 15, 16, 17, 18, 19}) {
		t.Fatalf("serial fixture result differs: %v", err)
	}
	before := w
	before.Pairs = append([]lockmatch.Pair{}, w.Pairs...)
	start := time.Now()
	failures := make(chan error, 16)
	var wg sync.WaitGroup
	wg.Add(16)
	for worker := 0; worker < 16; worker++ {
		go func() {
			defer wg.Done()
			for i := 0; i < runs; i++ {
				if deadline, ok := t.Deadline(); ok && time.Now().After(deadline) {
					failures <- fmt.Errorf("stress deadline reached")
					return
				}
				got, err := Check(w, in)
				if err != nil || !reflect.DeepEqual(got, want) {
					failures <- fmt.Errorf("concurrent check differs: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Error(err)
	}
	if !reflect.DeepEqual(w, before) {
		t.Fatal("concurrent check changed the shared wordset")
	}
	elapsed := time.Since(start)
	t.Logf("size=%s workers=16 calls=%d pairs=100 aggregate=16000 text_runes=2000 expected_cost=calls*pairs*text_runes elapsed=%s calls_per_second=%.1f", size, 16*runs, elapsed, float64(16*runs)/elapsed.Seconds())
}
