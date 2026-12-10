package tools

import (
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Code is one fixed public tool error code.
type Code string

const (
	CodeInvalidArguments Code = "INVALID_ARGUMENTS"
	CodeContentRejected  Code = "CONTENT_REJECTED"
	CodeBodyTooLarge     Code = "BODY_TOO_LARGE"
	CodeWordsetUnavail   Code = "WORDSET_UNAVAILABLE"
	CodeStoreUnavail     Code = "WORDSET_STORE_UNAVAILABLE"
	CodeWorkUnavail      Code = "WORK_UNAVAILABLE"
	CodeUnknownTool      Code = "UNKNOWN_TOOL"
	CodeToolFailed       Code = "TOOL_FAILED"
)

// Status returns the fixed HTTP-style status for a tool error.
func (c Code) Status() int {
	switch c {
	case CodeInvalidArguments, CodeContentRejected:
		return 422
	case CodeBodyTooLarge:
		return 413
	case CodeWordsetUnavail, CodeUnknownTool:
		return 404
	case CodeStoreUnavail, CodeWorkUnavail:
		return 503
	default:
		return 500
	}
}

// Fail returns only the fixed code/status envelope, in both result channels.
func Fail(c Code) *mcp.CallToolResult {
	body := struct {
		Error struct {
			Code   Code `json:"code"`
			Status int  `json:"status"`
		} `json:"error"`
	}{}
	body.Error.Code = c
	body.Error.Status = c.Status()
	b, _ := json.Marshal(body)
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: json.RawMessage(b),
	}
}

func succeed(v any) *mcp.CallToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return Fail(CodeToolFailed)
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(b)}},
		StructuredContent: json.RawMessage(b),
	}
}
