// Package serve provides stdio and loopback-only streamable HTTP with one bearer key (docs/EXPOSITION.md section 6.1; intentional difference 2).
package serve

import (
	"flag"
	"io"
)

const MaxRequestBytes = 131072
const MaxResponseBytes = 1048576
const MaxStdioFrame = 1048576

// Config holds command flags and the environment-only HTTP key.
type Config struct {
	Transport, DataDir, Listen string
	ContentFilter              bool
	Key                        []byte
	ShowVersion, Help          bool
}

// UsageError reports a fixed configuration error without argument values.
type UsageError struct{ Msg string }

// Error returns the configuration error message.
func (e *UsageError) Error() string { return e.Msg }

// LoadConfig reads the flags and, for HTTP only, MORDECAI_HTTP_KEY.
func LoadConfig(args []string, getenv func(string) string) (Config, error) {
	var cfg Config
	var filter string
	flags := flag.NewFlagSet("mordecai-mcp", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&cfg.Transport, "transport", "stdio", "transport")
	flags.StringVar(&cfg.DataDir, "data-dir", "", "data folder")
	flags.StringVar(&cfg.Listen, "listen", "127.0.0.1:8410", "HTTP listener")
	flags.StringVar(&filter, "content-filter", "on", "content filter")
	flags.BoolVar(&cfg.ShowVersion, "version", false, "version")
	flags.BoolVar(&cfg.Help, "h", false, "help")
	flags.BoolVar(&cfg.Help, "help", false, "help")
	if flags.Parse(args) != nil {
		return Config{}, &UsageError{Msg: "invalid arguments"}
	}
	if flags.NArg() != 0 {
		return Config{}, &UsageError{Msg: "unexpected argument"}
	}
	if cfg.Transport != "stdio" && cfg.Transport != "http" {
		return Config{}, &UsageError{Msg: "transport must be stdio or http"}
	}
	if filter != "on" && filter != "off" {
		return Config{}, &UsageError{Msg: "content-filter must be on or off"}
	}
	cfg.ContentFilter = filter == "on"
	listenSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "listen" {
			listenSet = true
		}
	})
	if cfg.Transport == "stdio" {
		if listenSet {
			return Config{}, &UsageError{Msg: "--listen applies to --transport http only"}
		}
		return cfg, nil
	}
	key := getenv("MORDECAI_HTTP_KEY")
	valid := len(key) >= 32
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7e {
			valid = false
		}
	}
	if !valid {
		return Config{}, &UsageError{Msg: "MORDECAI_HTTP_KEY must hold at least 32 printable ASCII characters"}
	}
	cfg.Key = []byte(key)
	return cfg, nil
}

// Usage returns the fixed ASCII command help.
func Usage() string {
	return "Usage: mordecai-mcp [flags]\n" +
		"  --transport stdio|http    Transport (default stdio).\n" +
		"  --data-dir PATH           Data folder (default mordecai-mcp in your user config folder).\n" +
		"  --listen HOST:PORT        HTTP listener (default 127.0.0.1:8410).\n" +
		"  --content-filter on|off   Content filter (default on).\n" +
		"  --version                 Print version (default false).\n" +
		"  -h, --help                Print help (default false).\n" +
		"HTTP requires MORDECAI_HTTP_KEY from the environment: at least 32 bytes in 0x21-0x7E.\n" +
		"The key is never read from a flag.\n"
}
