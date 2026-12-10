package serve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "LoadConfig") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			_, err := runCase(t, "LoadConfig", c.In)
			checkError(t, err, c.Err)
		})
	}
	_, err := LoadConfig([]string{"--transport", "http"}, func(string) string { return marker })
	var usage *UsageError
	if !errors.As(err, &usage) || usage.Msg != "MORDECAI_HTTP_KEY must hold at least 32 printable ASCII characters" {
		t.Fatal("missing fixed HTTP key error")
	}
	for _, args := range [][]string{{marker}, {"--PRIVATE-7f3a"}, {"--transport", marker}, {"--content-filter", marker}, {"--version=" + marker}} {
		cfg, err := LoadConfig(args, func(string) string { return testKey })
		if !errors.As(err, &usage) || !reflect.DeepEqual(cfg, Config{}) {
			t.Fatal("invalid configuration did not fail with zero values")
		}
		if strings.Contains(err.Error(), marker) {
			t.Fatal("configuration error echoed an argument")
		}
	}
}

func TestListen(t *testing.T) {
	t.Parallel()
	if ErrNotLoopback.Error() != "listen address must be loopback: 127.0.0.1, ::1 or localhost" {
		t.Fatal("loopback diagnostic contradicts the accepted hosts")
	}
	for _, c := range cases(t, "Listen") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			_, err := runCase(t, "Listen", c.In)
			checkError(t, err, c.Err)
		})
	}
}

func TestInvalidListenPorts(t *testing.T) {
	t.Parallel()
	for _, port := range []string{"", "-1", "+1", "65536", "http", " 0", "0 "} {
		ln, err := Listen("127.0.0.1:" + port)
		if ln != nil {
			_ = ln.Close()
			t.Fatal("malformed port returned a listener")
		}
		if err == nil {
			t.Fatal("malformed port did not fail")
		}
	}
}

func TestFrameWriterErrors(t *testing.T) {
	t.Parallel()
	g := &frameGuard{out: failingWriter{}}
	n, err := g.Write([]byte("{\"result\":{}}\n"))
	if n != 0 || !errors.Is(err, writeError) {
		t.Fatal("frame writer lost the downstream error or returned a partial count")
	}
}

func TestFrameGuardConcurrent(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	g := &frameGuard{out: &out}
	line := []byte("{\"result\":{}}\n")
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := g.Write(line)
			if err != nil || n != len(line) {
				t.Error("concurrent frame write failed")
			}
		}()
	}
	wg.Wait()
	if out.String() != strings.Repeat(string(line), 64) || g.drops != 0 || len(g.pending) != 0 {
		t.Fatal("concurrent frame writes interleaved, disappeared or left pending data")
	}
}

func TestCaptureLimit(t *testing.T) {
	t.Parallel()
	c := &capture{}
	n, err := c.Write(bytes.Repeat([]byte("x"), MaxResponseBytes))
	if err != nil || n != MaxResponseBytes || c.overflow || len(c.body) != MaxResponseBytes {
		t.Fatal("response cap must be inclusive")
	}
	n, err = c.Write([]byte("x"))
	if err == nil || n != 0 || !c.overflow || len(c.body) > MaxResponseBytes {
		t.Fatal("capture did not bound the response buffer")
	}
}

func TestSanitizeFrame(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, in, want string
		keep           bool
	}{
		{"success-identical", " { \"jsonrpc\" : \"2.0\", \"id\":2, \"result\":{\"text\":\"Lumen\"} } ", " { \"jsonrpc\" : \"2.0\", \"id\":2, \"result\":{\"text\":\"Lumen\"} } ", true},
		{"tool-error-untouched", `{"result":{"isError":true,"content":[{"text":"Lumen"}]}}`, `{"result":{"isError":true,"content":[{"text":"Lumen"}]}}`, true},
		{"error", `{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"PRIVATE-7f3a","data":"PRIVATE-7f3a"}}`, `{"jsonrpc":"2.0","id":2,"error":{"code":-32602,"message":"PROTOCOL_ERROR"}}`, true},
		{"missing-id", `{"error":{"code":-32601}}`, `{"jsonrpc":"2.0","id":null,"error":{"code":-32601,"message":"PROTOCOL_ERROR"}}`, true},
		{"non-object-error", `{"id":"Lumen","error":null}`, `{"jsonrpc":"2.0","id":"Lumen","error":{"code":-32603,"message":"PROTOCOL_ERROR"}}`, true},
		{"fraction", `{"id":2,"error":{"code":1.0}}`, `{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"PROTOCOL_ERROR"}}`, true},
		{"exponent", `{"id":2,"error":{"code":1e2}}`, `{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"PROTOCOL_ERROR"}}`, true},
		{"overflow", `{"id":2,"error":{"code":9223372036854775808}}`, `{"jsonrpc":"2.0","id":2,"error":{"code":-32603,"message":"PROTOCOL_ERROR"}}`, true},
		{"batch-unchanged", ` [ {"id":2,"result":{}}, {"id":3,"result":{}} ] `, ` [ {"id":2,"result":{}}, {"id":3,"result":{}} ] `, true},
		{"batch", `[{"id":2,"result":{}},{"id":3,"error":{"code":-32601,"message":"PRIVATE-7f3a"}}]`, `[{"id":2,"result":{}},{"jsonrpc":"2.0","id":3,"error":{"code":-32601,"message":"PROTOCOL_ERROR"}}]`, true},
		{"invalid", `PRIVATE-7f3a`, "", false},
		{"trailing", `{} {}`, "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			raw := []byte(c.in)
			before := bytes.Clone(raw)
			got, keep := sanitizeFrame(raw)
			if keep != c.keep || string(got) != c.want || !bytes.Equal(raw, before) {
				t.Fatal("sanitised frame, keep flag or input preservation differs")
			}
			assertNoEcho(t, got)
		})
	}
}

