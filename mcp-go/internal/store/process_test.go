package store

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

func runHelper(mode string) int {
	dir := os.Getenv("MORDECAI_STORE_DIR")
	s, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: 70}})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if _, err := fmt.Fprintln(os.Stdout, os.Getpid()); err != nil {
		_ = s.Close()
		return 2
	}
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		_ = s.Close()
		return 2
	}
	switch mode {
	case "owner":
		if err := s.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		return 0
	case "crash":
		s.fs = &hookFS{fileSystem: osFileSystem{}, before: func(op, from, _ string) error {
			if op == "rename" && strings.HasPrefix(filepath.Base(from), ".tmp-") {
				os.Exit(3) // Exit after syncing and closing the temp file, before publishing the new record.
			}
			return nil
		}}
		_, err := s.Create(sampleInput())
		fmt.Fprintln(os.Stderr, "crash hook was not reached:", err)
		_ = s.Close()
		return 2
	default:
		_ = s.Close()
		fmt.Fprintln(os.Stderr, "unknown helper mode")
		return 2
	}
}

type helperProcess struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	done   chan struct{}
	err    error
	stderr bytes.Buffer
	pid    int
}

func childEnvironment(mode, dir string) []string {
	result := []string{}
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		if strings.EqualFold(key, "MORDECAI_STORE_HELPER") || strings.EqualFold(key, "MORDECAI_STORE_DIR") {
			continue
		}
		result = append(result, item)
	}
	return append(result, "MORDECAI_STORE_HELPER="+mode, "MORDECAI_STORE_DIR="+dir)
}

func beginHelper(t *testing.T, mode, dir string) *helperProcess {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	if limit, ok := t.Deadline(); ok && limit.Before(deadline) {
		deadline = limit.Add(-time.Second)
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	p := &helperProcess{done: make(chan struct{})}
	p.cmd = exec.CommandContext(ctx, exe, "-test.run=^$")
	p.cmd.Env = childEnvironment(mode, dir)
	p.cmd.Stderr = &p.stderr
	stdout, err := p.cmd.StdoutPipe()
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	p.stdin, err = p.cmd.StdinPipe()
	if err != nil {
		_ = stdout.Close()
		cancel()
		t.Fatal(err)
	}
	if err := p.cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = p.stdin.Close()
		cancel()
		t.Fatal(err)
	}
	go func() {
		p.err = p.cmd.Wait() // Exactly one Wait, also after every Kill.
		close(p.done)
	}()
	t.Cleanup(func() {
		_ = p.stdin.Close()
		select {
		case <-p.done:
		default:
			_ = p.cmd.Process.Kill()
		}
		cancel()
		waitSignal(t, p.done)
	})
	ready := make(chan struct {
		line string
		err  error
	}, 1)
	go func() {
		line, err := bufio.NewReader(stdout).ReadString('\n')
		ready <- struct {
			line string
			err  error
		}{line, err}
	}()
	select {
	case result := <-ready:
		if result.err != nil {
			waitSignal(t, p.done)
			t.Fatalf("helper did not acquire: %v, %s", result.err, p.stderr.String())
		}
		p.pid, err = strconv.Atoi(strings.TrimSpace(result.line))
		if err != nil || p.pid != p.cmd.Process.Pid {
			t.Fatalf("invalid helper ready marker: %q", result.line)
		}
	case <-ctx.Done():
		t.Fatal("helper readiness deadline exceeded")
	}
	return p
}

func (p *helperProcess) finish(t *testing.T) {
	t.Helper()
	if err := p.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, p.done)
	if p.err != nil {
		t.Fatalf("helper exit: %v, %s", p.err, p.stderr.String())
	}
}

func (p *helperProcess) killAndWait(t *testing.T) {
	t.Helper()
	if err := p.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, p.done)
	if p.err == nil {
		t.Fatal("killed helper exited successfully")
	}
}

