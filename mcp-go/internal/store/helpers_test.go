package store

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

const testNow int64 = 1790000000
const oldToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type faultError string

func (e faultError) Error() string { return string(e) }

const injectedFault faultError = "injected store fault"

// Entropy is a reproducible byte stream, independent of read boundaries.
type seededReader struct {
	seed   int
	offset int
}

func (r *seededReader) Read(p []byte) (int, error) {
	for i := range p {
		block := sha256.Sum256([]byte(fmt.Sprintf("%d:%d", r.seed, r.offset/32)))
		p[i] = block[r.offset%32]
		r.offset++
	}
	return len(p), nil
}

func tokenFor(seed int) string {
	var b [16]byte
	_, _ = io.ReadFull(&seededReader{seed: seed}, b[:])
	return hex.EncodeToString(b[:])
}

func clock() time.Time { return time.Unix(testNow, 900000000) }

func recordOwnerSleep(t *testing.T) func(time.Duration) {
	t.Helper()
	var delays []time.Duration
	next, remaining := 25*time.Millisecond, 2*time.Second
	return func(delay time.Duration) {
		want := min(next, remaining)
		delays = append(delays, delay)
		if len(delays) > 7 || delay != want || delay <= 0 {
			t.Errorf("owner retry delay=%v, want %v; waits=%v", delay, want, delays)
		}
		remaining -= delay
		next *= 2
		if remaining < 0 {
			t.Errorf("owner retries exceeded two seconds: %v", delays)
		}
	}
}

