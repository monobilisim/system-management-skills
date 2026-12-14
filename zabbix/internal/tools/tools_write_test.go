//go:build dcwrite

package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
)

// confirmAll answers yes to every confirmation and keeps the questions.
func confirmAll(questions *[]string) *mcp.ClientOptions {
	return &mcp.ClientOptions{ElicitationHandler: func(ctx context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
		*questions = append(*questions, req.Params.Message)
		return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}, nil
	}}
}

func TestWriteToolsConfirmThenCall(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"host.delete": func(map[string]any) any { return map[string]any{"hostids": []string{"10084"}} },
		"user.create": func(map[string]any) any { return map[string]any{"userids": []string{"7"}} },
	}}
	var questions []string
	cs := connectWith(t, map[string]*fakeZabbix{"main": f}, confirmAll(&questions), nil, "main")

	text, isErr := callTool(t, cs, "host_delete", map[string]any{"ids": []any{"10084"}})
	if isErr || !strings.Contains(text, "10084") || string(f.last("host.delete").Raw) != `["10084"]` {
		t.Fatalf("host_delete: %s, raw params %s", text, f.last("host.delete").Raw)
	}
	_, isErr = callTool(t, cs, "user_create", map[string]any{"params": map[string]any{"username": "ayse", "passwd": "Gizli-Parola-123", "roleid": "1"}})
	if isErr || f.last("user.create").Params["passwd"] != "Gizli-Parola-123" {
		t.Fatalf("user_create did not reach Zabbix with its password")
	}
	if len(questions) != 2 || !strings.Contains(questions[0], "host.delete 10084") || strings.Contains(strings.Join(questions, " "), "Gizli-Parola-123") {
		t.Errorf("confirmation questions = %q", questions)
	}
}

func TestWriteToolRefusesReadOnlyServer(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{"host.update": func(map[string]any) any { return true }}}
	var questions []string
	cs := connectWith(t, map[string]*fakeZabbix{"main": f}, confirmAll(&questions), func(c *api.Client) { c.ReadOnly = true }, "main")
	text, isErr := callTool(t, cs, "host_update", map[string]any{"params": map[string]any{"hostid": "1", "status": 1}})
	if !isErr || !strings.Contains(text, "Server 'main' is configured as read-only") || f.last("host.update").Method != "" {
		t.Errorf("host_update on a read-only server: %s", text)
	}
}
