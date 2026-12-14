//go:build dcwrite

package mcpserver

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWriteToolAsksFirst(t *testing.T) {
	for _, tc := range []struct {
		answer  *mcp.ElicitResult
		wantRun bool
		outcome string
	}{
		{&mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, true, `"outcome":"ok"`},
		{&mcp.ElicitResult{Action: "decline"}, false, `"outcome":"declined"`},
	} {
		ran := false
		opts := &mcp.ClientOptions{
			ElicitationHandler: func(ctx context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				if !strings.Contains(req.Params.Message, "Delete host web-1") {
					t.Errorf("question lacks the summary: %q", req.Params.Message)
				}
				return tc.answer, nil
			},
		}
		_, cs, buf := testServer(t, func(s *Server) {
			Write(s, &mcp.Tool{Name: "host_delete"}, true, func(in lookup) string { return in.Host },
				func(in lookup) string { return "Delete host " + in.Host + "." },
				func(ctx context.Context, req *mcp.CallToolRequest, in lookup) (any, error) {
					ran = true
					return map[string]any{"deleted": in.Host}, nil
				})
		}, opts)
		ctx := context.Background()
		tools, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if ann := tools.Tools[0].Annotations; ann.ReadOnlyHint || !*ann.DestructiveHint {
			t.Fatalf("annotations = %+v", ann)
		}
		res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "host_delete", Arguments: map[string]any{"host": "web-1"}})
		if err != nil {
			t.Fatal(err)
		}
		if ran != tc.wantRun || res.IsError == tc.wantRun {
			t.Errorf("answer %s: ran=%v isError=%v", tc.answer.Action, ran, res.IsError)
		}
		if !strings.Contains(buf.String(), tc.outcome) || !strings.Contains(buf.String(), `"write":true`) {
			t.Errorf("audit = %s, want %s", buf.String(), tc.outcome)
		}
	}
}
