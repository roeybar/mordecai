// Command mordecai-mcp exposes the local MCP mechanism (docs/EXPOSITION.md section 6.1).
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/scan"
	"github.com/roeybar/mordecai/mcp-go/internal/serve"
	"github.com/roeybar/mordecai/mcp-go/internal/store"
	"github.com/roeybar/mordecai/mcp-go/internal/tools"
)

const version = "0.1.0"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runWithHTTP(ctx, args, getenv, stdin, stdout, stderr, serve.RunHTTP)
}

// runWithHTTP accepts the HTTP runner so tests can verify ownership after a failed shutdown.
func runWithHTTP(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer, runHTTP func(context.Context, net.Listener, http.Handler) error) (code int) {
	cfg, err := serve.LoadConfig(args, getenv)
	if err != nil {
		var usage *serve.UsageError
		if errors.As(err, &usage) {
			fmt.Fprintf(stderr, "mordecai-mcp: %s\n", usage.Msg)
			return 2
		}
		fmt.Fprintln(stderr, "mordecai-mcp: invalid configuration")
		return 1
	}
	if cfg.Help {
		fmt.Fprint(stdout, serve.Usage())
		return 0
	}
	if cfg.ShowVersion {
		fmt.Fprintf(stdout, "mordecai-mcp %s\n", version)
		return 0
	}
	var ln net.Listener
	if cfg.Transport == "http" {
		ln, err = serve.Listen(cfg.Listen)
		if err != nil {
			if errors.Is(err, serve.ErrNotLoopback) {
				fmt.Fprintf(stderr, "mordecai-mcp: %s\n", serve.ErrNotLoopback)
				return 2
			}
			fmt.Fprintln(stderr, "mordecai-mcp: cannot listen")
			return 1
		}
		defer ln.Close()
	}
	dir, err := dataDir(cfg.DataDir)
	if err != nil {
		fmt.Fprintln(stderr, "mordecai-mcp: data folder must be an absolute path")
		return 1
	}
	// One process owns this data folder until its transport and handlers stop.
	// The store enforces one owner per folder (docs/EXPOSITION.md intentional difference 3).
	s, err := store.Open(store.Options{Dir: dir})
	if err != nil {
		if errors.Is(err, store.ErrFolderBusy) {
			fmt.Fprintf(stderr, "mordecai-mcp: data folder %s is in use by another mordecai-mcp process (owner directory %s); see SETUP for clearing a stale owner by hand\n", dir, filepath.Join(dir, "mordecai-mcp.owner"))
		} else {
			fmt.Fprintln(stderr, "mordecai-mcp: cannot open data folder")
		}
		return 1
	}
	release := true
	defer func() {
		if release {
			if err := s.Close(); err != nil {
				fmt.Fprintln(stderr, "mordecai-mcp: cannot release data folder")
				code = 1
			}
		}
	}()
	var lists []scan.List
	if cfg.ContentFilter {
		lists, err = scan.Floor()
		if err != nil {
			fmt.Fprintln(stderr, "mordecai-mcp: cannot load content filter")
			return 1
		}
	}
	srv, err := newServer(tools.Deps{Store: s, Scanner: scan.New(lists)})
	if err != nil {
		fmt.Fprintln(stderr, "mordecai-mcp: cannot register tools")
		return 1
	}
	filter := "off"
	if cfg.ContentFilter {
		filter = "on"
	}
	if cfg.Transport == "http" {
		fmt.Fprintf(stderr, "mordecai-mcp: listening http://%s/mcp content_filter=%s\n", ln.Addr(), filter)
		err = runHTTP(ctx, ln, serve.NewHTTPHandler(srv, ln.Addr().(*net.TCPAddr), cfg.Key))
		if errors.Is(err, serve.ErrHandlersRunning) {
			// Active handlers may still use the store, so keep other processes out until exit.
			release = false
		}
	} else {
		fmt.Fprintf(stderr, "mordecai-mcp: transport=stdio content_filter=%s\n", filter)
		err = serve.RunStdio(ctx, srv, stdin, stdout)
	}
	if err != nil {
		if errors.Is(err, serve.ErrHandlersRunning) {
			fmt.Fprintf(stderr, "mordecai-mcp: %s; owner directory retained\n", serve.ErrHandlersRunning)
		} else {
			fmt.Fprintln(stderr, "mordecai-mcp: transport failed")
		}
		return 1
	}
	return 0
}

func dataDir(configured string) (string, error) {
	if configured == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		configured = filepath.Join(base, "mordecai-mcp")
	}
	if !filepath.IsAbs(configured) {
		return "", store.ErrDataDir
	}
	return configured, nil
}

func newServer(d tools.Deps) (*mcp.Server, error) {
	srv := mcp.NewServer(&mcp.Implementation{Name: "mordecai", Version: version}, nil)
	if err := tools.Register(srv, d); err != nil {
		return nil, err
	}
	srv.AddReceivingMiddleware(tools.CallGuard())
	return srv, nil
}
