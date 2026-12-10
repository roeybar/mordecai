package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type acquireRun struct {
	done chan struct{}
	err  error
}

func waitSignal(t *testing.T, done <-chan struct{}) {
	t.Helper()
	limit := 15 * time.Second
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < limit {
		limit = time.Until(deadline)
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		t.Fatal("protocol goroutine did not finish")
	}
}

func startAcquire(t *testing.T, fsys fileSystem, dir string, me ownerRecord, alive func(int) bool) *acquireRun {
	t.Helper()
	r := &acquireRun{done: make(chan struct{})}
	go func() {
		r.err = acquireOwner(fsys, dir, me, alive, recordOwnerSleep(t))
		close(r.done)
	}()
	t.Cleanup(func() { waitSignal(t, r.done) })
	return r
}

type barrier struct {
	entered chan struct{}
	resume  chan struct{}
	once    sync.Once
	release sync.Once
}

func newBarrier(t *testing.T) *barrier {
	t.Helper()
	b := &barrier{entered: make(chan struct{}), resume: make(chan struct{})}
	t.Cleanup(b.open)
	return b
}

func (b *barrier) pause() {
	b.once.Do(func() {
		close(b.entered)
		<-b.resume
	})
}

func (b *barrier) open() { b.release.Do(func() { close(b.resume) }) }

func (b *barrier) wait(t *testing.T, run *acquireRun) {
	t.Helper()
	limit := 15 * time.Second
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < limit {
		limit = time.Until(deadline)
	}
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-b.entered:
	case <-run.done:
		t.Fatalf("acquire returned before the barrier: %v", run.err)
	case <-timer.C:
		t.Fatal("acquire never reached the barrier")
	}
}

func contender(n int) ownerRecord {
	return ownerRecord{PID: 10000 + n, Token: fmt.Sprintf("%032x", n)}
}

func contendersAlive(pid int) bool { return pid >= 10000 }

func ownerPath(dir string) string { return filepath.Join(dir, "mordecai-mcp.owner") }

func seedOwner(t *testing.T, dir string, owner ownerRecord) {
	t.Helper()
	data, err := json.Marshal(owner)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(ownerPath(dir), owner.Token+".json"), append(data, '\n'))
}

