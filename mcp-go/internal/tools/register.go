package tools

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/roeybar/mordecai/mcp-go/internal/wordset"
)

// Store is the wordset storage boundary used by the five tools.
type Store interface {
	Create(wordset.CreateInput) (wordset.Wordset, error)
	Get(id string) (wordset.Wordset, error)
	List() ([]wordset.Wordset, error)
}

// Scanner rejects text when the configured content filter finds a match.
type Scanner interface {
	Rejects(text string) bool
}

// Deps supplies the already configured store and content filter.
type Deps struct {
	Store   Store
	Scanner Scanner
}

// Register installs the five tools using raw argument handlers.
func Register(s *mcp.Server, d Deps) error {
	if d.Store == nil || d.Scanner == nil {
		return errDependencies
	}
	for _, tool := range []struct{ name, description string }{
		{NameMakeWordset, DescMakeWordset},
		{NameTranslate, DescTranslate},
		{NameCheck, DescCheck},
		{NameListWordsets, DescListWordsets},
		{NameReadWordset, DescReadWordset},
	} {
		s.AddTool(&mcp.Tool{Name: tool.name, Description: tool.description, InputSchema: inputSchema(tool.name)},
			func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return guard(ctx, d, tool.name, req.Params.Arguments)
			})
	}
	return nil
}

// CallGuard rejects unknown tool names before SDK errors can echo them.
func CallGuard() mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			call, ok := req.(*mcp.CallToolRequest)
			if !ok || call == nil || call.Params == nil {
				return Fail(CodeToolFailed), nil
			}
			if handlerFor(call.Params.Name) == nil {
				return Fail(CodeUnknownTool), nil
			}
			return next(ctx, method, req)
		}
	}
}

// Dispatch calls the same guarded path used by SDK handlers.
func Dispatch(ctx context.Context, d Deps, name string, args json.RawMessage) (*mcp.CallToolResult, error) {
	if handlerFor(name) == nil {
		return Fail(CodeUnknownTool), nil
	}
	return guard(ctx, d, name, args)
}

func guard(ctx context.Context, d Deps, name string, args json.RawMessage) (result *mcp.CallToolResult, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		if recover() != nil {
			result, err = Fail(CodeToolFailed), nil
		}
	}()
	if len(args) > MaxArgumentBytes {
		return Fail(CodeBodyTooLarge), nil
	}
	if CheckRaw(args) != nil {
		return Fail(CodeInvalidArguments), nil
	}
	handler := handlerFor(name)
	if handler == nil {
		return Fail(CodeUnknownTool), nil
	}
	result = handler(d, args)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func handlerFor(name string) func(Deps, json.RawMessage) *mcp.CallToolResult {
	switch name {
	case NameMakeWordset:
		return makeWordset
	case NameTranslate:
		return translate
	case NameCheck:
		return checkTranslation
	case NameListWordsets:
		return listWordsets
	case NameReadWordset:
		return readWordset
	default:
		return nil
	}
}
