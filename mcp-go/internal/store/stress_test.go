package store

import (
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func TestStressConcurrentCreate(t *testing.T) {
	t.Parallel()
	runs := 8
	switch os.Getenv("MCPGO_STRESS") {
	case "":
		t.Skip("stress: run through check stress")
	case "small":
	case "full":
		runs = 64
	default:
		t.Fatal("invalid MCPGO_STRESS")
	}
	dir := t.TempDir()
	s := openTestStore(t, dir, 80)
	results := make(chan wordset.Wordset, 32*runs)
	var wg sync.WaitGroup
	for n := 0; n < 32; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < runs; i++ {
				w, err := s.Create(sampleInput())
				if err != nil {
					t.Error(err)
					continue
				}
				results <- w
			}
		}()
	}
	wg.Wait()
	close(results)
	want := map[string]wordset.Wordset{}
	for w := range results {
		if _, exists := want[w.ID]; exists {
			t.Fatalf("concurrent Create repeated an ID: %s", w.ID)
		}
		want[w.ID] = w
	}
	if len(want) != 32*runs {
		t.Fatalf("created %d records, want %d", len(want), 32*runs)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openTestStore(t, dir, 81)
	all, err := reopened.List()
	if err != nil || len(all) != len(want) {
		t.Fatalf("reopened List count=%d, want %d: %v", len(all), len(want), err)
	}
	for _, w := range all {
		if !reflect.DeepEqual(w, want[w.ID]) {
			t.Fatalf("reopened record changed: %#v", w)
		}
		got, err := reopened.Get(w.ID)
		if err != nil || !reflect.DeepEqual(got, w) {
			t.Fatalf("reopened Get changed record: %#v, %v", got, err)
		}
	}
	files, err := os.ReadDir(filepath.Join(dir, "wordsets"))
	if err != nil || len(files) != len(want) {
		t.Fatalf("reopened file count=%d, want %d: %v", len(files), len(want), err)
	}
	assertNoTemps(t, dir)
}
