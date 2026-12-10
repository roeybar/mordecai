package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// openWithTestFS exercises both ownership and startup cleanup without changing Open's adapter.
func openWithTestFS(t *testing.T, dir string, seed int, fsys fileSystem, me ownerRecord, alive func(int) bool) (*Store, error) {
	t.Helper()
	s := &Store{dir: dir, now: clock, random: &seededReader{seed: seed, offset: 16}, fs: fsys, owner: me}
	recordSleep := recordOwnerSleep(t)
	sleep := func(delay time.Duration) {
		recordSleep(delay)
		if f, ok := fsys.(*openFaultFS); ok {
			f.sleeps = append(f.sleeps, delay)
		}
	}
	if err := acquireOwner(fsys, dir, me, alive, sleep); err != nil {
		return nil, err
	}
	return finishOpen(s)
}

type openFaultFS struct {
	fileSystem
	dir       string
	path      string
	fault     string
	publishes int
	inspects  int
	vanished  int
	sleeps    []time.Duration
}

func (f *openFaultFS) Rename(from, to string) error {
	if to == ownerPath(f.dir) {
		f.publishes++
		if f.fault == "open-rename-permission-twice" && f.publishes <= 2 {
			return &os.PathError{Op: "rename", Path: from, Err: fs.ErrPermission}
		}
	}
	return f.fileSystem.Rename(from, to)
}

func (f *openFaultFS) ReadDir(path string) ([]os.DirEntry, error) {
	if path == ownerPath(f.dir) {
		f.inspects++
		if f.fault == "open-inspect-permission-once" && f.inspects == 1 {
			// The empty owner directory disappears while its inspection is denied.
			if err := f.fileSystem.Remove(path); err != nil {
				return nil, err
			}
			return nil, &os.PathError{Op: "readdir", Path: path, Err: fs.ErrPermission}
		}
	}
	return f.fileSystem.ReadDir(path)
}

func (f *openFaultFS) Stat(path string) (os.FileInfo, error) {
	if path == f.path && f.fault == "open-vanished-stat" {
		if err := f.fileSystem.Remove(path); err != nil {
			return nil, err
		}
		f.vanished++
		return nil, &os.PathError{Op: "lstat", Path: path, Err: fs.ErrNotExist}
	}
	return f.fileSystem.Stat(path)
}

func (f *openFaultFS) Remove(path string) error {
	if path == f.path && f.fault == "open-vanished-remove" {
		if err := f.fileSystem.Remove(path); err != nil {
			return err
		}
		f.vanished++
		return &os.PathError{Op: "remove", Path: path, Err: fs.ErrNotExist}
	}
	return f.fileSystem.Remove(path)
}

func checkOpenFault(t *testing.T, f *openFaultFS) {
	t.Helper()
	switch f.fault {
	case "open-rename-permission-twice":
		if f.publishes != 3 || f.inspects != 2 {
			t.Fatalf("rename retry exchanges: publishes=%d inspections=%d", f.publishes, f.inspects)
		}
		if !reflect.DeepEqual(f.sleeps, []time.Duration{25 * time.Millisecond, 50 * time.Millisecond}) {
			t.Fatalf("rename retry delays: %v", f.sleeps)
		}
	case "open-inspect-permission-once":
		if f.publishes != 2 || f.inspects != 1 {
			t.Fatalf("inspection retry exchanges: publishes=%d inspections=%d", f.publishes, f.inspects)
		}
		if !reflect.DeepEqual(f.sleeps, []time.Duration{25 * time.Millisecond}) {
			t.Fatalf("inspection retry delays: %v", f.sleeps)
		}
	default:
		if f.vanished != 1 {
			t.Fatalf("vanishing debris fault was not exercised: %d", f.vanished)
		}
	}
}

func TestOpenVanishedDebrisKeepsOwnership(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"stat", "remove"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			makeSetup(t, dir, []setupEntry{
				{Path: "wordsets/.tmp-a", Data: "vanishes\n", Age: 61},
				{Path: "wordsets/.tmp-z", Data: "clean next\n", Age: 61},
			})
			fsys := &openFaultFS{fileSystem: osFileSystem{}, dir: dir, path: filepath.Join(dir, "wordsets", ".tmp-a"), fault: "open-vanished-" + point}
			me := contender(110)
			s, err := openWithTestFS(t, dir, 110, fsys, me, contendersAlive)
			if err != nil || s == nil {
				t.Fatalf("vanished debris prevented Open: %v, %v", s, err)
			}
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			checkOpenFault(t, fsys)
			assertOwner(t, dir, me)
			for _, name := range []string{".tmp-a", ".tmp-z"} {
				if _, err := os.Lstat(filepath.Join(dir, "wordsets", name)); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("cleanup did not continue past vanished debris %s: %v", name, err)
				}
			}
		})
	}
}

