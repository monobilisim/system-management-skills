//go:build dcwrite

package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Write registers a write tool. It exists only in builds with the dcwrite tag: the `-ro`
// variant cannot call it, so it cannot hold a write tool.
//
// The tool is marked readOnlyHint false, and destructiveHint as given (true when it deletes or
// overwrites). Before h runs, the person confirms the exact call (core/guard): summary says
// what changes, on which target. No confirmation, no write. Every call is audited.
func Write[In any](s *Server, t *mcp.Tool, destructive bool, target func(In) string, summary func(In) string, h Handler[In]) {
	tool := *t
	ann := mcp.ToolAnnotations{}
	if t.Annotations != nil {
		ann = *t.Annotations
	}
	ann.ReadOnlyHint = false
	ann.DestructiveHint = new(destructive)
	tool.Annotations = &ann
	confirmed := func(ctx context.Context, req *mcp.CallToolRequest, in In) (any, error) {
		if result, ok := s.confirm.Check(req, summary(in)); !ok {
			return result, nil
		}
		return h(ctx, req, in)
	}
	mcp.AddTool(s.MCP, &tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		return callTyped(ctx, s, req, in, true, target, confirmed), nil, nil
	})
}
