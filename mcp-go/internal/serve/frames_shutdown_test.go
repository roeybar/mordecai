package serve

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestScalarFramesAreDropped(t *testing.T) {
	t.Parallel()
	for _, frame := range []string{"null", `"Lumen"`, "7", "true"} {
		got, keep := sanitizeFrame([]byte(frame))
		if got != nil || keep {
			t.Fatal("valid JSON scalar was accepted as a JSON-RPC frame")
		}
	}
}

func TestHTTPHandlerShutdownBound(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ln := plainListener(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	exited := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- RunHTTP(ctx, ln, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			close(entered)
			// Fault injection: this handler ignores request cancellation.
			<-release
			close(exited)
		}))
	}()
	clientCtx, clientCancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer clientCancel()
	requestDone := make(chan struct{})
	go func() {
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		r, _ := http.NewRequestWithContext(clientCtx, "GET", "http://"+ln.Addr().String()+"/health", nil)
		resp, _ := (&http.Client{Transport: tr}).Do(r)
		if resp != nil {
			_ = resp.Body.Close()
		}
		close(requestDone)
	}()
	t.Cleanup(func() {
		close(release)
		cancel()
		clientCancel()
		select {
		case <-requestDone:
		case <-time.After(2 * time.Second):
			t.Error("fault request did not stop")
		}
		select {
		case <-exited:
		case <-time.After(2 * time.Second):
			t.Error("fault handler did not stop")
		}
	})
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("HTTP returned before handler entry: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("fault handler was not entered")
	}
	started := time.Now()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrHandlersRunning) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("handler bound lost its sentinel or shutdown error")
		}
		if time.Since(started) < 20*time.Second {
			t.Fatal("HTTP returned before both ten-second bounds elapsed")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("HTTP handler guard did not return within its bounds")
	}
	select {
	case <-exited:
		t.Fatal("fault handler unexpectedly stopped before its release")
	default:
	}
}
