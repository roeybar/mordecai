package serve

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RunStdio serves MCP with bounded incoming frames and sanitised output.
// A malformed line ends the session after exactly one fixed parse-error frame.
func RunStdio(ctx context.Context, srv *mcp.Server, in io.Reader, out io.Writer) error {
	input := &stdioInput{reader: bufio.NewReader(in)}
	output := &frameGuard{out: out}
	err := srv.Run(ctx, &mcp.IOTransport{Reader: io.NopCloser(input), Writer: output, MaxLineLength: MaxStdioFrame})
	input.mu.Lock()
	malformed := input.malformed
	input.mu.Unlock()
	if malformed != nil {
		// Wait for SDK teardown so its writers cannot race the single sanitised
		// error for the malformed line, which never reaches its decoder.
		_, writeErr := output.Write([]byte("{\"jsonrpc\":\"2.0\",\"id\":null,\"error\":{\"code\":-32700,\"message\":\"PROTOCOL_ERROR\"}}\n"))
		if errors.Is(err, malformed) {
			err = nil
		}
		return errors.Join(malformed, err, writeErr)
	}
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// stdioInput consumes and validates a complete bounded line before the SDK
// can decode any of it. Only the SDK read goroutine accesses reader/pending;
// mu also lets RunStdio inspect malformed safely during cancellation.
type stdioInput struct {
	reader    *bufio.Reader
	pending   []byte
	mu        sync.Mutex
	malformed error
}

// Read forwards valid lines, including their delimiters, without alteration.
// A malformed line is consumed in full, rejected without forwarding any bytes,
// and retains its *json.SyntaxError for RunStdio's terminal error frame.
func (r *stdioInput) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	r.mu.Lock()
	malformed := r.malformed
	r.mu.Unlock()
	if malformed != nil {
		return 0, malformed
	}
	if len(r.pending) == 0 {
		var line []byte
		for {
			chunk, err := r.reader.ReadSlice('\n')
			if len(chunk) > MaxStdioFrame-len(line) {
				return 0, errors.New("stdio frame exceeds configured maximum")
			}
			line = append(line, chunk...)
			if errors.Is(err, bufio.ErrBufferFull) {
				continue
			}
			if err != nil && (!errors.Is(err, io.EOF) || len(line) == 0) {
				return 0, err
			}
			break
		}
		var raw json.RawMessage
		if err := json.Unmarshal(line, &raw); err != nil {
			r.mu.Lock()
			r.malformed = err
			r.mu.Unlock()
			return 0, err
		}
		r.pending = line
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func sanitizeFrame(frame []byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(frame)
	if !json.Valid(trimmed) {
		return nil, false
	}
	switch trimmed[0] {
	case '{':
		var fields map[string]json.RawMessage
		if json.Unmarshal(trimmed, &fields) != nil {
			return nil, false
		}
		rawError, ok := fields["error"]
		if !ok {
			return frame, true
		}
		id := fields["id"]
		if id == nil {
			id = json.RawMessage("null")
		}
		code := int64(-32603)
		var details map[string]json.RawMessage
		if json.Unmarshal(rawError, &details) == nil {
			if parsed, err := strconv.ParseInt(string(bytes.TrimSpace(details["code"])), 10, 64); err == nil {
				code = parsed
			}
		}
		response := struct {
			JSONRPC string          `json:"jsonrpc"`
			ID      json.RawMessage `json:"id"`
			Error   struct {
				Code    int64  `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}{JSONRPC: "2.0", ID: id}
		response.Error.Code = code
		response.Error.Message = "PROTOCOL_ERROR"
		b, err := json.Marshal(response)
		return b, err == nil
	case '[':
		var elements []json.RawMessage
		if json.Unmarshal(trimmed, &elements) != nil {
			return nil, false
		}
		changed := false
		for i, element := range elements {
			clean, keep := sanitizeFrame(element)
			if !keep {
				return nil, false
			}
			if !bytes.Equal(clean, element) {
				changed = true
				elements[i] = clean
			}
		}
		if !changed {
			return frame, true
		}
		b, err := json.Marshal(elements)
		return b, err == nil
	default:
		// Drop scalars because JSON-RPC requires an object or a batch of objects.
		return nil, false
	}
}

type frameGuard struct {
	mu      sync.Mutex
	out     io.Writer
	pending []byte
	drops   int
}

func (g *frameGuard) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pending = append(g.pending, p...)
	for {
		end := bytes.IndexByte(g.pending, '\n')
		if end < 0 {
			return len(p), nil
		}
		clean, keep := sanitizeFrame(g.pending[:end])
		g.pending = g.pending[end+1:]
		if !keep {
			g.drops++
			continue
		}
		line := make([]byte, len(clean)+1)
		copy(line, clean)
		line[len(clean)] = '\n'
		n, err := g.out.Write(line)
		if err != nil {
			return 0, err
		}
		if n != len(line) {
			return 0, io.ErrShortWrite
		}
	}
}

// Close never flushes an incomplete frame.
func (g *frameGuard) Close() error { return nil }