func TestBoundaryOrder(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "NewHTTPHandler") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			got := httpCase(t, "NewHTTPHandler", c.In)
			var actual, want any
			decode(t, marshal(t, got), &actual)
			decode(t, c.Want, &want)
			if !reflect.DeepEqual(actual, want) {
				t.Fatalf("boundary order differs: got %s want %s", marshal(t, got), c.Want)
			}
		})
	}
}

func TestEveryListenerForm(t *testing.T) {
	t.Parallel()
	for _, address := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()
			ln, err := Listen(address)
			if address == "[::1]:0" && err != nil {
				var op *net.OpError
				if errors.Is(err, ErrNotLoopback) || !errors.As(err, &op) || op.Op != "listen" {
					t.Fatal("IPv6 listener failed the policy check")
				}
				t.Log("IPv6 bind unavailable; policy admitted the address")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			addr := ln.Addr().(*net.TCPAddr)
			port := fmt.Sprint(addr.Port)
			hosts := []string{net.JoinHostPort(addr.IP.String(), port), "localhost:" + port}
			srv := &http.Server{Handler: NewHTTPHandler(probeServer(nil), addr, []byte(testKey))}
			done := make(chan error, 1)
			go func() { done <- srv.Serve(ln) }()
			t.Cleanup(func() { _ = srv.Close(); <-done })
			tr := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", ln.Addr().String())
			}}
			t.Cleanup(tr.CloseIdleConnections)
			client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
			for _, host := range hosts {
				r := request("POST", "/mcp", host, listRequest)
				r.Header.Set("Authorization", "Bearer "+testKey)
				r.Header.Set("Origin", "http://"+host)
				resp, err := client.Do(r)
				if err != nil {
					t.Fatal("accepted listener authority did not serve a real request")
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil || resp.StatusCode != 200 || !bytes.Contains(body, []byte(`"tools"`)) {
					t.Fatal("accepted Host/Origin was rejected by the boundary or SDK")
				}
			}
			if addr.IP.To4() != nil {
				for _, host := range []string{"127.0.0.2:" + port, "[::1]:" + port} {
					r := request("POST", "/mcp", host, listRequest)
					r.Header.Set("Authorization", "Bearer "+testKey)
					resp, err := client.Do(r)
					if err != nil {
						t.Fatal(err)
					}
					_ = resp.Body.Close()
					if resp.StatusCode != 421 {
						t.Fatal("authority without an accepted bound listener was admitted")
					}
				}
			}
		})
	}
}

func TestHTTPRoundTrip(t *testing.T) {
	t.Parallel()
	ln := plainListener(t)
	var calls atomic.Int64
	srv := httptest.NewUnstartedServer(NewHTTPHandler(probeServer(&calls), ln.Addr().(*net.TCPAddr), []byte(testKey)))
	_ = srv.Listener.Close()
	srv.Listener = ln
	srv.Start()
	t.Cleanup(srv.Close)
	client := mcp.NewClient(&mcp.Implementation{Name: "serve-client", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", HTTPClient: &http.Client{Transport: keyTransport{base: srv.Client().Transport}}}, nil)
	if err != nil {
		t.Fatal("HTTP SDK connection failed")
	}
	defer cs.Close()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "Lumen" {
		t.Fatal("HTTP SDK tools/list differs")
	}
	r, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "Lumen", Arguments: map[string]any{}})
	if err != nil || r.IsError || calls.Load() != 1 {
		t.Fatal("HTTP SDK tools/call differs")
	}
	var got map[string]any
	decode(t, marshal(t, r.StructuredContent), &got)
	if !reflect.DeepEqual(got, map[string]any{"ok": true}) {
		t.Fatal("HTTP SDK structured output differs")
	}
}

