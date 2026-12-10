// Command e2e checks the stdio and loopback HTTP command (docs/EXPOSITION.md section 6.1).
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const privateMarker = "PRIVATE-7f3a"
const ht1 = "\u05d6\u05e7\u05d6\u05e7"
const gt1 = "\u03b6\u03bf\u03c1\u03b2\u03ac\u03ba"
const rt1 = "\u043b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
const rt1c = "\u041b\u044e\u043c\u0435\u043d\u043f\u0440\u043e\u0431"
const genericRulesHash = "5b6c71105389538f908291ef8bedb4c127c51703ec124799bf8bcd5f176d99ee"

func main() { os.Exit(run(os.Args[1:], os.Stdout)) }

func run(args []string, out io.Writer) int {
	flags := flag.NewFlagSet("e2e", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	bin := flags.String("bin", "", "command under test")
	if flags.Parse(args) != nil || *bin == "" || flags.NArg() != 0 {
		fmt.Fprintln(out, "FAIL setup: -bin is required")
		return 1
	}
	var entropy [32]byte
	if _, err := io.ReadFull(rand.Reader, entropy[:]); err != nil {
		fmt.Fprintln(out, "FAIL setup: cannot mint the in-memory key")
		return 1
	}
	key := hex.EncodeToString(entropy[:])
	root, err := os.MkdirTemp("", "mordecai-e2e-")
	if err != nil {
		fmt.Fprintln(out, "FAIL setup: cannot create temporary data folders")
		return 1
	}
	defer os.RemoveAll(root)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	failed := false
	report := func(name string, check func() error) {
		if err := check(); err != nil {
			failed = true
			fmt.Fprintf(out, "FAIL %s: %s\n", name, err)
		} else {
			fmt.Fprintf(out, "PASS %s\n", name)
		}
	}
	report("bind_refused", func() error {
		for i, address := range []string{"0.0.0.0:0", "[::]:0", "192.0.2.1:0", ":0", "127.5.5.5:0"} {
			dir := filepath.Join(root, fmt.Sprintf("refused-%d", i))
			p, err := start(ctx, *bin, "http", dir, address, key)
			if err != nil {
				return err
			}
			code, err := p.exit(ctx)
			p.stop()
			if err != nil || code != 2 || bytes.Contains(p.stderr.bytes(), []byte("listening")) {
				return errors.New("unsafe address did not exit 2 before listening")
			}
			if _, err := os.Lstat(dir); !os.IsNotExist(err) {
				return errors.New("refused bind touched a data folder")
			}
		}
		return nil
	})
	report("key_required", func() error {
		p, err := start(ctx, *bin, "http", filepath.Join(root, "no-key"), "127.0.0.1:0", "")
		if err != nil {
			return err
		}
		defer p.stop()
		code, err := p.exit(ctx)
		if err != nil || code != 2 || bytes.Contains(p.stderr.bytes(), []byte("listening")) {
			return errors.New("HTTP without an environment key did not exit 2")
		}
		return nil
	})

	data := filepath.Join(root, "persistent")
	httpProcess, httpErr := start(ctx, *bin, "http", data, "127.0.0.1:0", key)
	endpoint := ""
	if httpErr == nil {
		defer httpProcess.stop()
		endpoint, httpErr = httpProcess.endpoint(ctx)
	}
	tr := &http.Transport{Proxy: nil}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	httpReady := func() error {
		if httpErr != nil {
			return errors.New("HTTP server did not start")
		}
		return nil
	}
	for _, c := range []struct{ name, token string }{{"no_key", ""}, {"wrong_key", "wrong-" + key}} {
		report(c.name, func() error {
			if err := httpReady(); err != nil {
				return err
			}
			for _, body := range []string{
				`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
				`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`,
				`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"translate","arguments":{}}}`,
			} {
				status, headers, b, err := post(ctx, client, endpoint, "", c.token, body)
				if err != nil || status != 401 || headers.Get("WWW-Authenticate") != "Bearer" || !jsonEqual(b, []byte(`{"error":{"code":"AUTH_REQUIRED","status":401}}`)) || bytes.Contains(b, []byte("resource_metadata")) {
					return errors.New("unauthorised MCP method did not return the exact 401 boundary")
				}
			}
			return nil
		})
	}
	report("no_oauth", func() error {
		if err := httpReady(); err != nil {
			return err
		}
		base := strings.TrimSuffix(endpoint, "/mcp")
		for _, path := range []string{"/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/.well-known/oauth-authorization-server", "/register", "/authorize", "/token"} {
			for _, method := range []string{"GET", "POST"} {
				for _, token := range []string{"", key} {
					r, _ := http.NewRequestWithContext(ctx, method, base+path, nil)
					if token != "" {
						r.Header.Set("Authorization", "Bearer "+token)
					}
					resp, err := client.Do(r)
					if err != nil {
						return errors.New("OAuth-absence request failed")
					}
					b, err := readResponse(resp)
					if err != nil || resp.StatusCode != 404 || !jsonEqual(b, []byte(`{"error":{"code":"PROTOCOL_ERROR","status":404}}`)) || strings.Contains(resp.Header.Get("WWW-Authenticate"), "resource_metadata") {
						return errors.New("an OAuth route or metadata challenge is exposed")
					}
				}
			}
		}
		return nil
	})
	report("bad_host", func() error {
		if err := httpReady(); err != nil {
			return err
		}
		status, _, b, err := post(ctx, client, endpoint, privateMarker, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
		if err != nil || status != 421 || bytes.Contains(b, []byte(privateMarker)) || !jsonEqual(b, []byte(`{"error":{"code":"HOST_DENIED","status":421}}`)) {
			return errors.New("bad Host was admitted or echoed")
		}
		return nil
	})
	wordsetID := ""
	report("tools_http", func() error {
		if err := httpReady(); err != nil {
			return err
		}
		cs, err := httpSession(ctx, endpoint, client, key)
		if err != nil {
			return err
		}
		defer cs.Close()
		wordsetID, err = toolsRound(ctx, cs)
		return err
	})
	report("no_echo_http", func() error {
		if err := httpReady(); err != nil {
			return err
		}
		for _, body := range badFrames() {
			_, _, b, err := post(ctx, client, endpoint, "", key, body)
			if err != nil || !safeFailure(b) || bytes.Contains(b, []byte(key)) {
				return errors.New("HTTP private-input failure was echoed or not sanitised")
			}
		}
		if bytes.Contains(httpProcess.stdout.bytes(), []byte(key)) || bytes.Contains(httpProcess.stderr.bytes(), []byte(key)) || bytes.Contains(httpProcess.stderr.bytes(), []byte(privateMarker)) || httpProcess.stdout.overflowed() || httpProcess.stderr.overflowed() {
			return errors.New("HTTP process logged a key or private input, or exceeded the log cap")
		}
		return nil
	})
	if httpProcess != nil {
		httpProcess.stop() // Kill, then join Wait; restart must recover a stale owner.
	}

	var stdioProcess *process
	var stdioSession *mcp.ClientSession
	report("restart", func() error {
		if httpErr != nil || wordsetID == "" {
			return errors.New("HTTP wordset prerequisite failed")
		}
		var err error
		stdioProcess, stdioSession, err = stdioConnect(ctx, *bin, data, key)
		if err != nil {
			return err
		}
		body, err := tool(ctx, stdioSession, "read-wordset", map[string]any{"wordset_id": wordsetID})
		if err != nil || !reflect.DeepEqual(body["entries"], []any{map[string]any{"en": "Lumenprobe", "he": ht1}}) {
			return errors.New("restart did not preserve the complete wordset")
		}
		return nil
	})
	defer func() {
		if stdioSession != nil {
			_ = stdioSession.Close()
		}
		if stdioProcess != nil {
			stdioProcess.stop()
		}
	}()
	report("second_process", func() error {
		if stdioProcess == nil || stdioSession == nil {
			return errors.New("owning stdio process prerequisite failed")
		}
		p, err := start(ctx, *bin, "stdio", data, "", key)
		if err != nil {
			return err
		}
		defer p.stop()
		code, err := p.exit(ctx)
		if err != nil || code != 1 || !bytes.Contains(p.stderr.bytes(), []byte("in use")) {
			return errors.New("a second process did not refuse the owned folder")
		}
		return nil
	})
	report("tools_stdio", func() error {
		// Run independently as well when restart failed, so a broken HTTP path
		// cannot hide a stdio failure in the RED run.
		p, cs, err := stdioConnect(ctx, *bin, filepath.Join(root, "stdio-tools"), key)
		if err != nil {
			return err
		}
		defer p.stop()
		defer cs.Close()
		_, err = toolsRound(ctx, cs)
		return err
	})
	report("no_echo_stdio", func() error { return noEchoStdio(ctx, *bin, root, key) })
	report("http_listener_forms", func() error {
		p, err := start(ctx, *bin, "http", filepath.Join(root, "localhost"), "localhost:0", key)
		if err != nil {
			return err
		}
		defer p.stop()
		endpoint, err := p.endpoint(ctx)
		if err != nil {
			return err
		}
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() != "127.0.0.1" || u.Port() == "" {
			return errors.New("localhost did not bind to 127.0.0.1")
		}
		for _, host := range []string{"localhost:" + u.Port(), "127.0.0.1:" + u.Port()} {
			status, _, b, err := post(ctx, client, endpoint, host, key, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
			if err != nil || status != 200 || !bytes.Contains(b, []byte(`"tools"`)) {
				return errors.New("an accepted listener authority did not serve tools/list")
			}
		}
		return nil
	})
	report("tools_any_language", func() error {
		p, cs, err := stdioConnect(ctx, *bin, filepath.Join(root, "any-language"), key)
		if err != nil {
			return err
		}
		defer p.stop()
		defer cs.Close()
		return anyLanguage(ctx, cs)
	})
	if failed {
		return 1
	}
	return 0
}

type logBuffer struct {
	mu     sync.Mutex
	b      bytes.Buffer
	change chan struct{}
	full   bool
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	// Capture is bounded even if a broken command writes an unbounded log.
	if b.b.Len()+len(p) <= 2<<20 {
		_, _ = b.b.Write(p)
	} else {
		b.full = true
	}
	b.mu.Unlock()
	select {
	case b.change <- struct{}{}:
	default:
	}
	return len(p), nil
}

func (b *logBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.b.Bytes())
}

func (b *logBuffer) overflowed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.full
}

type process struct {
	cmd            *exec.Cmd
	in             io.WriteCloser
	out            *io.PipeReader
	stdout, stderr logBuffer
	done           chan struct{}
	stopOnce       sync.Once
	cancel         context.CancelFunc
}

func start(ctx context.Context, bin, transport, dir, address, key string) (*process, error) {
	childCtx, cancel := context.WithCancel(ctx)
	args := []string{"--transport", transport, "--data-dir", dir, "--content-filter", "off"}
	if transport == "http" {
		args = append(args, "--listen", address)
	}
	p := &process{cmd: exec.CommandContext(childCtx, bin, args...), done: make(chan struct{}), cancel: cancel}
	p.stdout.change = make(chan struct{}, 1)
	p.stderr.change = make(chan struct{}, 1)
	env := []string{}
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		if !strings.EqualFold(name, "MORDECAI_HTTP_KEY") {
			env = append(env, value)
		}
	}
	if key != "" {
		env = append(env, "MORDECAI_HTTP_KEY="+key)
	}
	p.cmd.Env = env
	p.cmd.Stderr = &p.stderr
	var pipeWriter *io.PipeWriter
	if transport == "stdio" {
		p.out, pipeWriter = io.Pipe()
		p.cmd.Stdout = io.MultiWriter(&p.stdout, pipeWriter)
	} else {
		p.cmd.Stdout = &p.stdout
	}
	var err error
	p.in, err = p.cmd.StdinPipe()
	if err == nil {
		err = p.cmd.Start()
	}
	if err != nil {
		cancel()
		if p.in != nil {
			_ = p.in.Close()
		}
		if p.out != nil {
			_ = p.out.Close()
			_ = pipeWriter.Close()
		}
		return nil, errors.New("server process could not start")
	}
	go func() {
		_ = p.cmd.Wait()
		if pipeWriter != nil {
			_ = pipeWriter.Close()
		}
		close(p.done)
	}()
	return p, nil
}

func (p *process) stop() {
	p.stopOnce.Do(func() {
		_ = p.in.Close()
		if p.out != nil {
			_ = p.out.Close()
		}
		_ = p.cmd.Process.Kill()
		p.cancel()
		// Every Kill is followed by joining the one Wait goroutine.
		<-p.done
	})
}

func (p *process) exit(ctx context.Context) (int, error) {
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode(), nil
	case <-ctx.Done():
		return 0, errors.New("server process did not exit before the deadline")
	case <-time.After(5 * time.Second):
		return 0, errors.New("server process did not exit promptly")
	}
}

func (p *process) endpoint(ctx context.Context) (string, error) {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		for _, line := range strings.Split(string(p.stderr.bytes()), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 4 && fields[0] == "mordecai-mcp:" && fields[1] == "listening" && fields[3] == "content_filter=off" {
				return fields[2], nil
			}
		}
		select {
		case <-p.stderr.change:
		case <-p.done:
			return "", errors.New("server exited before its HTTP start line")
		case <-ctx.Done():
			return "", errors.New("HTTP start timed out")
		case <-deadline.C:
			return "", errors.New("HTTP start line was not printed promptly")
		}
	}
}

type bearerTransport struct {
	base http.RoundTripper
	key  string
}

func (tr bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("Authorization", "Bearer "+tr.key)
	return tr.base.RoundTrip(copy)
}

func httpSession(ctx context.Context, endpoint string, client *http.Client, key string) (*mcp.ClientSession, error) {
	configured := *client
	configured.Transport = bearerTransport{base: client.Transport, key: key}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &configured}, nil)
	if err != nil {
		return nil, errors.New("HTTP SDK connection failed")
	}
	return cs, nil
}

func stdioConnect(ctx context.Context, bin, dir, key string) (*process, *mcp.ClientSession, error) {
	p, err := start(ctx, bin, "stdio", dir, "", key)
	if err != nil {
		return nil, nil, err
	}
	connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "1"}, nil).Connect(connectCtx, &mcp.IOTransport{Reader: p.out, Writer: p.in}, nil)
	cancel()
	if err != nil {
		p.stop()
		return nil, nil, errors.New("stdio SDK connection failed")
	}
	return p, cs, nil
}

func post(ctx context.Context, client *http.Client, endpoint, host, key, body string) (int, http.Header, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(body))
	if err != nil {
		return 0, nil, nil, errors.New("HTTP request could not be built")
	}
	if host != "" {
		r.Host = host
		r.Header.Set("Origin", "http://"+host)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2025-03-26")
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(r)
	if err != nil {
		return 0, nil, nil, errors.New("HTTP request failed")
	}
	b, err := readResponse(resp)
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, b, nil
}

func readResponse(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(b) > 1<<20 {
		return nil, errors.New("HTTP response could not be read within its cap")
	}
	return b, nil
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func tool(ctx context.Context, cs *mcp.ClientSession, name string, args any) (map[string]any, error) {
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || r == nil || r.IsError {
		return nil, errors.New("expected tool success was not returned")
	}
	b, err := json.Marshal(r.StructuredContent)
	if err != nil {
		return nil, errors.New("tool structured output could not be decoded")
	}
	var body map[string]any
	if json.Unmarshal(b, &body) != nil {
		return nil, errors.New("tool structured output is not an object")
	}
	return body, nil
}

func toolsRound(ctx context.Context, cs *mcp.ClientSession) (string, error) {
	listed, err := cs.ListTools(ctx, nil)
	if err != nil {
		return "", errors.New("tools/list failed")
	}
	names := []string{}
	for _, value := range listed.Tools {
		names = append(names, value.Name)
	}
	sort.Strings(names)
	if !reflect.DeepEqual(names, []string{"check-translation", "list-wordsets", "make-wordset", "read-wordset", "translate"}) {
		return "", errors.New("tools/list did not expose exactly the five tools")
	}
	made, err := tool(ctx, cs, "make-wordset", map[string]any{"job_id": "J1", "entries": []map[string]string{{"en": "Lumenprobe", "he": ht1}}})
	if err != nil {
		return "", err
	}
	id, ok := made["wordset_id"].(string)
	if !ok || id == "" {
		return "", errors.New("make-wordset did not return an ID")
	}
	prepared, err := tool(ctx, cs, "translate", map[string]any{"wordset_id": id, "text": "Lumenprobe", "direction": "en2he"})
	terms, ok := prepared["private_locked_terms"].(string)
	if err != nil || prepared["direction"] != "en2he" || !ok || terms == "" {
		return "", errors.New("translate did not prepare the locked terms")
	}
	for _, c := range []struct {
		translation string
		missing     []any
	}{{"", []any{float64(0)}}, {ht1, []any{}}} {
		checked, err := tool(ctx, cs, "check-translation", map[string]any{"wordset_id": id, "text": "Lumenprobe", "translation": c.translation, "direction": "en2he"})
		if err != nil || !reflect.DeepEqual(checked["applicable_missing"], c.missing) {
			return "", errors.New("the session repair loop did not clear applicable_missing")
		}
	}
	listedWords, err := tool(ctx, cs, "list-wordsets", map[string]any{})
	if err != nil {
		return "", err
	}
	items, ok := listedWords["wordsets"].([]any)
	found := false
	for _, item := range items {
		if row, ok := item.(map[string]any); ok && row["wordset_id"] == id {
			found = true
		}
	}
	if !ok || !found {
		return "", errors.New("list-wordsets omitted the new ID")
	}
	read, err := tool(ctx, cs, "read-wordset", map[string]any{"wordset_id": id})
	if err != nil || !reflect.DeepEqual(read["entries"], []any{map[string]any{"en": "Lumenprobe", "he": ht1}}) {
		return "", errors.New("read-wordset did not preserve the pair")
	}
	return id, nil
}

func anyLanguage(ctx context.Context, cs *mcp.ClientSession) error {
	made, err := tool(ctx, cs, "make-wordset", map[string]any{"job_id": "J1", "languages": []string{"el", "ru"}, "entries": []map[string]string{{"el": gt1, "ru": rt1}}})
	if err != nil {
		return err
	}
	id, ok := made["wordset_id"].(string)
	if !ok || id == "" {
		return errors.New("any-language make did not return an ID")
	}
	prepared, err := tool(ctx, cs, "translate", map[string]any{"wordset_id": id, "text": gt1, "direction": "el2ru"})
	if err != nil {
		return err
	}
	rules, ok := prepared["rules"].(string)
	h := sha256.Sum256([]byte(rules))
	if !ok || hex.EncodeToString(h[:]) != genericRulesHash {
		return errors.New("generic rules differ from the pinned constant")
	}
	for _, c := range []struct {
		translation string
		missing     []any
	}{{rt1c, []any{float64(0)}}, {rt1, []any{}}} {
		checked, err := tool(ctx, cs, "check-translation", map[string]any{"wordset_id": id, "text": gt1, "translation": c.translation, "direction": "el2ru"})
		if err != nil || !reflect.DeepEqual(checked["applicable_missing"], c.missing) {
			return errors.New("any-language repair loop differs")
		}
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "translate", Arguments: map[string]any{"wordset_id": id, "text": gt1, "direction": "auto"}})
	if err != nil || r == nil || !r.IsError {
		return errors.New("auto was accepted for a generic language pair")
	}
	b, err := json.Marshal(r.StructuredContent)
	if err != nil || !jsonEqual(b, []byte(`{"error":{"code":"INVALID_ARGUMENTS","status":422}}`)) {
		return errors.New("generic auto did not return INVALID_ARGUMENTS")
	}
	read, err := tool(ctx, cs, "read-wordset", map[string]any{"wordset_id": id})
	if err != nil || !reflect.DeepEqual(read["languages"], []any{"el", "ru"}) || !reflect.DeepEqual(read["entries"], []any{map[string]any{"el": gt1, "ru": rt1}}) {
		return errors.New("generic read lost its tags or keyed entries")
	}
	return nil
}

func badFrames() []string {
	return []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":7,"arguments":{"text":"PRIVATE-7f3a"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"PRIVATE-7f3a","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"PRIVATE-7f3a","arguments":{}}}`,
		`{"text":PRIVATE-7f3a}`,
	}
}

func safeFailure(b []byte) bool {
	return json.Valid(b) && !bytes.Contains(b, []byte(privateMarker)) &&
		(bytes.Contains(b, []byte("PROTOCOL_ERROR")) || bytes.Contains(b, []byte("UNKNOWN_TOOL")))
}

func noEchoStdio(ctx context.Context, bin, root, key string) error {
	for i, frame := range badFrames() {
		p, err := start(ctx, bin, "stdio", filepath.Join(root, fmt.Sprintf("no-echo-%d", i)), "", key)
		if err != nil {
			return err
		}
		err = rawStdio(ctx, p, frame, i == 3)
		p.stop()
		if err != nil {
			return err
		}
		if p.stdout.overflowed() || p.stderr.overflowed() {
			return errors.New("stdio output exceeded the no-echo capture cap")
		}
		if bytes.Contains(p.stdout.bytes(), []byte(privateMarker)) || bytes.Contains(p.stderr.bytes(), []byte(privateMarker)) || bytes.Contains(p.stdout.bytes(), []byte(key)) || bytes.Contains(p.stderr.bytes(), []byte(key)) {
			return errors.New("stdio echoed private data or the environment key")
		}
	}
	return nil
}

func rawStdio(ctx context.Context, p *process, frame string, malformed bool) error {
	drained := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, p.out); close(drained) }()
	defer func() { p.stop(); <-drained }()
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"e2e","version":"1"}}}`
	if err := writeLine(ctx, p, init); err != nil {
		return err
	}
	if _, err := waitResponse(ctx, p, 1); err != nil {
		return err
	}
	if err := writeLine(ctx, p, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); err != nil {
		return err
	}
	if err := writeLine(ctx, p, frame); err != nil {
		return err
	}
	if malformed {
		code, err := p.exit(ctx)
		if err != nil || code != 1 {
			return errors.New("malformed stdio line did not end the session with exit 1")
		}
		return nil
	}
	b, err := waitResponse(ctx, p, 2)
	if err != nil || !safeFailure(b) {
		return errors.New("stdio protocol failure was not sanitised")
	}
	return nil
}

func writeLine(ctx context.Context, p *process, line string) error {
	written := make(chan error, 1)
	go func() { _, err := io.WriteString(p.in, line+"\n"); written <- err }()
	select {
	case err := <-written:
		if err != nil {
			return errors.New("stdio input could not be written")
		}
		return nil
	case <-p.done:
		return errors.New("stdio process exited before consuming input")
	case <-ctx.Done():
		return errors.New("stdio write timed out")
	}
}

func waitResponse(ctx context.Context, p *process, id int) ([]byte, error) {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	find := func() []byte {
		lines := bytes.Split(p.stdout.bytes(), []byte("\n"))
		for _, line := range lines[:len(lines)-1] {
			var fields struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(line, &fields) == nil && fields.ID == id {
				return bytes.Clone(line)
			}
		}
		return nil
	}
	for {
		if line := find(); line != nil {
			return line, nil
		}
		select {
		case <-p.stdout.change:
		case <-p.done:
			if line := find(); line != nil {
				return line, nil
			}
			return nil, errors.New("stdio process exited without a response")
		case <-ctx.Done():
			return nil, errors.New("stdio response timed out")
		case <-deadline.C:
			return nil, errors.New("stdio response was not prompt")
		}
	}
}