func sampleInput() wordset.CreateInput {
	in := wordset.CreateInput{JobID: "J1", Languages: [2]string{"en", "he"}, ExpiresIn: 600}
	if err := json.Unmarshal([]byte(`[{"A":"Lumen","B":"\u05d6\u05e7\u05d6\u05e7"}]`), &in.Entries); err != nil {
		panic(err) // A fixed synthetic test literal, never caller input.
	}
	return in
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func setupBytes(t *testing.T, e setupEntry) []byte {
	t.Helper()
	if e.DataB64 == "" {
		return []byte(e.Data)
	}
	data, err := base64.StdEncoding.DecodeString(e.DataB64)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeSetup(t *testing.T, dir string, entries []setupEntry) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "wordsets"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		path := filepath.Join(dir, filepath.FromSlash(e.Path))
		if e.Dir {
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
		} else {
			mustWrite(t, path, setupBytes(t, e))
		}
	}
	// Set directory mtimes last: adding their children changes their mtimes.
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		stamp := clock().Add(-time.Duration(e.Age) * time.Second)
		if err := os.Chtimes(filepath.Join(dir, filepath.FromSlash(e.Path)), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
}

func snapshot(t *testing.T, dir string, value any) caseResult {
	t.Helper()
	out := caseResult{Value: value, Files: map[string]string{}, Dirs: []string{}}
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// MkdirTemp's suffix is OS-selected, not a protocol value.
		if strings.HasPrefix(rel, "scratch-") {
			parts := strings.SplitN(rel, "/", 2)
			rel = "scratch-<unique>"
			if len(parts) == 2 {
				rel += "/" + parts[1]
			}
		}
		if entry.IsDir() {
			out.Dirs = append(out.Dirs, rel)
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			if out.FilesB64 == nil {
				out.FilesB64 = map[string]string{}
			}
			out.FilesB64[rel] = base64.StdEncoding.EncodeToString(data)
			return nil
		}
		if strings.HasPrefix(rel, "mordecai-mcp.owner/") {
			var owner ownerRecord
			if json.Unmarshal(data, &owner) == nil && owner.PID == os.Getpid() {
				owner.PID = 1 // A positive own PID; its OS-selected number is not recorded.
				data, err = json.Marshal(owner)
				if err != nil {
					return err
				}
				data = append(data, '\n')
			}
		}
		out.Files[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out.Dirs)
	return out
}

// hookFS injects only faults and scheduling barriers; ordinary I/O uses the real adapter.
type hookFS struct {
	fileSystem
	before func(op, a, b string) error
	after  func(op, a, b string, err error)
	fault  string
	mu     sync.Mutex
	rename int
}

func (h *hookFS) Rename(a, b string) error {
	if h.before != nil {
		if err := h.before("rename", a, b); err != nil {
			return err
		}
	}
	if strings.HasPrefix(filepath.Base(a), ".tmp-") {
		h.mu.Lock()
		h.rename++
		n := h.rename
		h.mu.Unlock()
		if h.fault == "rename3" || h.fault == "rename1" && n == 1 {
			return injectedFault
		}
	}
	err := h.fileSystem.Rename(a, b)
	if h.after != nil {
		h.after("rename", a, b, err)
	}
	return err
}

func (h *hookFS) Remove(a string) error {
	if h.before != nil {
		if err := h.before("remove", a, ""); err != nil {
			return err
		}
	}
	err := h.fileSystem.Remove(a)
	if h.after != nil {
		h.after("remove", a, "", err)
	}
	return err
}

func (h *hookFS) CreateExcl(a string) (writeFile, error) {
	if h.fault == "createexcl" {
		return nil, injectedFault
	}
	f, err := h.fileSystem.CreateExcl(a)
	if err != nil {
		return nil, err
	}
	return &faultFile{writeFile: f, fault: h.fault}, nil
}

func (h *hookFS) SyncDir(a string) error {
	if h.fault == "syncdir" {
		return injectedFault
	}
	return h.fileSystem.SyncDir(a)
}

type faultFile struct {
	writeFile
	fault string
}

func (f *faultFile) Write(p []byte) (int, error) {
	if f.fault == "write" || f.fault == "shortwrite" {
		n, err := f.writeFile.Write(p[:len(p)/2])
		if err != nil {
			return n, err
		}
		if f.fault == "write" {
			return n, injectedFault
		}
		return n, nil
	}
	return f.writeFile.Write(p)
}

func (f *faultFile) Sync() error {
	if f.fault == "sync" {
		return injectedFault
	}
	return f.writeFile.Sync()
}

func (f *faultFile) Close() error {
	err := f.writeFile.Close()
	if f.fault == "close" {
		return injectedFault
	}
	return err
}

func runCase(t *testing.T, function string, in caseInput) (caseResult, error) {
	t.Helper()
	dir := t.TempDir()
	makeSetup(t, dir, in.Setup)
	random := &seededReader{seed: in.Seed}
	fsys := &hookFS{fileSystem: osFileSystem{}, fault: in.Fault}
	s := &Store{dir: dir, now: clock, random: random, fs: fsys, owner: ownerRecord{PID: os.Getpid(), Token: tokenFor(in.Seed)}, closed: in.Closed}
	var value any
	var err error
	var published *bool
	var sleeps []int64
	switch function {
	case "Error":
		value = Error(in.Text).Error()
	case "Open":
		path := dir
		if in.Relative {
			path = "relative-data"
		}
		alive := func(pid int) bool {
			for _, live := range in.Alive {
				if pid == live {
					return true
				}
			}
			return false
		}
		if strings.HasPrefix(in.Fault, "open-") {
			openFS := &openFaultFS{fileSystem: osFileSystem{}, dir: dir, path: filepath.Join(dir, filepath.FromSlash(in.Path)), fault: in.Fault}
			s, err = openWithTestFS(t, dir, in.Seed, openFS, ownerRecord{PID: os.Getpid(), Token: tokenFor(in.Seed)}, alive)
			if err == nil {
				checkOpenFault(t, openFS)
			}
			for _, delay := range openFS.sleeps {
				sleeps = append(sleeps, delay.Milliseconds())
			}
			if s != nil {
				random = s.random.(*seededReader)
			}
		} else {
			s, err = Open(Options{Dir: path, Now: clock, Random: random, Alive: alive})
		}
		value = s != nil
		if s != nil {
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			if s.dir != dir || s.now == nil || !s.now().Equal(clock()) || s.random != random || s.fs == nil || s.closed || s.owner.PID != os.Getpid() || s.owner.Token != tokenFor(in.Seed) {
				t.Fatal("Open did not retain the constructor values and current owner identity")
			}
			data, readErr := os.ReadFile(filepath.Join(ownerPath(dir), s.owner.Token+".json"))
			expected, marshalErr := json.Marshal(s.owner)
			if readErr != nil || marshalErr != nil || string(data) != string(append(expected, '\n')) {
				t.Fatalf("Open published a noncanonical or incorrect own record: %q, %v, %v", data, readErr, marshalErr)
			}
		}
	case "Close":
		err = s.Close()
		if err == nil {
			err = s.Close()
		}
	case "Create":
		if in.Fault != "" {
			published = new(bool)
			fsys.after = func(op, from, _ string, err error) {
				if op == "rename" && strings.HasPrefix(filepath.Base(from), ".tmp-") && err == nil {
					*published = true
				}
			}
		}
		value, err = s.Create(in.Input)
	case "Get":
		value, err = s.Get(in.ID)
	case "List":
		value, err = s.List()
	default:
		path := filepath.Join(dir, filepath.FromSlash(in.Path))
		target := filepath.Join(dir, filepath.FromSlash(in.Target))
		switch function {
		case "Mkdir":
			err = fsys.Mkdir(path)
			if err == nil {
				checkMode(t, path, 0700)
			}
		case "MkdirTemp":
			var made string
			made, err = fsys.MkdirTemp(dir, "scratch-")
			if err == nil {
				// Dir cleans Windows separators; TempDir may retain GOTMPDIR's slashes.
				value = filepath.Dir(made) == filepath.Clean(dir) && strings.HasPrefix(filepath.Base(made), "scratch-")
				checkMode(t, made, 0700)
			}
		case "CreateExcl":
			var f writeFile
			f, err = fsys.CreateExcl(path)
			if err == nil {
				_, err = f.Write([]byte(in.Text))
				if err == nil {
					err = f.Sync()
				}
				err = errors.Join(err, f.Close())
				checkMode(t, path, 0600)
			}
		case "Rename":
			err = fsys.Rename(path, target)
		case "Remove":
			err = fsys.Remove(path)
		case "RemoveAll":
			err = fsys.RemoveAll(path)
		case "ReadFile":
			var b []byte
			b, err = fsys.ReadFile(path)
			if err == nil {
				value = string(b)
			}
		case "ReadDir":
			var entries []os.DirEntry
			entries, err = fsys.ReadDir(path)
			if err == nil {
				names := []string{}
				for _, e := range entries {
					names = append(names, e.Name())
				}
				value = names
			}
		case "Stat":
			var info os.FileInfo
			info, err = fsys.Stat(path)
			if err == nil {
				value = struct {
					Name string `json:"name"`
					Size int64  `json:"size"`
					Dir  bool   `json:"dir"`
				}{info.Name(), info.Size(), info.IsDir()}
			}
		case "SyncDir":
			err = fsys.SyncDir(path)
		default:
			t.Fatalf("no consumer for %s", function)
		}
	}
	out := snapshot(t, dir, value)
	out.Renamed = published
	out.Sleeps = sleeps
	return out, err
}

func checkMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return // Windows mode bits do not represent POSIX permissions.
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != want {
		t.Fatalf("mode for %s: %v, want %o", filepath.Base(path), err, want)
	}
}
