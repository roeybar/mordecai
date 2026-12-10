package lockmatch

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestConcurrentCheck(t *testing.T) {
	t.Parallel()
	size := stressSize(t)
	runs := 50
	if size == "full" {
		runs = 500
	}
	locks, err := Orient([2]string{"en", "he"}, []Pair{{A: "Light", B: "\u05D0\u05D5\u05E8"}, {A: "Absent", B: "\u05D7\u05E1\u05E8"}}, EnToHe())
	if err != nil {
		t.Fatal(err)
	}
	want, err := Check("Light", "\u05D0\u05D5\u05E8", locks)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	failures := make(chan error, 64)
	var wg sync.WaitGroup
	wg.Add(64)
	for worker := 0; worker < 64; worker++ {
		go func() {
			defer wg.Done()
			for i := 0; i < runs; i++ {
				got, err := Check("Light", "\u05D0\u05D5\u05E8", locks)
				if err != nil || !reflect.DeepEqual(got, want) {
					failures <- fmt.Errorf("concurrent check: result=%#v error=%v", got, err)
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
	elapsed := time.Since(start)
	t.Logf("STRESS TestConcurrentCheck size=%s ops=%d wall_ms=%d ops_per_s=%.2f", size, 64*runs, elapsed.Milliseconds(), float64(64*runs)/elapsed.Seconds())
}

func TestWorstCase(t *testing.T) {
	t.Parallel()
	size := stressSize(t)
	deadline, ok := t.Deadline()
	if !ok {
		t.Fatal("worst-case test requires a test deadline")
	}
	start := time.Now()
	budget := time.Until(deadline)
	for scenario := 0; scenario < 3; scenario++ {
		locks := make([]Lock, 100)
		text := ""
		for i := range locks {
			lang := "he"
			term := ""
			switch scenario {
			case 0:
				text = strings.Repeat("\u05D5\u05D0", 1000)
				term = strings.Repeat("\u05D5\u05D0", i+1)
			case 1:
				lang = "en"
				text = strings.Repeat("a", 2000)
				term = strings.Repeat("a", 256)
			case 2:
				text = strings.Repeat("\u05D0", 2000)
				term = strings.Repeat("\u05D0", 511) + "\u05D1"
			}
			locks[i] = Lock{Source: Side{Lang: lang, Term: term}, Target: Side{Lang: lang, Term: term}}
		}
		scenarioStart := time.Now()
		got, err := Check(text, text, locks)
		if err != nil || len(got.Entries) != 100 || got.Landed != 0 || got.Missing != 100 || len(got.ApplicableMissing) != 0 {
			t.Fatalf("scenario %d: result=%#v error=%v", scenario, got, err)
		}
		for _, entry := range got.Entries {
			if entry.SourcePresent || entry.Status != Missing {
				t.Fatalf("scenario %d: unexpected entry %#v", scenario, entry)
			}
		}
		t.Logf("worst-case scenario=%d wall_ms=%d", scenario, time.Since(scenarioStart).Milliseconds())
	}
	elapsed := time.Since(start)
	if elapsed >= budget {
		t.Fatalf("worst-case duration %s exceeded deadline budget %s", elapsed, budget)
	}
	t.Logf("STRESS TestWorstCase size=%s ops=300 wall_ms=%d ops_per_s=%.2f", size, elapsed.Milliseconds(), 300/elapsed.Seconds())
}
