package serve

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

type caseInput struct {
	Args           []string            `json:"args,omitempty"`
	Key            string              `json:"key,omitempty"`
	Message        string              `json:"message,omitempty"`
	Address        string              `json:"address,omitempty"`
	AllowBindError bool                `json:"allow_bind_error,omitempty"`
	Method         string              `json:"method,omitempty"`
	Path           string              `json:"path,omitempty"`
	Host           string              `json:"host,omitempty"`
	Headers        map[string][]string `json:"headers,omitempty"`
	Body           string              `json:"body,omitempty"`
	Fixture        string              `json:"fixture,omitempty"`
	Length         int64               `json:"length,omitempty"`
	SDKStatus      int                 `json:"sdk_status,omitempty"`
	SDKBody        string              `json:"sdk_body,omitempty"`
	Mode           string              `json:"mode,omitempty"`
	Target         string              `json:"target,omitempty"`
	Chunks         []string            `json:"chunks,omitempty"`
}

type recordedCase struct {
	Schema string          `json:"schema"`
	Name   string          `json:"name"`
	In     caseInput       `json:"in"`
	Want   json.RawMessage `json:"want"`
	Err    *string         `json:"err"`
}

func cases(t *testing.T, function string) []recordedCase {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", function, "*.json"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no cases for %s", function)
	}
	loaded := []recordedCase{}
	seen := map[string]bool{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var c recordedCase
		decode(t, b, &c)
		if c.Schema != "mordecai-case/1" || c.Name == "" || seen[c.Name] || len(c.Want) == 0 || !bytes.Contains(b, []byte(`"err"`)) || bytes.ContainsRune(b, '\r') {
			t.Fatalf("invalid, duplicate or non-LF case: %s", path)
		}
		seen[c.Name] = true
		loaded = append(loaded, c)
	}
	return loaded
}

func TestRecordedContracts(t *testing.T) {
	t.Parallel()
	for _, function := range []string{"Error", "LoadConfig", "Usage", "Listen", "NewHTTPHandler", "RunStdio", "RunHTTP", "Read", "Write", "Close", "Header", "WriteHeader", "Flush", "ServeHTTP"} {
		t.Run(function, func(t *testing.T) {
			t.Parallel()
			for _, c := range cases(t, function) {
				t.Run(c.Name, func(t *testing.T) {
					t.Parallel()
					got, err := runCase(t, function, c.In)
					checkError(t, err, c.Err)
					var actual, want any
					decode(t, marshal(t, got), &actual)
					decode(t, c.Want, &want)
					if !reflect.DeepEqual(actual, want) {
						t.Fatalf("got %s\nwant %s", marshal(t, got), c.Want)
					}
				})
			}
		})
	}
}

func checkError(t *testing.T, err error, want *string) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatal("unexpected error")
		}
		return
	}
	if err == nil {
		t.Fatalf("missing error %s", *want)
	}
	switch *want {
	case "type:*serve.UsageError":
		var e *UsageError
		if !errors.As(err, &e) || e.Msg == "" || strings.Contains(e.Msg, marker) || strings.Contains(e.Msg, testKey) {
			t.Fatal("configuration error has wrong type, an empty message or private data")
		}
	case "sentinel:serve.ErrNotLoopback":
		if !errors.Is(err, ErrNotLoopback) {
			t.Fatal("missing loopback error identity")
		}
	case "sentinel:net.ErrClosed":
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal("missing closed-listener error identity")
		}
	case "type:*json.SyntaxError":
		var e *json.SyntaxError
		if !errors.As(err, &e) {
			t.Fatal("missing malformed-line error type")
		}
	case "sentinel:test.write":
		if !errors.Is(err, writeError) {
			t.Fatal("write error identity was lost")
		}
	case "message:stdio frame exceeds configured maximum":
		if err.Error() != "stdio frame exceeds configured maximum" {
			t.Fatal("wrong frame-limit error")
		}
	default:
		t.Fatalf("unknown recorded error identity %s", *want)
	}
}

func fixtureKey(fixture string) string {
	switch fixture {
	case "valid":
		return testKey
	case "short":
		return strings.Repeat("k", 31)
	case "space":
		return " " + strings.Repeat("k", 31)
	case "control":
		return "\n" + strings.Repeat("k", 31)
	case "del":
		return "\x7f" + strings.Repeat("k", 31)
	case "non-ascii":
		return "\u05d6" + strings.Repeat("k", 31)
	case "long":
		return strings.Repeat("k", 64)
	default:
		return ""
	}
}

