package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

// contentCarrier is a tool output that brings content blocks of its own, an
// image say, next to its structured fields.
type contentCarrier interface{ toolContent() []sdk.Content }

// resultOf is the result a tool's output asks for: nil lets the SDK render
// the output as text, the default.
func resultOf(out any) *sdk.CallToolResult {
	if c, ok := out.(contentCarrier); ok {
		return &sdk.CallToolResult{Content: c.toolContent()}
	}
	return nil
}