func assertOwner(t *testing.T, dir string, want ownerRecord) {
	t.Helper()
	entries, err := os.ReadDir(ownerPath(dir))
	if err != nil || len(entries) != 1 || entries[0].Name() != want.Token+".json" {
		t.Fatalf("owner directory does not hold just the winner: %v, %v", entries, err)
	}
	data, err := os.ReadFile(filepath.Join(ownerPath(dir), entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(append(expected, '\n')) {
		t.Fatalf("incomplete or changed owner record: %q", data)
	}
	root, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range root {
		if strings.HasPrefix(entry.Name(), ".claim-") || strings.HasPrefix(entry.Name(), ".stale-") || strings.HasPrefix(entry.Name(), ".released-") {
			t.Errorf("protocol debris left: %s", entry.Name())
		}
	}
}

func TestOwnerPausedCreatorBeforePublish(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := contender(1), contender(2)
	pause := newBarrier(t)
	hooks := &hookFS{fileSystem: osFileSystem{}, before: func(op, _, to string) error {
		if op == "rename" && to == ownerPath(dir) {
			pause.pause()
		}
		return nil
	}}
	run := startAcquire(t, hooks, dir, a, contendersAlive)
	// Register after startAcquire so the barrier opens before its cleanup waits.
	t.Cleanup(pause.open)
	pause.wait(t, run)
	if err := acquireOwner(osFileSystem{}, dir, b, contendersAlive, recordOwnerSleep(t)); err != nil {
		t.Fatal(err)
	}
	pause.open()
	waitSignal(t, run.done)
	if !errors.Is(run.err, ErrFolderBusy) {
		t.Fatalf("paused contender: %v", run.err)
	}
	assertOwner(t, dir, b)
}

func TestOwnerPausedOwnerAfterPublish(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := contender(3), contender(4)
	pause := newBarrier(t)
	hooks := &hookFS{fileSystem: osFileSystem{}, after: func(op, _, to string, err error) {
		if op == "rename" && to == ownerPath(dir) && err == nil {
			pause.pause()
		}
	}}
	run := startAcquire(t, hooks, dir, a, contendersAlive)
	t.Cleanup(pause.open)
	pause.wait(t, run)
	assertOwner(t, dir, a)
	if err := acquireOwner(osFileSystem{}, dir, b, contendersAlive, recordOwnerSleep(t)); !errors.Is(err, ErrFolderBusy) {
		t.Fatalf("live paused owner was not protected: %v", err)
	}
	pause.open()
	waitSignal(t, run.done)
	if run.err != nil {
		t.Fatal(run.err)
	}
	assertOwner(t, dir, a)
}

func TestOwnerRecoveryCannotDeleteFresh(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedOwner(t, dir, ownerRecord{PID: 9001, Token: oldToken})
	a, b := contender(5), contender(6)
	p1, p2 := newBarrier(t), newBarrier(t)
	makeFS := func(p *barrier) fileSystem {
		return &hookFS{fileSystem: osFileSystem{}, before: func(op, from, _ string) error {
			if op == "rename" && from == filepath.Join(ownerPath(dir), oldToken+".json") {
				p.pause()
			}
			return nil
		}}
	}
	r1 := startAcquire(t, makeFS(p1), dir, a, contendersAlive)
	t.Cleanup(p1.open)
	r2 := startAcquire(t, makeFS(p2), dir, b, contendersAlive)
	t.Cleanup(p2.open)
	p1.wait(t, r1)
	p2.wait(t, r2)
	p1.open()
	waitSignal(t, r1.done)
	if r1.err != nil {
		t.Fatal(r1.err)
	}
	p2.open()
	waitSignal(t, r2.done)
	if !errors.Is(r2.err, ErrFolderBusy) {
		t.Fatalf("second recoverer: %v", r2.err)
	}
	assertOwner(t, dir, a)
}

func TestOwnerEmptyWindow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	seedOwner(t, dir, ownerRecord{PID: 9001, Token: oldToken})
	a, b := contender(7), contender(8)
	pause := newBarrier(t)
	hooks := &hookFS{fileSystem: osFileSystem{}, before: func(op, from, _ string) error {
		if op == "remove" && from == ownerPath(dir) {
			pause.pause()
		}
		return nil
	}}
	run := startAcquire(t, hooks, dir, a, contendersAlive)
	t.Cleanup(pause.open)
	pause.wait(t, run)
	if err := acquireOwner(osFileSystem{}, dir, b, contendersAlive, recordOwnerSleep(t)); err != nil {
		t.Fatal(err)
	}
	pause.open()
	waitSignal(t, run.done)
	if !errors.Is(run.err, ErrFolderBusy) {
		t.Fatalf("recoverer after empty window: %v", run.err)
	}
	assertOwner(t, dir, b)
}

func TestOwnerContention(t *testing.T) {
	t.Parallel()
	for _, initial := range []string{"absent", "stale", "empty"} {
		for round := 0; round < 50; round++ {
			dir := t.TempDir()
			if initial == "stale" {
				seedOwner(t, dir, ownerRecord{PID: 9001, Token: oldToken})
			} else if initial == "empty" {
				if err := os.Mkdir(ownerPath(dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			start := make(chan struct{})
			results := make(chan struct {
				me  ownerRecord
				err error
			}, 16)
			for n := 1; n <= 16; n++ {
				go func(me ownerRecord) {
					<-start
					err := acquireOwner(osFileSystem{}, dir, me, contendersAlive, recordOwnerSleep(t))
					results <- struct {
						me  ownerRecord
						err error
					}{me, err}
				}(contender(n))
			}
			close(start)
			wins := []ownerRecord{}
			for n := 0; n < 16; n++ {
				r := <-results
				if r.err == nil {
					wins = append(wins, r.me)
				} else if !errors.Is(r.err, ErrFolderBusy) {
					t.Errorf("%s round %d: %v", initial, round, r.err)
				}
			}
			if len(wins) != 1 {
				t.Fatalf("%s round %d: %d winners", initial, round, len(wins))
			}
			assertOwner(t, dir, wins[0])
		}
	}
}

func TestPublishNeverReplacesOwner(t *testing.T) {
	t.Parallel()
	for _, populated := range []bool{false, true} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, "claim"), ownerPath(dir)
		mustWrite(t, filepath.Join(from, "claim.json"), []byte("complete claim\n"))
		if err := os.Mkdir(to, 0700); err != nil {
			t.Fatal(err)
		}
		if populated {
			mustWrite(t, filepath.Join(to, "owner.json"), []byte("live owner\n"))
		}
		before := snapshot(t, dir, nil)
		if err := os.Rename(from, to); err == nil {
			t.Fatal("ESCALATE: the OS replaced an existing owner directory")
		}
		if !reflect.DeepEqual(snapshot(t, dir, nil), before) {
			t.Fatal("failed publish changed the source or destination")
		}
	}
}
