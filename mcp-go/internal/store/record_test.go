package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func checkWriteRecordCase(t *testing.T, c contractCase) {
	t.Helper()
	var want struct {
		Value   json.RawMessage   `json:"value"`
		Files   map[string]string `json:"files"`
		Dirs    []string          `json:"dirs"`
		Renamed bool              `json:"renamed"`
	}
	strictDecode(t, c.Want, &want)
	dir := t.TempDir()
	makeSetup(t, dir, nil)
	id := "ws_" + tokenFor(c.In.Seed)
	data := []byte("complete immutable record\n")
	fsys := &hookFS{fileSystem: osFileSystem{}, fault: c.In.Fault}
	renamed, err := writeRecord(fsys, dir, id, data, &seededReader{seed: c.In.Seed})
	checkError(t, err, c.Err)
	if renamed != want.Renamed {
		t.Fatalf("writeRecord renamed=%v, want %v (including error outcomes)", renamed, want.Renamed)
	}
	files := map[string]string{}
	if want.Renamed {
		files["wordsets/"+id+".json"] = string(data)
	}
	got := snapshot(t, dir, nil)
	if !reflect.DeepEqual(got.Files, files) || !reflect.DeepEqual(got.Dirs, []string{"wordsets"}) {
		t.Fatalf("writeRecord left wrong publication/temp state: %#v", got)
	}
	wantAttempts := 0
	switch c.In.Fault {
	case "rename3":
		wantAttempts = 3
	case "rename1":
		wantAttempts = 2
	case "syncdir":
		wantAttempts = 1
	}
	if fsys.rename != wantAttempts {
		t.Fatalf("rename attempts=%d, want %d", fsys.rename, wantAttempts)
	}
}

func TestWriteRecordShortRandom(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 7} {
		dir := t.TempDir()
		makeSetup(t, dir, nil)
		called := false
		fsys := &createProbeFS{fileSystem: osFileSystem{}, called: &called}
		renamed, err := writeRecord(fsys, dir, "ws_"+oldToken, []byte("record\n"), bytes.NewReader(make([]byte, size)))
		want := io.ErrUnexpectedEOF
		if size == 0 {
			want = io.EOF
		}
		if renamed || !errors.Is(err, want) || called {
			t.Fatalf("short entropy: renamed=%v err=%v created=%v", renamed, err, called)
		}
		if got := snapshot(t, dir, nil); len(got.Files) != 0 {
			t.Fatalf("short entropy created files: %v", got.Files)
		}
	}
}

type createProbeFS struct {
	fileSystem
	called *bool
}

func (p *createProbeFS) CreateExcl(name string) (writeFile, error) {
	*p.called = true
	return p.fileSystem.CreateExcl(name)
}

type lifecycleFS struct {
	fileSystem
	events []string
	name   string
	file   writeFile
}

func (p *lifecycleFS) CreateExcl(name string) (writeFile, error) {
	p.events = append(p.events, "create")
	p.name = name
	f, err := p.fileSystem.CreateExcl(name)
	if err != nil {
		return nil, err
	}
	p.file = f
	return &lifecycleFile{writeFile: f, owner: p}, nil
}

func (p *lifecycleFS) Rename(a, b string) error {
	p.events = append(p.events, "rename")
	return p.fileSystem.Rename(a, b)
}

func (p *lifecycleFS) SyncDir(dir string) error {
	p.events = append(p.events, "syncdir")
	return p.fileSystem.SyncDir(dir)
}

type lifecycleFile struct {
	writeFile
	owner *lifecycleFS
}

func (f *lifecycleFile) Write(b []byte) (int, error) {
	f.owner.events = append(f.owner.events, "write")
	return f.writeFile.Write(b)
}

func (f *lifecycleFile) Sync() error {
	f.owner.events = append(f.owner.events, "sync")
	return f.writeFile.Sync()
}

func (f *lifecycleFile) Close() error {
	f.owner.events = append(f.owner.events, "close")
	return f.writeFile.Close()
}

