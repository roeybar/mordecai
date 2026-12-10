package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

type debrisFaultFS struct {
	fileSystem
	enumerate string
	stat      string
	remove    string
}

func (f *debrisFaultFS) ReadDir(path string) ([]os.DirEntry, error) {
	if path == f.enumerate {
		return nil, injectedFault
	}
	return f.fileSystem.ReadDir(path)
}

func (f *debrisFaultFS) Stat(path string) (os.FileInfo, error) {
	if path == f.stat {
		return nil, injectedFault
	}
	return f.fileSystem.Stat(path)
}

func (f *debrisFaultFS) Remove(path string) error {
	if path == f.remove {
		return injectedFault
	}
	return f.fileSystem.Remove(path)
}

func assertReleased(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(ownerPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed Open left ownership behind: %v", err)
	}
}

func TestDebrisInspectionFailureReleasesOwner(t *testing.T) {
	t.Parallel()
	for _, point := range []string{"root-enumeration", "records-enumeration", "record-directory-stat", "debris-stat"} {
		t.Run(point, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			s := openTestStore(t, dir, 101)
			path := filepath.Join(dir, "wordsets", ".tmp-old")
			mustWrite(t, path, []byte("keep\n"))
			fsys := &debrisFaultFS{fileSystem: osFileSystem{}}
			switch point {
			case "root-enumeration":
				fsys.enumerate = dir
			case "records-enumeration":
				fsys.enumerate = filepath.Join(dir, "wordsets")
			case "record-directory-stat":
				fsys.stat = filepath.Join(dir, "wordsets")
			case "debris-stat":
				fsys.stat = path
			}
			s.fs = fsys
			got, err := finishOpen(s)
			if got != nil || !errors.Is(err, injectedFault) {
				t.Fatalf("inspection failure: %v, %v", got, err)
			}
			assertReleased(t, dir)
			data, err := os.ReadFile(path)
			if err != nil || string(data) != "keep\n" {
				t.Fatalf("inspection error changed a file: %q, %v", data, err)
			}
		})
	}
}

func TestDebrisRemovalFailureIsBestEffort(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"wordsets/.tmp-old", ".stale-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.json", ".released-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.json", ".claim-3"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			s := openTestStore(t, dir, 102)
			path := filepath.Join(dir, filepath.FromSlash(name))
			entry := setupEntry{Path: name, Data: "keep\n", Age: 61}
			if name == ".claim-3" {
				entry.Dir, entry.Data = true, ""
			}
			makeSetup(t, dir, []setupEntry{entry})
			before := snapshot(t, dir, nil)
			s.fs = &debrisFaultFS{fileSystem: osFileSystem{}, remove: path}
			got, err := finishOpen(s)
			if err != nil || got != s {
				t.Fatalf("best-effort removal prevented Open: %v, %v", got, err)
			}
			if !reflect.DeepEqual(snapshot(t, dir, nil), before) {
				t.Fatal("failed debris removal changed ownership or debris")
			}
		})
	}
}

const releaseFault faultError = "injected release failure"

func TestDebrisFailureJoinsReleaseFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 103)
	s.fs = &debrisFaultFS{
		fileSystem: &hookFS{fileSystem: osFileSystem{}, before: func(op, from, _ string) error {
			if op == "rename" && from == filepath.Join(ownerPath(dir), s.owner.Token+".json") {
				return releaseFault
			}
			return nil
		}},
		enumerate: dir,
	}
	got, err := finishOpen(s)
	if got != nil || !errors.Is(err, injectedFault) || !errors.Is(err, releaseFault) {
		t.Fatalf("Open did not join inspection/release errors: %v, %v", got, err)
	}
	if _, err := s.Create(sampleInput()); !errors.Is(err, ErrClosed) {
		t.Fatalf("failed Open left a usable store: %v", err)
	}
	s.fs = osFileSystem{}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	assertReleased(t, dir)
}

