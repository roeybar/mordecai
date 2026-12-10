//go:build tools

// Package deps lists the module's two direct requirements, the MCP SDK and x/text, under the tools build tag so go mod tidy keeps them.
package deps

import (
	_ "github.com/modelcontextprotocol/go-sdk/mcp"
	_ "golang.org/x/text/unicode/norm"
)