func TestWriteRecordLifecycle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeSetup(t, dir, nil)
	fsys := &lifecycleFS{fileSystem: osFileSystem{}}
	data := []byte("one complete record\n")
	renamed, err := writeRecord(fsys, dir, "ws_"+oldToken, data, bytes.NewReader([]byte{0, 1, 2, 3, 4, 5, 6, 7}))
	if err != nil || !renamed {
		t.Fatalf("writeRecord: %v, %v", renamed, err)
	}
	if want := []string{"create", "write", "sync", "close", "rename", "syncdir"}; !reflect.DeepEqual(fsys.events, want) {
		t.Fatalf("publication lifecycle=%v, want %v", fsys.events, want)
	}
	if filepath.Base(fsys.name) != ".tmp-0001020304050607" || filepath.Dir(fsys.name) != filepath.Join(dir, "wordsets") {
		t.Fatalf("temp name not derived from the supplied eight bytes: %s", fsys.name)
	}
	checkMode(t, filepath.Join(dir, "wordsets", "ws_"+oldToken+".json"), 0600)
}

func TestOwnerClaimCompleteBeforePublish(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	me := contender(20)
	tracked := &lifecycleFS{fileSystem: osFileSystem{}}
	observed := false
	hooks := &hookFS{fileSystem: tracked, before: func(op, from, to string) error {
		if op != "rename" || to != ownerPath(dir) {
			return nil
		}
		observed = true
		if !reflect.DeepEqual(tracked.events, []string{"create", "write", "sync", "close"}) {
			return errors.New("claim was not written, synced and closed before publish")
		}
		data, err := os.ReadFile(filepath.Join(from, me.Token+".json"))
		if err != nil {
			return err
		}
		expected, err := json.Marshal(me)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, append(expected, '\n')) {
			return errors.New("claim was incomplete at publish")
		}
		checkMode(t, from, 0700)
		checkMode(t, filepath.Join(from, me.Token+".json"), 0600)
		return nil
	}}
	if err := acquireOwner(hooks, dir, me, contendersAlive, recordOwnerSleep(t)); err != nil || !observed {
		t.Fatalf("publish complete claim: observed=%v, err=%v", observed, err)
	}
	assertOwner(t, dir, me)
}

func TestOwnerClaimFailureCleansOnlyClaim(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"createexcl", "write", "shortwrite", "sync", "close"} {
		dir := t.TempDir()
		seedOwner(t, dir, contender(21))
		before := snapshot(t, dir, nil)
		fsys := &hookFS{fileSystem: osFileSystem{}, fault: fault}
		if err := acquireOwner(fsys, dir, contender(22), contendersAlive, recordOwnerSleep(t)); err == nil {
			t.Fatalf("%s claim fault succeeded", fault)
		}
		if !reflect.DeepEqual(snapshot(t, dir, nil), before) {
			t.Fatalf("%s claim fault changed the existing owner or leaked a claim", fault)
		}
	}
}

func TestPreRenameFailureClosesTemp(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"write", "shortwrite", "sync", "close", "rename3"} {
		dir := t.TempDir()
		makeSetup(t, dir, nil)
		tracked := &lifecycleFS{fileSystem: osFileSystem{}}
		fsys := &hookFS{fileSystem: tracked, fault: fault}
		renamed, err := writeRecord(fsys, dir, "ws_"+oldToken, []byte("record\n"), &seededReader{})
		if err == nil || renamed {
			t.Fatalf("%s did not fail before publication: %v, %v", fault, renamed, err)
		}
		if tracked.file == nil {
			t.Fatalf("%s did not reach temp creation", fault)
		}
		closed := false
		for _, event := range tracked.events {
			if event == "close" {
				closed = true
			}
		}
		if !closed {
			_ = tracked.file.Close()
			t.Fatalf("%s leaked an open temp file", fault)
		}
		assertNoTemps(t, dir)
	}
}

func TestDecodeRecordCorruption(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "Get") {
		if c.Err == nil || *c.Err != "sentinel:wordset.ErrCorrupt" {
			continue
		}
		got, err := decodeRecord(c.In.ID, setupBytes(t, c.In.Setup[0]))
		if !errors.Is(err, wordset.ErrCorrupt) || !reflect.DeepEqual(got, wordset.Wordset{}) {
			t.Fatalf("%s: nonzero or non-corrupt decode: %#v, %v", c.Name, got, err)
		}
	}
}

func assertNoTemps(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "wordsets"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			t.Errorf("left temporary file %s", e.Name())
		}
	}
}
