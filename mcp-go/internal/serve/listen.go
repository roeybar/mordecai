package serve

import (
	"errors"
	"net"
	"strconv"
)

// ErrNotLoopback rejects addresses outside the three accepted listener forms.
var ErrNotLoopback = errors.New("listen address must be loopback: 127.0.0.1, ::1 or localhost")

// Listen accepts only 127.0.0.1, ::1 or localhost and rechecks the bound address.
func Listen(addr string) (net.Listener, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return nil, ErrNotLoopback
	}
	if len(port) == 0 {
		return nil, ErrNotLoopback
	}
	for i := 0; i < len(port); i++ {
		if port[i] < '0' || port[i] > '9' {
			return nil, ErrNotLoopback
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return nil, ErrNotLoopback
	}
	if host == "localhost" {
		host = "127.0.0.1"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.FormatUint(n, 10)))
	if err != nil {
		return nil, err
	}
	bound, ok := ln.Addr().(*net.TCPAddr)
	if !ok || bound.IP.String() != "127.0.0.1" && bound.IP.String() != "::1" {
		_ = ln.Close()
		return nil, ErrNotLoopback
	}
	return ln, nil
}