func TestNoEchoHTTP(t *testing.T) {
	t.Parallel()
	h := NewHTTPHandler(probeServer(nil), &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 8410}, []byte(testKey))
	for _, body := range []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":7,"arguments":{"text":"PRIVATE-7f3a"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"PRIVATE-7f3a","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"PRIVATE-7f3a","arguments":{}}}`,
		`{"text":PRIVATE-7f3a}`,
	} {
		r := request("POST", "/mcp", "127.0.0.1:8410", body)
		r.Header.Set("Authorization", "Bearer "+testKey)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.Len() == 0 {
			t.Fatal("missing HTTP protocol failure response")
		}
		assertNoEcho(t, w.Body.Bytes())
		if bytes.Contains(w.Body.Bytes(), []byte(testKey)) {
			t.Fatal("HTTP response echoed the key")
		}
	}
}

func TestNoEchoStdio(t *testing.T) {
	t.Parallel()
	for _, c := range cases(t, "RunStdio") {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			_, err := runCase(t, "RunStdio", c.In)
			checkError(t, err, c.Err)
		})
	}
}

func TestRunStdioEndings(t *testing.T) {
	t.Parallel()
	for _, cancelled := range []bool{false, true} {
		ctx, cancel := context.WithCancel(t.Context())
		if cancelled {
			cancel()
		}
		var out bytes.Buffer
		err := RunStdio(ctx, probeServer(nil), strings.NewReader(""), &out)
		cancel()
		if err != nil {
			t.Fatal("EOF or cancellation did not return success")
		}
	}
}

func TestStdioFrameCap(t *testing.T) {
	t.Parallel()
	p := startStdio(t)
	p.initialise(t)
	written := make(chan struct{})
	go func() {
		_, _ = io.WriteString(p.in, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"Lumen","arguments":{"text":"`+strings.Repeat("x", MaxStdioFrame)+marker+`"}}}`+"\n")
		close(written)
	}()
	select {
	case <-p.done:
		if p.err == nil {
			t.Fatal("oversize stdio frame was accepted")
		}
	case <-p.ctx.Done():
		t.Fatal("oversize stdio frame did not terminate")
	}
	select {
	case <-written:
	case <-p.ctx.Done():
		t.Fatal("oversize input writer did not stop")
	}
	assertNoEcho(t, p.out.bytes())
}

func serveThenCancel(t *testing.T, ln net.Listener) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunHTTP(ctx, ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"ready":true}`) }))
	}()
	received := make(chan error, 1)
	go func() {
		r, _ := http.NewRequestWithContext(ctx, "GET", "http://"+ln.Addr().String()+"/health", nil)
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		resp, err := (&http.Client{Transport: tr}).Do(r)
		if err == nil {
			b, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr != nil || resp.StatusCode != 200 || string(b) != `{"ready":true}` {
				err = errors.New("HTTP lifecycle response differs")
			}
		}
		received <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("HTTP server returned before serving")
		}
		return err
	case err := <-received:
		if err != nil {
			t.Fatal("HTTP lifecycle request failed")
		}
	case <-ctx.Done():
		t.Fatal("HTTP lifecycle request timed out")
	}
	cancel()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP server did not shut down")
		return nil
	}
}

func TestStressHTTPConcurrent(t *testing.T) {
	t.Parallel()
	switch os.Getenv("MCPGO_STRESS") {
	case "":
		t.Skip("stress: run through check stress")
	case "small", "full":
	default:
		t.Fatal("invalid MCPGO_STRESS")
	}
	ln := plainListener(t)
	h := NewHTTPHandler(probeServer(nil), ln.Addr().(*net.TCPAddr), []byte(testKey))
	serial := httptest.NewRecorder()
	r := request("POST", "/mcp", ln.Addr().String(), callRequest)
	r.Header.Set("Authorization", "Bearer "+testKey)
	h.ServeHTTP(serial, r)
	if serial.Code != 200 || !bytes.Contains(serial.Body.Bytes(), []byte(`"ok":true`)) {
		t.Fatal("serial HTTP tool response differs")
	}
	want := bytes.Clone(serial.Body.Bytes())
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := request("POST", "/mcp", ln.Addr().String(), callRequest)
			r.Header.Set("Authorization", "Bearer "+testKey)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), want) {
				t.Error("concurrent HTTP tool response differs")
			}
		}()
	}
	wg.Wait()
}
