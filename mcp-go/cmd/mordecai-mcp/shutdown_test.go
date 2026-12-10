package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/roeybar/mordecai/mcp-go/internal/serve"
)

func TestHTTPStoreOwnershipOnExit(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"normal", "ordinary-error", "handlers-running"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			var before []byte
			var ownerPath string
			injected := func(context.Context, net.Listener, http.Handler) error {
				entries, err := os.ReadDir(filepath.Join(dir, "mordecai-mcp.owner"))
				if err != nil || len(entries) != 1 {
					t.Fatal("HTTP started without a complete owner record")
				}
				ownerPath = filepath.Join(dir, "mordecai-mcp.owner", entries[0].Name())
				before, err = os.ReadFile(ownerPath)
				if err != nil {
					t.Fatal(err)
				}
				switch mode {
				case "normal":
					return nil
				case "ordinary-error":
					return errors.New("synthetic transport failure")
				default:
					return fmt.Errorf("synthetic wrapped failure: %w", serve.ErrHandlersRunning)
				}
			}
			var stdout, stderr bytes.Buffer
			code := runWithHTTP(t.Context(), []string{"--transport", "http", "--listen", "127.0.0.1:0", "--data-dir", dir, "--content-filter", "off"}, func(string) string { return key }, strings.NewReader(""), &stdout, &stderr, injected)
			want := 1
			if mode == "normal" {
				want = 0
			}
			if code != want {
				t.Fatal("HTTP shutdown exit code differs")
			}
			if mode == "handlers-running" {
				after, err := os.ReadFile(ownerPath)
				if err != nil || !bytes.Equal(after, before) || !strings.Contains(stderr.String(), "handlers still running") {
					t.Fatal("handler-bound failure released or changed the owner record")
				}
			} else if _, err := os.Lstat(filepath.Join(dir, "mordecai-mcp.owner")); !os.IsNotExist(err) {
				t.Fatal("normal shutdown or an ordinary error did not release ownership")
			}
		})
	}
}

func TestHTTPStoreReleaseWaitsForHandler(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	address := make(chan string, 1)
	entered := make(chan struct{})
	forcedClose := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	exited := make(chan struct{})
	done := make(chan int, 1)
	stdout := &output{change: make(chan struct{}, 1)}
	stderr := &output{change: make(chan struct{}, 1)}
	go func() {
		done <- runWithHTTP(ctx, []string{"--transport", "http", "--listen", "127.0.0.1:0", "--data-dir", dir, "--content-filter", "off"}, func(string) string { return key }, strings.NewReader(""), stdout, stderr,
			func(ctx context.Context, ln net.Listener, _ http.Handler) error {
				address <- ln.Addr().String()
				return serve.RunHTTP(ctx, ln, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					close(entered)
					<-r.Context().Done()
					close(forcedClose)
					<-release
					close(exited)
				}))
			})
	}()
	finished := false
	clientCtx, clientCancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer clientCancel()
	requestDone := make(chan struct{})
	requestStarted := false
	t.Cleanup(func() {
		releaseHandler()
		cancel()
		clientCancel()
		if !finished {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("HTTP command did not finish after releasing the test handler")
			}
		}
		if requestStarted {
			select {
			case <-requestDone:
			case <-time.After(2 * time.Second):
				t.Error("controlled HTTP request did not stop during cleanup")
			}
		}
	})
	var addr string
	select {
	case addr = <-address:
	case <-done:
		finished = true
		t.Fatal("command did not start the injected HTTP transport")
	case <-time.After(5 * time.Second):
		t.Fatal("HTTP command did not start promptly")
	}
	requestStarted = true
	go func() {
		tr := &http.Transport{Proxy: nil}
		defer tr.CloseIdleConnections()
		r, _ := http.NewRequestWithContext(clientCtx, "GET", "http://"+addr+"/health", nil)
		resp, _ := (&http.Client{Transport: tr}).Do(r)
		if resp != nil {
			_ = resp.Body.Close()
		}
		close(requestDone)
	}()
	select {
	case <-entered:
	case <-clientCtx.Done():
		t.Fatal("controlled handler was not entered")
	}
	cancel()
	select {
	case <-forcedClose:
	case <-clientCtx.Done():
		t.Fatal("Shutdown did not force-close the held request")
	}
	if _, err := os.Stat(filepath.Join(dir, "mordecai-mcp.owner")); err != nil {
		t.Fatal("ownership was released while the handler was still active")
	}
	select {
	case <-done:
		finished = true
		t.Fatal("command returned before the handler exited")
	default:
	}
	releaseHandler()
	select {
	case code := <-done:
		finished = true
		if code != 1 {
			t.Fatal("forced shutdown did not preserve its timeout failure")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("command did not join the released handler")
	}
	select {
	case <-exited:
	default:
		t.Fatal("command returned before handler completion")
	}
	if _, err := os.Lstat(filepath.Join(dir, "mordecai-mcp.owner")); !os.IsNotExist(err) {
		t.Fatal("joined shutdown did not release the store")
	}
	select {
	case <-requestDone:
	case <-time.After(2 * time.Second):
		t.Fatal("closed HTTP request did not finish")
	}
}