func TestDebrisClaimDirectoriesAreNotRecursed(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeSetup(t, dir, []setupEntry{
		{Path: ".claim-1", Dir: true, Age: 61},
		{Path: ".claim-2", Dir: true, Age: 61},
		{Path: ".claim-2/claim.json", Data: "complete claim\n", Age: 61},
		{Path: "wordsets/.tmp-old", Data: "old temp\n", Age: 61},
	})
	_ = openTestStore(t, dir, 104)
	for _, path := range []string{".claim-1", "wordsets/.tmp-old"} {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(path))); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("old removable debris remains at %s: %v", path, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ".claim-2", "claim.json"))
	if err != nil || string(data) != "complete claim\n" {
		t.Fatalf("cleanup recursed into a claim directory: %q, %v", data, err)
	}
}

func TestDebrisSymlinkIsSkipped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeSetup(t, dir, nil)
	target := filepath.Join(t.TempDir(), "target")
	mustWrite(t, target, []byte("outside bytes\n"))
	stamp := clock().Add(-61 * time.Second)
	if err := os.Chtimes(target, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "wordsets", ".tmp-link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("OS refused symlink creation: %v", err)
	}
	_ = openTestStore(t, dir, 105)
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("debris symlink was changed: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "outside bytes\n" {
		t.Fatalf("debris cleanup changed the link target: %q, %v", data, err)
	}
}

func TestWordsetsSymlinkIsRefused(t *testing.T) {
	t.Parallel()
	dir, target := t.TempDir(), t.TempDir()
	mustWrite(t, filepath.Join(target, ".tmp-old"), []byte("outside bytes\n"))
	if err := os.Symlink(target, filepath.Join(dir, "wordsets")); err != nil {
		t.Skipf("OS refused directory symlink creation: %v", err)
	}
	s, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: 106}})
	if err == nil || s != nil {
		t.Fatalf("Open followed a wordsets symlink: %v, %v", s, err)
	}
	assertReleased(t, dir)
	data, err := os.ReadFile(filepath.Join(target, ".tmp-old"))
	if err != nil || string(data) != "outside bytes\n" {
		t.Fatalf("Open touched a linked record directory: %q, %v", data, err)
	}
}

func TestWordsetsPlainFileIsRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 107)
	path := filepath.Join(dir, "wordsets")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, path, []byte("plain file\n"))
	got, err := finishOpen(s)
	if err == nil || got != nil {
		t.Fatalf("Open accepted a plain record-directory file: %v, %v", got, err)
	}
	assertReleased(t, dir)
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "plain file\n" {
		t.Fatalf("Open changed the plain file: %q, %v", data, err)
	}
}

func TestCloseRetriesFailedRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 108)
	name := filepath.Join(ownerPath(dir), s.owner.Token+".json")
	attempts := 0
	s.fs = &hookFS{fileSystem: osFileSystem{}, before: func(op, from, _ string) error {
		if op == "rename" && from == name {
			attempts++
			if attempts == 1 {
				return injectedFault
			}
		}
		return nil
	}}
	if err := s.Close(); !errors.Is(err, injectedFault) || !s.closed || s.released {
		t.Fatalf("failed release state: closed=%v released=%v error=%v", s.closed, s.released, err)
	}
	if w, err := s.Create(sampleInput()); !errors.Is(err, ErrClosed) || !reflect.DeepEqual(w, wordset.Wordset{}) {
		t.Fatalf("Create after failed release: %#v, %v", w, err)
	}
	if w, err := s.Get("ws_" + oldToken); !errors.Is(err, ErrClosed) || !reflect.DeepEqual(w, wordset.Wordset{}) {
		t.Fatalf("Get after failed release: %#v, %v", w, err)
	}
	if all, err := s.List(); !errors.Is(err, ErrClosed) || all != nil {
		t.Fatalf("List after failed release: %#v, %v", all, err)
	}
	if err := s.Close(); err != nil || !s.released || attempts != 2 {
		t.Fatalf("retry release: released=%v attempts=%d error=%v", s.released, attempts, err)
	}
	if err := s.Close(); err != nil || attempts != 2 {
		t.Fatalf("successful Close was not idempotent: attempts=%d error=%v", attempts, err)
	}
	assertReleased(t, dir)
}