func TestOpenRetriesTransientOwnerErrors(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"open-rename-permission-twice", "open-inspect-permission-once"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			makeSetup(t, dir, nil)
			if fault == "open-inspect-permission-once" {
				if err := os.Mkdir(ownerPath(dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			fsys := &openFaultFS{fileSystem: osFileSystem{}, dir: dir, fault: fault}
			me := contender(111)
			s, err := openWithTestFS(t, dir, 111, fsys, me, contendersAlive)
			if err != nil || s == nil {
				t.Fatalf("transient owner error prevented Open: %v, %v (publishes=%d inspections=%d)", s, err, fsys.publishes, fsys.inspects)
			}
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			checkOpenFault(t, fsys)
			assertOwner(t, dir, me)
		})
	}
}

type cleanupBarrierFS struct {
	fileSystem
	dir    string
	listed *barrier
}

func (f *cleanupBarrierFS) ReadDir(path string) ([]os.DirEntry, error) {
	entries, err := f.fileSystem.ReadDir(path)
	if path == f.dir && err == nil {
		f.listed.pause()
	}
	return entries, err
}

func TestFinishOpenContentionWithVanishedClaim(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeSetup(t, dir, nil)
	loserPublish, winnerListed := newBarrier(t), newBarrier(t)
	loserFS := &hookFS{fileSystem: osFileSystem{}, before: func(op, _, to string) error {
		if op == "rename" && to == ownerPath(dir) {
			loserPublish.pause()
		}
		return nil
	}}
	type result struct {
		store *Store
		err   error
	}
	loser, winner := result{}, result{}
	loserDone, winnerDone := make(chan struct{}), make(chan struct{})
	go func() {
		loser.store, loser.err = openWithTestFS(t, dir, 112, loserFS, contender(112), contendersAlive)
		close(loserDone)
	}()
	t.Cleanup(func() { waitSignal(t, loserDone) })
	t.Cleanup(loserPublish.open)
	waitSignal(t, loserPublish.entered)
	winnerFS := &cleanupBarrierFS{fileSystem: osFileSystem{}, dir: dir, listed: winnerListed}
	go func() {
		winner.store, winner.err = openWithTestFS(t, dir, 113, winnerFS, contender(113), contendersAlive)
		close(winnerDone)
	}()
	t.Cleanup(func() { waitSignal(t, winnerDone) })
	t.Cleanup(winnerListed.open)
	t.Cleanup(loserPublish.open)
	waitSignal(t, winnerListed.entered)
	// Cleanup has listed the complete losing claim; let its owner remove it now.
	loserPublish.open()
	waitSignal(t, loserDone)
	winnerListed.open()
	waitSignal(t, winnerDone)
	if loser.store != nil || !errors.Is(loser.err, ErrFolderBusy) {
		t.Fatalf("loser Open: %v, %v", loser.store, loser.err)
	}
	if winner.err != nil || winner.store == nil {
		t.Fatalf("winner Open lost ownership during cleanup: %v, %v", winner.store, winner.err)
	}
	t.Cleanup(func() {
		if err := winner.store.Close(); err != nil {
			t.Error(err)
		}
	})
	assertOwner(t, dir, contender(113))
	other, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: 114}, Alive: contendersAlive})
	if other != nil || !errors.Is(err, ErrFolderBusy) {
		t.Fatalf("successful Open did not stay owner: %v, %v", other, err)
	}
	assertOwner(t, dir, contender(113))
}

func TestWindowsJunctionSafety(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("symlink tests cover this off Windows")
	}
	for _, name := range []string{"wordsets", ".claim-1234567890"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, target := t.TempDir(), t.TempDir()
			makeSetup(t, target, []setupEntry{{Path: ".tmp-old", Data: "outside bytes\n", Age: 61}})
			before := snapshot(t, target, nil)
			link := filepath.Join(dir, name)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "cmd", "/c", "mklink", "/J", filepath.Clean(link), filepath.Clean(target))
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("create junction: %v: %s", err, out)
			}
			now := time.Now().Add(2 * time.Minute)
			s, err := Open(Options{Dir: dir, Now: func() time.Time { return now }, Random: &seededReader{seed: 115}})
			if name == "wordsets" {
				if err == nil || s != nil {
					t.Fatalf("Open accepted wordsets junction: %v, %v", s, err)
				}
				assertReleased(t, dir)
			} else {
				if err != nil || s == nil {
					t.Fatalf("debris junction prevented Open: %v, %v", s, err)
				}
				t.Cleanup(func() {
					if err := s.Close(); err != nil {
						t.Error(err)
					}
				})
				if _, err := os.Lstat(link); err != nil {
					t.Fatalf("debris junction was removed: %v", err)
				}
			}
			after := snapshot(t, target, nil)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("junction target changed: before=%v after=%v", before, after)
			}
		})
	}
}
