package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const key = "0123456789abcdef0123456789abcdef"
const ht1 = "\u05d6\u05e7\u05d6\u05e7"

type output struct {
	mu     sync.Mutex
	b      bytes.Buffer
	change chan struct{}
}

func (o *output) Write(b []byte) (int, error) {
	o.mu.Lock()
	n, err := o.b.Write(b)
	o.mu.Unlock()
	select {
	case o.change <- struct{}{}:
	default:
	}
	return n, err
}

func (o *output) text() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

func TestCommandFlagsAndFailures(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		args []string
		code int
	}{
		{"help", []string{"--help"}, 0},
		{"short-help", []string{"-h"}, 0},
		{"version", []string{"--version"}, 0},
		{"transport", []string{"--transport", "PRIVATE-7f3a"}, 2},
		{"unknown", []string{"--PRIVATE-7f3a"}, 2},
		{"key-required", []string{"--transport", "http"}, 2},
		{"stdio-listen", []string{"--listen", "127.0.0.1:0"}, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), c.args, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
			if code != c.code {
				t.Fatalf("exit %d, want %d", code, c.code)
			}
			if c.name == "version" && stdout.String() != "mordecai-mcp 0.1.0\n" {
				t.Fatal("version output differs")
			}
			if strings.Contains(c.name, "help") && (!strings.Contains(stdout.String(), "--transport") || !strings.Contains(stdout.String(), "MORDECAI_HTTP_KEY")) {
				t.Fatal("help output is missing the flags or environment key policy")
			}
			if c.code == 2 && (stdout.Len() != 0 || !strings.HasPrefix(stderr.String(), "mordecai-mcp: ")) {
				t.Fatal("usage error went to the wrong output channel")
			}
			if strings.Contains(stdout.String()+stderr.String(), "PRIVATE-7f3a") {
				t.Fatal("command echoed invalid input")
			}
		})
	}
}

func TestRefusedBindTouchesNoData(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"0.0.0.0:0", "[::]:0", ":0", "192.0.2.1:0", "127.5.5.5:0"} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "absent")
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"--transport", "http", "--listen", address, "--data-dir", dir}, func(string) string { return key }, strings.NewReader(""), &stdout, &stderr)
			if code != 2 || strings.Contains(stderr.String(), "listening") || strings.Contains(stderr.String(), key) || stdout.Len() != 0 {
				t.Fatal("refused bind has wrong exit, output or key privacy")
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				t.Fatal("refused bind touched the data folder")
			}
		})
	}
}

func TestDataDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := dataDir(dir)
	if err != nil || got != dir {
		t.Fatal("explicit absolute data folder changed")
	}
	got, err = dataDir("relative-folder")
	if err == nil || got != "" {
		t.Fatal("relative data folder was accepted or returned partial output")
	}
	base, baseErr := os.UserConfigDir()
	got, err = dataDir("")
	if baseErr != nil {
		if err == nil || got != "" {
			t.Fatal("missing user config folder did not fail closed")
		}
	} else if err != nil || got != filepath.Join(base, "mordecai-mcp") || !filepath.IsAbs(got) {
		t.Fatal("default data folder differs")
	}
}

func TestBusyFolderAndStoreError(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"busy", "not-directory"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "data")
			var ownerPath string
			var owner []byte
			if mode == "busy" {
				ownerDir := filepath.Join(dir, "mordecai-mcp.owner")
				if err := os.MkdirAll(ownerDir, 0700); err != nil {
					t.Fatal(err)
				}
				token := strings.Repeat("a", 32)
				ownerPath = filepath.Join(ownerDir, token+".json")
				owner = []byte(fmt.Sprintf("{\"pid\":%d,\"token\":%q}\n", os.Getpid(), token))
				if err := os.WriteFile(ownerPath, owner, 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(dir, []byte("Lumen"), 0600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"--data-dir", dir}, func(string) string { return "" }, strings.NewReader(""), &stdout, &stderr)
			if code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatal("store startup error has wrong exit or output")
			}
			if mode == "busy" {
				msg := stderr.String()
				if !strings.Contains(msg, dir) || !strings.Contains(msg, "in use") || !strings.Contains(msg, "owner directory") || !strings.Contains(msg, "SETUP") {
					t.Fatal("busy-folder diagnostic omits the documented recovery information")
				}
				got, err := os.ReadFile(ownerPath)
				if err != nil || !bytes.Equal(got, owner) {
					t.Fatal("command changed another live owner record")
				}
			}
		})
	}
}

