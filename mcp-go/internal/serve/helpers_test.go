package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const testKey = "0123456789abcdef0123456789abcdef"
const marker = "PRIVATE-7f3a"
const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"serve-test","version":"1"}}}`
const initialized = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
const listRequest = `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`
const callRequest = `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"Lumen","arguments":{}}}`

const usageText = "Usage: mordecai-mcp [flags]\n" +
	"  --transport stdio|http    Transport (default stdio).\n" +
	"  --data-dir PATH           Data folder (default mordecai-mcp in your user config folder).\n" +
	"  --listen HOST:PORT        HTTP listener (default 127.0.0.1:8410).\n" +
	"  --content-filter on|off   Content filter (default on).\n" +
	"  --version                 Print version (default false).\n" +
	"  -h, --help                Print help (default false).\n" +
	"HTTP requires MORDECAI_HTTP_KEY from the environment: at least 32 bytes in 0x21-0x7E.\n" +
	"The key is never read from a flag.\n"

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decode(t *testing.T, data []byte, v any) {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		t.Fatalf("trailing JSON: %v", err)
	}
}

func probeServer(calls *atomic.Int64) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "serve-test", Version: "1"}, nil)
	s.AddTool(&mcp.Tool{Name: "Lumen", InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false}`)},
		func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if calls != nil {
				calls.Add(1)
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: `{"ok":true}`}}, StructuredContent: json.RawMessage(`{"ok":true}`)}, nil
		})
	return s
}

func request(method, path, host, body string) *http.Request {
	r, _ := http.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	r.Host = host
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2025-03-26")
	return r
}

func plainListener(t *testing.T) net.Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	return ln
}

type keyTransport struct{ base http.RoundTripper }

func (tr keyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set("Authorization", "Bearer "+testKey)
	return tr.base.RoundTrip(copy)
}

type outputBuffer struct {
	mu     sync.Mutex
	b      bytes.Buffer
	change chan struct{}
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	n, err := b.b.Write(p)
	b.mu.Unlock()
	select {
	case b.change <- struct{}{}:
	default:
	}
	return n, err
}

func (b *outputBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Clone(b.b.Bytes())
}

type stdioPeer struct {
	ctx    context.Context
	cancel context.CancelFunc
	in     *io.PipeWriter
	out    *outputBuffer
	done   chan struct{}
	err    error
}

func startStdio(t *testing.T) *stdioPeer {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	r, w := io.Pipe()
	p := &stdioPeer{ctx: ctx, cancel: cancel, in: w, out: &outputBuffer{change: make(chan struct{}, 1)}, done: make(chan struct{})}
	go func() {
		p.err = RunStdio(ctx, probeServer(nil), r, p.out)
		_ = r.Close()
		close(p.done)
	}()
	t.Cleanup(func() {
		cancel()
		_ = w.Close()
		_ = r.Close()
		select {
		case <-p.done:
		case <-time.After(2 * time.Second):
			t.Error("stdio did not stop")
		}
	})
	return p
}

func (p *stdioPeer) send(t *testing.T, line string) {
	t.Helper()
	written := make(chan error, 1)
	go func() {
		n, err := io.WriteString(p.in, line+"\n")
		if err == nil && n != len(line)+1 {
			err = io.ErrShortWrite
		}
		written <- err
	}()
	// Session completion and publication of a successful Write can both be
	// ready. Join the writer itself; session closure does not prove data loss.
	select {
	case err := <-written:
		if err != nil {
			t.Fatal("stdio input failed")
		}
	case <-p.ctx.Done():
		t.Fatal("stdio input timed out")
	}
}

func (p *stdioPeer) response(t *testing.T, id int) json.RawMessage {
	t.Helper()
	find := func() json.RawMessage {
		lines := bytes.Split(p.out.bytes(), []byte("\n"))
		for _, line := range lines[:len(lines)-1] {
			var response struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(line, &response) == nil && response.ID == id {
				return bytes.Clone(line)
			}
		}
		return nil
	}
	for {
		if line := find(); line != nil {
			return line
		}
		select {
		case <-p.out.change:
		case <-p.done:
			if line := find(); line != nil {
				return line
			}
			t.Fatal("stdio ended without a response")
		case <-p.ctx.Done():
			t.Fatal("stdio response timed out")
		}
	}
}

func (p *stdioPeer) initialise(t *testing.T) {
	t.Helper()
	p.send(t, initialize)
	response := p.response(t, 1)
	var fields map[string]json.RawMessage
	decode(t, response, &fields)
	if fields["result"] == nil || fields["error"] != nil {
		t.Fatal("stdio initialization failed")
	}
	p.send(t, initialized)
}

func assertNoEcho(t *testing.T, b []byte) {
	t.Helper()
	if bytes.Contains(b, []byte(marker)) {
		t.Fatal("private input was echoed")
	}
}