func reopenAfterHelperExit(t *testing.T, dir string, seed int) *Store {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: seed}})
		if err == nil {
			t.Cleanup(func() {
				if err := s.Close(); err != nil {
					t.Error(err)
				}
			})
			return s
		}
		if s != nil || !errors.Is(err, ErrFolderBusy) {
			t.Fatalf("reopen after helper exit: %v, %v", s, err)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("reopen after helper exit remained busy after two seconds: %v", err)
		}
		time.Sleep(min(20*time.Millisecond, remaining))
	}
}

func TestSecondProcessRefused(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := beginHelper(t, "owner", dir)
	if !processAlive(p.pid) {
		t.Fatal("live helper was classified dead")
	}
	s, err := Open(Options{Dir: dir, Now: clock, Random: &seededReader{seed: 71}})
	if !errors.Is(err, ErrFolderBusy) || s != nil {
		t.Fatalf("live process did not exclude second owner: %v, %v", s, err)
	}
	p.finish(t)
	_ = openTestStore(t, dir, 72)
}

func TestStaleOwnerAfterKill(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := beginHelper(t, "owner", dir)
	p.killAndWait(t)
	_ = p.cmd.Process.Release()
	deadline := time.Now().Add(2 * time.Second)
	for processAlive(p.pid) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatal("killed and waited helper was still classified alive after two seconds")
		}
		time.Sleep(min(20*time.Millisecond, remaining))
	}
	s := reopenAfterHelperExit(t, dir, 73)
	assertOwner(t, dir, s.owner)
}

func TestWindowsExitedProcessWithOpenHandleIsDead(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "windows" {
		t.Skip("retained process handles affect liveness on Windows")
	}
	p := beginHelper(t, "owner", t.TempDir())
	held, err := os.FindProcess(p.cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	p.killAndWait(t)
	alive := processAlive(p.pid)
	runtime.KeepAlive(held)
	if alive {
		t.Fatal("exited helper with a retained process handle was classified alive")
	}
}

func TestCrashBeforeRename(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	before := openTestStore(t, dir, 74)
	earlier, err := before.Create(sampleInput())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "wordsets", earlier.ID+".json")
	oldBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}
	p := beginHelper(t, "crash", dir)
	if err := p.stdin.Close(); err != nil {
		t.Fatal(err)
	}
	waitSignal(t, p.done)
	_ = p.cmd.Process.Release()
	var exit *exec.ExitError
	if !errors.As(p.err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("interruption did not occur at rename: %v, %s", p.err, p.stderr.String())
	}
	entries, err := os.ReadDir(filepath.Join(dir, "wordsets"))
	if err != nil {
		t.Fatal(err)
	}
	temps := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".tmp-") {
			temps++
			stamp := clock().Add(-61 * time.Second)
			if err := os.Chtimes(filepath.Join(dir, "wordsets", e.Name()), stamp, stamp); err != nil {
				t.Fatal(err)
			}
		}
	}
	if temps != 1 {
		t.Fatalf("crash did not leave exactly the interrupted temp: %d", temps)
	}
	if _, err := os.Stat(filepath.Join(dir, "wordsets", predictedID(70, 16)+".json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("interrupted record was published: %v", err)
	}
	reopened := reopenAfterHelperExit(t, dir, 75)
	got, err := reopened.Get(earlier.ID)
	if err != nil || !reflect.DeepEqual(got, earlier) {
		t.Fatalf("crash changed earlier data: %#v, %v", got, err)
	}
	newBytes, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(newBytes, oldBytes) {
		t.Fatalf("earlier record bytes changed: %v", err)
	}
	all, err := reopened.List()
	if err != nil || !reflect.DeepEqual(all, []wordset.Wordset{earlier}) {
		t.Fatalf("interrupted write affected List: %#v, %v", all, err)
	}
	assertNoTemps(t, dir)
	assertOwner(t, dir, reopened.owner)
}
