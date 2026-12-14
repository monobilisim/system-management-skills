package mcpserver

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/audit"
	"github.com/monobilisim/system-management-skills/core/config"
)

// testServer returns a server with tool, an audit buffer and a connected client session.
func testServer(t *testing.T, register func(*Server), opts *mcp.ClientOptions) (*Server, *mcp.ClientSession, *bytes.Buffer) {
	t.Helper()
	common := config.Common{}
	common.Server.ResponseMaxChars = 120
	s, err := New("demo", "Demo.", common)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s.audit = audit.New(&buf, "demo", Variant, Version)
	register(s)
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := s.MCP.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, opts).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return s, cs, &buf
}

type lookup struct {
	Host string `json:"host"`
}

func TestReadTool(t *testing.T) {
	_, cs, buf := testServer(t, func(s *Server) {
		Read(s, &mcp.Tool{Name: "host_get", Description: "Host."}, func(in lookup) string { return in.Host },
			func(ctx context.Context, req *mcp.CallToolRequest, in lookup) (any, error) {
				return map[string]any{"host": in.Host, "tls_psk": "abc123", "zz_notes": strings.Repeat("x", 200)}, nil
			})
	}, nil)
	ctx := context.Background()

	tools, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	ann := tools.Tools[0].Annotations
	if ann == nil || !ann.ReadOnlyHint || ann.DestructiveHint == nil || *ann.DestructiveHint {
		t.Fatalf("annotations = %+v, want readOnlyHint true, destructiveHint false", ann)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "host_get", Arguments: map[string]any{"host": "web-1"}})
	if err != nil {
		t.Fatal(err)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if strings.Contains(text, "abc123") || !strings.Contains(text, `"tls_psk":"[secret removed]"`) {
		t.Errorf("secret not removed: %s", text)
	}
	if !strings.Contains(text, "[TRUNCATED: showing 120 of ") {
		t.Errorf("answer not cut at response_max_chars: %s", text)
	}
	line := buf.String()
	for _, want := range []string{`"tool":"host_get"`, `"target":"web-1"`, `"outcome":"ok"`, `"write":false`} {
		if !strings.Contains(line, want) {
			t.Errorf("audit line lacks %s: %s", want, line)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("çğüşöı", 10); got != "çğüşöı" {
		t.Errorf("short text changed: %q", got)
	}
	if got := Truncate("çğüşöı", 3); !strings.HasPrefix(got, "çğü\n[TRUNCATED: showing 3 of 6 characters") {
		t.Errorf("Truncate = %q", got)
	}
}