func runCase(t *testing.T, function string, in caseInput) (any, error) {
	t.Helper()
	switch function {
	case "Error":
		return (&UsageError{Msg: in.Message}).Error(), nil
	case "Usage":
		if Usage() != usageText {
			t.Fatal("usage differs from the recorded ASCII help")
		}
		h := sha256.Sum256([]byte(Usage()))
		return hex.EncodeToString(h[:]), nil
	case "LoadConfig":
		reads := []string{}
		key := fixtureKey(in.Key)
		cfg, err := LoadConfig(in.Args, func(name string) string {
			reads = append(reads, name)
			if name != "MORDECAI_HTTP_KEY" {
				t.Fatal("read an unplanned environment variable")
			}
			return key
		})
		if err != nil {
			if !reflect.DeepEqual(cfg, Config{}) {
				t.Fatal("configuration error returned partial values")
			}
			return nil, err
		}
		wantKey := []byte(nil)
		if cfg.Transport == "http" {
			wantKey = []byte(key)
		}
		return map[string]any{
			"transport": cfg.Transport, "data_dir": cfg.DataDir, "listen": cfg.Listen,
			"content_filter": cfg.ContentFilter, "show_version": cfg.ShowVersion, "help": cfg.Help,
			"key_matches": bytes.Equal(cfg.Key, wantKey), "key_length": len(cfg.Key), "env_reads": reads,
		}, nil
	case "Listen":
		ln, err := Listen(in.Address)
		if err != nil {
			if ln != nil {
				_ = ln.Close()
				t.Fatal("listen error returned a listener")
			}
			if in.AllowBindError {
				var op *net.OpError
				if !errors.Is(err, ErrNotLoopback) && errors.As(err, &op) && op.Op == "listen" {
					return map[string]any{"admitted": true, "host": "::1"}, nil
				}
			}
			return nil, err
		}
		defer ln.Close()
		addr, ok := ln.Addr().(*net.TCPAddr)
		if !ok || addr.Port <= 0 || addr.Port > 65535 {
			t.Fatal("listener has no valid bound TCP port")
		}
		return map[string]any{"admitted": true, "host": addr.IP.String()}, nil
	case "NewHTTPHandler", "ServeHTTP":
		return httpCase(t, function, in), nil
	case "RunStdio":
		p := startStdio(t)
		p.initialise(t)
		p.send(t, in.Body)
		if in.Mode == "malformed" {
			select {
			case <-p.done:
			case <-p.ctx.Done():
				t.Fatal("malformed stdio input did not end the session")
			}
			assertNoEcho(t, p.out.bytes())
			lines := bytes.Split(bytes.TrimSpace(p.out.bytes()), []byte("\n"))
			// After the initialization response, a malformed line gets exactly one
			// fixed parse-error frame, and then the session ends. The recorded
			// contract and TestNoEchoStdio check this same outcome.
			if len(lines) != 2 || string(lines[1]) != `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"PROTOCOL_ERROR"}}` {
				t.Fatal("malformed line did not end with exactly one fixed parse-error frame")
			}
			return nil, p.err
		}
		response := p.response(t, 2)
		assertNoEcho(t, p.out.bytes())
		return json.RawMessage(response), nil
	case "RunHTTP":
		ln := plainListener(t)
		if in.Mode == "closed" {
			if err := ln.Close(); err != nil {
				t.Fatal(err)
			}
			return nil, RunHTTP(t.Context(), ln, http.NotFoundHandler())
		}
		return nil, serveThenCancel(t, ln)
	case "Read":
		body := in.Body
		if in.Fixture == "frame-limit" || in.Fixture == "frame-over-limit" {
			body = `"` + strings.Repeat("x", MaxStdioFrame-3) + "\"\n"
			if in.Fixture == "frame-over-limit" {
				body = " " + body
			}
		}
		input := &stdioInput{reader: bufio.NewReader(strings.NewReader(body))}
		if in.Mode == "zero-read" {
			n, err := input.Read(nil)
			return map[string]any{"n": n, "pending": string(input.pending)}, err
		}
		var output bytes.Buffer
		buffer := make([]byte, 7)
		if in.Length > 0 {
			buffer = make([]byte, int(in.Length))
		}
		var readErr error
		for {
			n, err := input.Read(buffer)
			if err != nil && n != 0 {
				t.Fatal("reader returned bytes on an error")
			}
			_, _ = output.Write(buffer[:n])
			if err != nil {
				if !errors.Is(err, io.EOF) {
					readErr = err
				}
				break
			}
		}
		if input.malformed != nil {
			n, err := input.Read(buffer)
			if n != 0 || err != input.malformed {
				t.Fatal("reader resumed after a malformed line")
			}
		}
		if in.Fixture == "frame-limit" || in.Fixture == "frame-over-limit" {
			h := sha256.Sum256(output.Bytes())
			return map[string]any{"bytes": output.Len(), "sha256": hex.EncodeToString(h[:])}, readErr
		}
		remaining, err := io.ReadAll(input.reader)
		if err != nil {
			t.Fatal("cannot inspect unread test input")
		}
		return map[string]any{"output": output.String(), "remaining": string(remaining)}, readErr
	case "Write":
		if in.Target == "capture" {
			c := &capture{}
			n, err := c.Write([]byte(in.Body))
			return map[string]any{"n": n, "status": c.status, "body": string(c.body), "overflow": c.overflow}, err
		}
		var out bytes.Buffer
		var writer io.Writer = &out
		if in.Mode == "error" {
			writer = failingWriter{}
		}
		g := &frameGuard{out: writer}
		n := 0
		for _, chunk := range in.Chunks {
			count, err := g.Write([]byte(chunk))
			if err != nil {
				return map[string]any{"n": count, "output": out.String(), "drops": g.drops, "pending": string(g.pending)}, err
			}
			n += count
		}
		return map[string]any{"n": n, "output": out.String(), "drops": g.drops, "pending": string(g.pending)}, nil
	case "Close":
		var out bytes.Buffer
		g := &frameGuard{out: &out, pending: []byte(in.Body)}
		err := g.Close()
		return out.String(), err
	case "Header":
		c := &capture{}
		c.Header().Set("X-Lumen", "Lumen")
		return c.Header().Get("X-Lumen"), nil
	case "WriteHeader":
		c := &capture{}
		c.WriteHeader(in.SDKStatus)
		return c.status, nil
	case "Flush":
		c := &capture{}
		c.Flush()
		return map[string]any{"status": c.status, "body_length": len(c.body), "overflow": c.overflow}, nil
	default:
		t.Fatal("unknown case consumer")
		return nil, nil
	}
}

