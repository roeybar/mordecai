package store

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func openTestStore(t *testing.T, dir string, seed int) *Store {
	t.Helper()
	s, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: seed}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

func predictedID(seed, offset int) string {
	r := &seededReader{seed: seed, offset: offset}
	var entropy [16]byte
	_, _ = io.ReadFull(r, entropy[:])
	return wordset.NewID(entropy)
}

func TestPostRenameFailureRetainsReadableRecord(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 40)
	earlier, err := s.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	s.fs = &hookFS{fileSystem: osFileSystem{}, fault: "syncdir"}
	got, err := s.Create(sampleInput())
	if !errors.Is(err, injectedFault) || !reflect.DeepEqual(got, wordset.Wordset{}) {
		t.Fatalf("post-rename failure: %#v, %v", got, err)
	}
	id := predictedID(40, 40) // owner 16 bytes, earlier ID 16 bytes, earlier temp 8 bytes.
	want, err := wordset.Create(sampleInput(), testNow, id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(store *Store) {
		t.Helper()
		got, err := store.Get(id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("published record unavailable: %#v, %v", got, err)
		}
		old, err := store.Get(earlier.ID)
		if err != nil || !reflect.DeepEqual(old, earlier) {
			t.Fatalf("earlier record changed: %#v, %v", old, err)
		}
		all, err := store.List()
		if err != nil || len(all) != 2 {
			t.Fatalf("List after publication: %#v, %v", all, err)
		}
		found := false
		for _, w := range all {
			if reflect.DeepEqual(w, want) {
				found = true
			}
		}
		if !found {
			t.Fatal("List omitted the post-rename record")
		}
		assertNoTemps(t, dir)
	}
	check(s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	check(openTestStore(t, dir, 41))
}

func TestUseAfterClose(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := openTestStore(t, dir, 42)
	w, err := a.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	b := openTestStore(t, dir, 43)
	before := snapshot(t, dir, nil)
	got, err := a.Get(w.ID)
	if !errors.Is(err, ErrClosed) || !reflect.DeepEqual(got, wordset.Wordset{}) {
		t.Fatalf("Get after Close: %#v, %v", got, err)
	}
	list, err := a.List()
	if !errors.Is(err, ErrClosed) || list != nil {
		t.Fatalf("List after Close: %#v, %v", list, err)
	}
	got, err = a.Create(sampleInput())
	if !errors.Is(err, ErrClosed) || !reflect.DeepEqual(got, wordset.Wordset{}) {
		t.Fatalf("Create after Close: %#v, %v", got, err)
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(snapshot(t, dir, nil), before) {
		t.Fatal("closed store changed the successor's folder")
	}
	if got, err := b.Get(w.ID); err != nil || !reflect.DeepEqual(got, w) {
		t.Fatalf("successor cannot read the existing record: %#v, %v", got, err)
	}
}

func TestOpenDefaults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := Open(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	if s.now == nil || s.random == nil || s.now().IsZero() {
		t.Fatal("constructor did not apply clock and entropy defaults")
	}
	if _, err := Open(Options{Dir: dir}); !errors.Is(err, ErrFolderBusy) {
		t.Fatalf("default liveness probe did not protect the current process: %v", err)
	}
	checkMode(t, filepath.Join(dir, "wordsets"), 0700)
}

func TestShortEntropyHasNoPartialOutput(t *testing.T) {
	t.Parallel()
	for _, n := range []int{0, 15} {
		dir := t.TempDir()
		s, err := Open(Options{Dir: dir, Now: clock, Random: bytes.NewReader(make([]byte, n))})
		if err == nil || s != nil {
			t.Fatalf("short owner entropy: %v, %v", s, err)
		}
		if got := snapshot(t, dir, nil); len(got.Files) != 0 || !reflect.DeepEqual(got.Dirs, []string{"wordsets"}) {
			t.Fatalf("short owner entropy left ownership/debris: %#v", got)
		}
		s = &Store{dir: dir, now: clock, random: bytes.NewReader(make([]byte, n)), fs: osFileSystem{}}
		w, err := s.Create(sampleInput())
		if err == nil || !reflect.DeepEqual(w, wordset.Wordset{}) {
			t.Fatalf("short ID entropy: %#v, %v", w, err)
		}
		assertNoTemps(t, dir)
	}
}

func TestOwnerSamePIDIsNeverRecovered(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	me := contender(30)
	old := ownerRecord{PID: me.PID, Token: oldToken}
	seedOwner(t, dir, old)
	var delays []time.Duration
	sleep := func(delay time.Duration) { delays = append(delays, delay) }
	if err := acquireOwner(osFileSystem{}, dir, me, func(int) bool { return false }, sleep); !errors.Is(err, ErrFolderBusy) {
		t.Fatalf("same PID was recovered: %v", err)
	}
	if len(delays) != 0 {
		t.Fatalf("live owner was retried: %v", delays)
	}
	assertOwner(t, dir, old)
}

func TestOwnerRetryBudget(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	count := 0
	var delays []time.Duration
	recordSleep := recordOwnerSleep(t)
	sleep := func(delay time.Duration) {
		recordSleep(delay)
		delays = append(delays, delay)
	}
	fsys := &hookFS{fileSystem: osFileSystem{}, before: func(op, _, to string) error {
		if op == "rename" && to == ownerPath(dir) {
			count++
			return injectedFault
		}
		return nil
	}}
	if err := acquireOwner(fsys, dir, contender(31), contendersAlive, sleep); !errors.Is(err, ErrFolderBusy) || count != 8 {
		t.Fatalf("retry budget: attempts=%d, error=%v", count, err)
	}
	wantDelays := []time.Duration{25 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond, 800 * time.Millisecond, 425 * time.Millisecond}
	if !reflect.DeepEqual(delays, wantDelays) {
		t.Fatalf("retry delays=%v, want %v", delays, wantDelays)
	}
	if got := snapshot(t, dir, nil); len(got.Files) != 0 || len(got.Dirs) != 0 {
		t.Fatalf("exhausted acquisition left a claim: %#v", got)
	}
}

func TestConcurrentCloseAndRecordOperations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 44)
	w, err := s.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for n := 0; n < 16; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := s.Get(w.ID); err != nil && !errors.Is(err, ErrClosed) {
				t.Error(err)
			}
			if _, err := s.List(); err != nil && !errors.Is(err, ErrClosed) {
				t.Error(err)
			}
			if _, err := s.Create(sampleInput()); err != nil && !errors.Is(err, ErrClosed) {
				t.Error(err)
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	close(start)
	wg.Wait()
	before := snapshot(t, dir, nil)
	if _, err := s.Create(sampleInput()); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshot(t, dir, nil)) {
		t.Fatal("post-Close operation changed records")
	}
}

func TestExpiryUsesSuppliedClock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 45)
	w, err := s.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	if w.CreatedAt != testNow {
		t.Fatalf("creation was not floored to Unix seconds: %d", w.CreatedAt)
	}
	s.now = func() time.Time { return time.Unix(w.ExpiresAt, 0) }
	if _, err := s.Get(w.ID); !errors.Is(err, wordset.ErrUnavailable) {
		t.Fatalf("expiry boundary: %v", err)
	}
	all, err := s.List()
	if err != nil || all == nil || len(all) != 0 {
		t.Fatalf("expired List: %#v, %v", all, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "wordsets", w.ID+".json")); err != nil {
		t.Fatalf("expiry deleted a record: %v", err)
	}
}