func toolBody(t *testing.T, cs *mcp.ClientSession, ctx context.Context, name string, args any) map[string]any {
	t.Helper()
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || r == nil || r.IsError {
		t.Fatalf("tool %s did not succeed", name)
	}
	b, err := json.Marshal(r.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if json.Unmarshal(b, &body) != nil {
		t.Fatal("invalid structured tool output")
	}
	return body
}

func toolsRound(t *testing.T, cs *mcp.ClientSession, ctx context.Context) {
	t.Helper()
	listed, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal("tools/list failed")
	}
	names := []string{}
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"check-translation", "list-wordsets", "make-wordset", "read-wordset", "translate"}) {
		t.Fatal("command does not expose exactly the five tools")
	}
	made := toolBody(t, cs, ctx, "make-wordset", map[string]any{"job_id": "J1", "entries": []map[string]string{{"en": "Lumenprobe", "he": ht1}}})
	id, ok := made["wordset_id"].(string)
	if !ok || id == "" {
		t.Fatal("missing wordset ID")
	}
	prepared := toolBody(t, cs, ctx, "translate", map[string]any{"wordset_id": id, "text": "Lumenprobe", "direction": "en2he"})
	terms, ok := prepared["private_locked_terms"].(string)
	if prepared["direction"] != "en2he" || !ok || terms == "" {
		t.Fatal("prepare result differs")
	}
	for _, c := range []struct {
		translation string
		missing     []any
	}{{"", []any{float64(0)}}, {ht1, []any{}}} {
		checked := toolBody(t, cs, ctx, "check-translation", map[string]any{"wordset_id": id, "text": "Lumenprobe", "translation": c.translation, "direction": "en2he"})
		if !reflect.DeepEqual(checked["applicable_missing"], c.missing) {
			t.Fatal("repair loop differs")
		}
	}
	items := toolBody(t, cs, ctx, "list-wordsets", map[string]any{})
	rows, ok := items["wordsets"].([]any)
	if !ok || len(rows) != 1 || rows[0].(map[string]any)["wordset_id"] != id {
		t.Fatal("list does not contain the created wordset")
	}
	read := toolBody(t, cs, ctx, "read-wordset", map[string]any{"wordset_id": id})
	if !reflect.DeepEqual(read["entries"], []any{map[string]any{"en": "Lumenprobe", "he": ht1}}) {
		t.Fatal("read does not preserve the pair")
	}
}

func TestRunStdio(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	in, input := io.Pipe()
	response, out := io.Pipe()
	stderr := &output{change: make(chan struct{}, 1)}
	done := make(chan int, 1)
	dir := t.TempDir()
	stopped := false
	go func() {
		code := run(ctx, []string{"--transport", "stdio", "--content-filter", "off", "--data-dir", dir}, func(string) string { t.Error("stdio read an environment key"); return "" }, in, out, stderr)
		_ = in.Close()
		_ = out.Close()
		done <- code
	}()
	t.Cleanup(func() {
		cancel()
		_ = input.Close()
		_ = response.Close()
		_ = in.Close()
		_ = out.Close()
		if !stopped {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("stdio command did not stop during cleanup")
			}
		}
	})
	client := mcp.NewClient(&mcp.Implementation{Name: "cmd-test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.IOTransport{Reader: response, Writer: input}, nil)
	if err != nil {
		t.Fatal("command stdio connection failed")
	}
	toolsRound(t, cs, ctx)
	_ = cs.Close()
	cancel()
	select {
	case code := <-done:
		stopped = true
		if code != 0 {
			t.Fatal("stdio cancellation returned failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stdio command did not stop")
	}
	if !strings.Contains(stderr.text(), "mordecai-mcp: transport=stdio content_filter=off") || strings.Contains(stderr.text(), "Lumenprobe") || strings.Contains(stderr.text(), key) {
		t.Fatal("stdio start log differs or carries private input")
	}
}

type authTransport struct{ base http.RoundTripper }

func (tr authTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("Authorization", "Bearer "+key)
	return tr.base.RoundTrip(copy)
}

func TestRunHTTP(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	stderr := &output{change: make(chan struct{}, 1)}
	stdout := &output{change: make(chan struct{}, 1)}
	dir := t.TempDir()
	done := make(chan int, 1)
	stopped := false
	t.Cleanup(func() {
		cancel()
		if !stopped {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("HTTP command did not stop during cleanup")
			}
		}
	})
	go func() {
		done <- run(ctx, []string{"--transport", "http", "--listen", "127.0.0.1:0", "--content-filter", "off", "--data-dir", dir}, func(name string) string {
			if name != "MORDECAI_HTTP_KEY" {
				t.Error("unexpected environment read")
			}
			return key
		}, strings.NewReader(""), stdout, stderr)
	}()
	endpoint := ""
	for endpoint == "" {
		for _, line := range strings.Split(stderr.text(), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 4 && fields[0] == "mordecai-mcp:" && fields[1] == "listening" && fields[3] == "content_filter=off" {
				endpoint = fields[2]
			}
		}
		if endpoint != "" {
			break
		}
		select {
		case <-stderr.change:
		case <-done:
			stopped = true
			t.Fatal("HTTP command ended before its start line")
		case <-ctx.Done():
			t.Fatal("HTTP command start timed out")
		}
	}
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	client := mcp.NewClient(&mcp.Implementation{Name: "cmd-test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: authTransport{base: tr}}}, nil)
	if err != nil {
		t.Fatal("command HTTP connection failed")
	}
	toolsRound(t, cs, ctx)
	_ = cs.Close()
	cancel()
	select {
	case code := <-done:
		stopped = true
		if code != 0 {
			t.Fatal("HTTP cancellation returned failure")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP command did not stop")
	}
	if stdout.text() != "" || strings.Contains(stderr.text(), key) || strings.Contains(stderr.text(), "Lumenprobe") {
		t.Fatal("HTTP command output carries protocol data, terms or a key")
	}
}