type injectedError string

func (e injectedError) Error() string { return string(e) }

const writeError injectedError = "synthetic write failure"

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, writeError }

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, writeError }

func httpCase(t *testing.T, function string, in caseInput) any {
	t.Helper()
	body := in.Body
	if in.Fixture == "oversize" {
		body = strings.Repeat(" ", MaxRequestBytes+1)
	} else if in.Fixture == "invalid-utf8" {
		body = string([]byte{0xff})
	}
	r := request(in.Method, in.Path, in.Host, body)
	for key, values := range in.Headers {
		r.Header[key] = append([]string(nil), values...)
	}
	if in.Length != 0 {
		r.ContentLength = in.Length
	}
	if in.Fixture == "stream" || in.Fixture == "oversize" {
		r.ContentLength = -1
	}
	if in.Fixture == "read-error" {
		r.Body = io.NopCloser(failingReader{})
		r.ContentLength = -1
	}
	var calls atomic.Int64
	var h http.Handler
	if function == "NewHTTPHandler" {
		h = NewHTTPHandler(probeServer(&calls), &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8410}, []byte(testKey))
	} else {
		sdk := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if in.Mode == "panic" {
				panic(marker)
			}
			if in.Mode == "replay" {
				got, err := io.ReadAll(r.Body)
				if err != nil || string(got) != in.Body {
					t.Fatal("SDK did not receive the byte-identical buffered body")
				}
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Lumen", "Lumen")
			w.WriteHeader(in.SDKStatus)
			if in.Mode == "overflow" {
				_, _ = io.WriteString(w, strings.Repeat("x", MaxResponseBytes+1))
			} else {
				_, _ = io.WriteString(w, in.SDKBody)
			}
		})
		h = &boundary{sdk: sdk, hosts: map[string]bool{"127.0.0.1:8410": true, "localhost:8410": true}, origins: map[string]bool{"http://127.0.0.1:8410": true, "http://localhost:8410": true}, keyDigest: sha256.Sum256([]byte(testKey))}
	}
	if h == nil {
		t.Fatal("nil HTTP handler")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assertNoEcho(t, w.Body.Bytes())
	headers := map[string]string{}
	for _, name := range []string{"Content-Type", "WWW-Authenticate", "Allow", "X-Lumen"} {
		if value := w.Header().Get(name); value != "" {
			headers[name] = value
		}
	}
	var result any
	if w.Body.Len() > 0 {
		decode(t, w.Body.Bytes(), &result)
	}
	return map[string]any{"status": w.Code, "headers": headers, "body": result, "calls": calls.Load()}
}

func TestNoOrphanCases(t *testing.T) {
	t.Parallel()
	consumers := map[string]bool{}
	for _, name := range []string{"Error", "LoadConfig", "Usage", "Listen", "NewHTTPHandler", "RunStdio", "RunHTTP", "Read", "Write", "Close", "Header", "WriteHeader", "Flush", "ServeHTTP"} {
		consumers[name] = true
	}
	exported := map[string]bool{}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.IsExported() {
				exported[fn.Name.Name] = true
			}
		}
	}
	if !reflect.DeepEqual(exported, consumers) {
		t.Fatalf("exported functions differ from consumers: %v", exported)
	}
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !consumers[entry.Name()] {
			t.Fatalf("orphan testdata: %s", entry.Name())
		}
	}
	for name := range consumers {
		loaded := cases(t, name)
		count := 0
		err := filepath.WalkDir(filepath.Join("testdata", name), func(_ string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				count++
			}
			return err
		})
		if err != nil || count != len(loaded) {
			t.Fatalf("unconsumed cases for %s", name)
		}
	}
}
