package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ErrHandlersRunning leaves ownership held when HTTP handlers outlive shutdown.
var ErrHandlersRunning = errors.New("HTTP handlers still running")

// NewHTTPHandler builds the ordered HTTP boundary for the actual bound address.
func NewHTTPHandler(srv *mcp.Server, addr *net.TCPAddr, key []byte) http.Handler {
	port := strconv.Itoa(addr.Port)
	hosts := map[string]bool{net.JoinHostPort(addr.IP.String(), port): true, "localhost:" + port: true}
	origins := make(map[string]bool, len(hosts))
	for host := range hosts {
		origins["http://"+host] = true
	}
	sdk := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:           true,
		JSONResponse:        true,
		MaxRequestBodyBytes: MaxRequestBytes,
	})
	return &boundary{sdk: sdk, hosts: hosts, origins: origins, keyDigest: sha256.Sum256(key)}
}

// RunHTTP serves until cancellation, then shuts down with a bounded deadline.
func RunHTTP(ctx context.Context, ln net.Listener, h http.Handler) error {
	var mu sync.Mutex
	var handlers sync.WaitGroup
	stopping := false
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if stopping {
			mu.Unlock()
			writeBoundaryError(w, 500, "INTERNAL_ERROR")
			return
		}
		handlers.Add(1)
		mu.Unlock()
		defer handlers.Done()
		h.ServeHTTP(w, r)
	})
	srv := &http.Server{
		Handler:           wrapped,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	var serveErr error
	serveFinished := false
	select {
	case serveErr = <-served:
		serveFinished = true
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	shutdownErr := srv.Shutdown(shutdownCtx)
	cancel()
	var closeErr error
	if shutdownErr != nil {
		closeErr = srv.Close()
	}
	if !serveFinished {
		serveErr = <-served
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	// Gate Add against Wait: no handler may join the counter after this point.
	mu.Lock()
	stopping = true
	mu.Unlock()
	finished := make(chan struct{})
	go func() { handlers.Wait(); close(finished) }()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case <-finished:
		return errors.Join(shutdownErr, closeErr, serveErr)
	case <-timer.C:
		// The caller must keep ownership because these handlers may still use the store.
		return errors.Join(ErrHandlersRunning, shutdownErr, closeErr, serveErr)
	}
}

type boundary struct {
	sdk            http.Handler
	hosts, origins map[string]bool
	keyDigest      [32]byte
}

func (b *boundary) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recover() != nil {
			writeBoundaryError(w, 500, "INTERNAL_ERROR")
		}
	}()
	if !b.hosts[r.Host] {
		writeBoundaryError(w, 421, "HOST_DENIED")
		return
	}
	origins := r.Header.Values("Origin")
	if len(origins) > 1 || len(origins) == 1 && !b.origins[origins[0]] {
		writeBoundaryError(w, 403, "ORIGIN_DENIED")
		return
	}
	switch r.URL.Path {
	case "/health":
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			writeBoundaryError(w, 405, "METHOD_NOT_ALLOWED")
			return
		}
		writeJSON(w, 200, []byte(`{"ready":true}`))
		return
	case "/mcp":
	default:
		writeBoundaryError(w, 404, "PROTOCOL_ERROR")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeBoundaryError(w, 405, "METHOD_NOT_ALLOWED")
		return
	}
	auth := r.Header.Values("Authorization")
	authorised := false
	if len(auth) == 1 && strings.HasPrefix(auth[0], "Bearer ") && len(auth[0]) > len("Bearer ") {
		digest := sha256.Sum256([]byte(strings.TrimPrefix(auth[0], "Bearer ")))
		authorised = subtle.ConstantTimeCompare(digest[:], b.keyDigest[:]) == 1
	}
	if !authorised {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeBoundaryError(w, 401, "AUTH_REQUIRED")
		return
	}
	if r.ContentLength > MaxRequestBytes {
		writeBoundaryError(w, 413, "BODY_TOO_LARGE")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, MaxRequestBytes+1))
	if err != nil {
		writeBoundaryError(w, 400, "PROTOCOL_ERROR")
		return
	}
	if len(body) > MaxRequestBytes {
		writeBoundaryError(w, 413, "BODY_TOO_LARGE")
		return
	}
	if !utf8.Valid(body) || !json.Valid(body) {
		writeJSON(w, 400, []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"PROTOCOL_ERROR"}}`))
		return
	}
	replay := r.Clone(r.Context())
	replay.Body = io.NopCloser(bytes.NewReader(body))
	replay.ContentLength = int64(len(body))
	c := &capture{}
	b.sdk.ServeHTTP(c, replay)
	if c.overflow {
		writeBoundaryError(w, 500, "INTERNAL_ERROR")
		return
	}
	status := c.status
	if status == 0 {
		status = 200
	}
	if status >= 400 {
		var object map[string]json.RawMessage
		if json.Unmarshal(c.body, &object) == nil && object["error"] != nil {
			if clean, keep := sanitizeFrame(c.body); keep {
				writeJSON(w, status, clean)
				return
			}
		}
		writeBoundaryError(w, status, "PROTOCOL_ERROR")
		return
	}
	if len(c.body) == 0 && (status == 202 || status == 204) {
		w.WriteHeader(status)
		return
	}
	clean, keep := sanitizeFrame(c.body)
	if !keep {
		writeBoundaryError(w, 500, "INTERNAL_ERROR")
		return
	}
	for name, values := range c.header {
		w.Header()[name] = append([]string(nil), values...)
	}
	writeJSON(w, status, clean)
}

func writeBoundaryError(w http.ResponseWriter, status int, code string) {
	response := struct {
		Error struct {
			Code   string `json:"code"`
			Status int    `json:"status"`
		} `json:"error"`
	}{}
	response.Error.Code, response.Error.Status = code, status
	body, _ := json.Marshal(response)
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

type capture struct {
	header   http.Header
	status   int
	body     []byte
	overflow bool
}

func (c *capture) Header() http.Header {
	if c.header == nil {
		c.header = make(http.Header)
	}
	return c.header
}

func (c *capture) WriteHeader(status int) {
	if c.status != 0 {
		c.overflow = true
		return
	}
	c.status = status
}

func (c *capture) Write(p []byte) (int, error) {
	if c.overflow || len(p) > MaxResponseBytes-len(c.body) {
		c.overflow = true
		return 0, errors.New("HTTP response exceeds limit")
	}
	if c.status == 0 {
		c.WriteHeader(200)
	}
	c.body = append(c.body, p...)
	return len(p), nil
}

// Flush is a no-op because the complete response must be validated first.
func (c *capture) Flush() {}
