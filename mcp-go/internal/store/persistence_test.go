package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func TestCreateGetRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 50)
	in := sampleInput()
	before, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	w, err := s.Create(in)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(in)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("Create mutated caller input: %v", err)
	}
	got, err := s.Get(w.ID)
	if err != nil || !reflect.DeepEqual(got, w) {
		t.Fatalf("round trip: %#v, %v", got, err)
	}
	all, err := s.List()
	if err != nil || !reflect.DeepEqual(all, []wordset.Wordset{w}) {
		t.Fatalf("round trip List: %#v, %v", all, err)
	}
}

func TestRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 51)
	w, err := s.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "wordsets", w.ID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openTestStore(t, dir, 52)
	got, err := reopened.Get(w.ID)
	if err != nil || !reflect.DeepEqual(got, w) {
		t.Fatalf("restart Get: %#v, %v", got, err)
	}
	all, err := reopened.List()
	if err != nil || !reflect.DeepEqual(all, []wordset.Wordset{w}) {
		t.Fatalf("restart List: %#v, %v", all, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("restart changed record bytes: %v", err)
	}
}

func TestInterruptedWrite(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"createexcl", "write", "shortwrite", "sync", "close", "rename3"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			s := openTestStore(t, dir, 53)
			earlier, err := s.Create(sampleInput())
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "wordsets", earlier.ID+".json")
			oldBytes, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s.fs = &hookFS{fileSystem: osFileSystem{}, fault: fault}
			got, err := s.Create(sampleInput())
			if err == nil || !reflect.DeepEqual(got, wordset.Wordset{}) {
				t.Fatalf("pre-rename failure: %#v, %v", got, err)
			}
			if _, err := os.Stat(filepath.Join(dir, "wordsets", predictedID(53, 40)+".json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("pre-rename failure published a record: %v", err)
			}
			assertNoTemps(t, dir)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			reopened := openTestStore(t, dir, 54)
			all, err := reopened.List()
			if err != nil || !reflect.DeepEqual(all, []wordset.Wordset{earlier}) {
				t.Fatalf("failed write changed reopened List: %#v, %v", all, err)
			}
			old, err := reopened.Get(earlier.ID)
			if err != nil || !reflect.DeepEqual(old, earlier) {
				t.Fatalf("failed write changed earlier wordset: %#v, %v", old, err)
			}
			newBytes, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(newBytes, oldBytes) {
				t.Fatalf("failed write changed earlier bytes: %v", err)
			}
		})
	}
}

func TestRenameRetry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openTestStore(t, dir, 55)
	fsys := &hookFS{fileSystem: osFileSystem{}, fault: "rename1"}
	s.fs = fsys
	w, err := s.Create(sampleInput())
	if err != nil || fsys.rename != 2 {
		t.Fatalf("retry: attempts=%d, error=%v", fsys.rename, err)
	}
	got, err := s.Get(w.ID)
	if err != nil || !reflect.DeepEqual(got, w) {
		t.Fatalf("successful retry not readable: %#v, %v", got, err)
	}
	assertNoTemps(t, dir)
}

func TestCorruptRecord(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Get") {
		if c.Err == nil || *c.Err != "sentinel:wordset.ErrCorrupt" {
			continue
		}
		dir := t.TempDir()
		makeSetup(t, dir, c.In.Setup)
		s := openTestStore(t, dir, 56)
		w, err := s.Get(c.In.ID)
		if !errors.Is(err, wordset.ErrCorrupt) || !reflect.DeepEqual(w, wordset.Wordset{}) {
			t.Fatalf("%s Get: %#v, %v", c.Name, w, err)
		}
		all, err := s.List()
		if !errors.Is(err, wordset.ErrCorrupt) || all != nil {
			t.Fatalf("%s List: %#v, %v", c.Name, all, err)
		}
	}
}
