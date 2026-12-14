package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/config"
	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
)

// fakeZabbix answers JSON-RPC calls from a table of methods. It records every call.
type fakeZabbix struct {
	version string
	methods map[string]func(params map[string]any) any
	errors  map[string]*api.Error

	// Web frontend: login with user and pass, chart2.php answers png.
	user, pass string
	png        []byte
	logins     int

	mu    sync.Mutex
	calls []call
}

type call struct {
	Method string
	Raw    json.RawMessage
	Params map[string]any
	Auth   string
	Header string
}

func (f *fakeZabbix) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/index.php"):
		_ = r.ParseForm()
		if f.user != "" && r.Form.Get("name") == f.user && r.Form.Get("password") == f.pass {
			f.mu.Lock()
			f.logins++
			f.mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: "zbx_session", Value: "s1", Path: "/"})
			w.Header().Set("Location", "zabbix.php?action=dashboard.view")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("<html>login</html>"))
		return
	case strings.HasSuffix(r.URL.Path, "/chart2.php"):
		if ck, err := r.Cookie("zbx_session"); err != nil || ck.Value != "s1" || r.URL.Query().Get("graphid") != "42" {
			_, _ = w.Write([]byte("<html>login</html>"))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(f.png)
		return
	}
	var req struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		ID     int64           `json:"id"`
		Auth   string          `json:"auth"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad", http.StatusBadRequest)
		return
	}
	params := map[string]any{}
	_ = json.Unmarshal(req.Params, &params)
	f.mu.Lock()
	f.calls = append(f.calls, call{Method: req.Method, Raw: req.Params, Params: params, Auth: req.Auth, Header: r.Header.Get("Authorization")})
	f.mu.Unlock()
	resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	switch {
	case req.Method == "apiinfo.version":
		resp["result"] = f.version
	case f.errors[req.Method] != nil:
		resp["error"] = f.errors[req.Method]
	case f.methods[req.Method] != nil:
		resp["result"] = f.methods[req.Method](params)
	case req.Method == "settings.get":
		resp["result"] = map[string]any{"default_timezone": "Europe/Istanbul"}
	default:
		resp["error"] = &api.Error{Code: -32601, Message: "Method not found.", Data: req.Method}
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (f *fakeZabbix) last(method string) call {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i].Method == method {
			return f.calls[i]
		}
	}
	return call{}
}

// connect starts the zabbix tools against fakes (first = default) and returns a client.
func connect(t *testing.T, fakes map[string]*fakeZabbix, order ...string) *mcp.ClientSession {
	t.Helper()
	return connectWith(t, fakes, nil, nil, order...)
}

// connectWith also takes client options (elicitation) and a setup step per Zabbix client.
func connectWith(t *testing.T, fakes map[string]*fakeZabbix, opts *mcp.ClientOptions, setup func(*api.Client), order ...string) *mcp.ClientSession {
	t.Helper()
	var clients []*api.Client
	for _, name := range order {
		srv := httptest.NewServer(fakes[name])
		t.Cleanup(srv.Close)
		c := api.NewTestClient(name, srv.URL, "tok-"+name, srv.Client())
		if setup != nil {
			setup(c)
		}
		clients = append(clients, c)
	}
	common := config.Common{}
	common.Audit.Path = filepath.Join(t.TempDir(), "audit.jsonl")
	s, err := mcpserver.New("zabbix", "", common)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	if err := Register(s, &Deps{Servers: api.NewTestServers(clients...), Now: func() time.Time { return now }}); err != nil {
		t.Fatal(err)
	}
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
	return cs
}

func callTool(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestGetToolPassesParamsAndRemovesSecrets(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"mediatype.get": func(map[string]any) any {
			return []any{map[string]any{"name": "Mail", "passwd": "hunter2", "parameters": []any{map[string]any{"name": "token", "value": "abc"}}}}
		},
		"usermacro.get": func(map[string]any) any {
			return []any{map[string]any{"macro": "{$DB}", "type": "1", "value": "s3cret"}, map[string]any{"macro": "{$P}", "type": "0", "value": "10050"}}
		},
		"trend.get": func(map[string]any) any { return []any{} },
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")

	text, isErr := callTool(t, cs, "mediatype_get", map[string]any{"output": "extend", "extra_params": map[string]any{"selectUsers": "extend"}})
	if isErr || strings.Contains(text, "hunter2") || strings.Contains(text, `"abc"`) {
		t.Errorf("mediatype_get leaked or failed: %s", text)
	}
	if got := f.last("mediatype.get"); got.Params["selectUsers"] != "extend" || got.Header != "Bearer tok-main" || got.Auth != "" {
		t.Errorf("mediatype.get call = %+v, want extra_params merged and the token in the header", got)
	}

	text, _ = callTool(t, cs, "usermacro_get", map[string]any{"output": "extend"})
	if strings.Contains(text, "s3cret") || !strings.Contains(text, "10050") {
		t.Errorf("usermacro_get: %s", text)
	}

	callTool(t, cs, "trend_get", map[string]any{"itemids": []any{"1"}, "time_from": "now-24h"})
	if got := f.last("trend.get").Params["time_from"]; got != "1797163200" {
		t.Errorf("time_from = %v, want now-24h as a Unix time", got)
	}
}

func TestOldZabbixSendsTokenInBody(t *testing.T) {
	f := &fakeZabbix{version: "6.0.20", methods: map[string]func(map[string]any) any{
		"host.get": func(map[string]any) any { return []any{} },
	}}
	cs := connect(t, map[string]*fakeZabbix{"old": f}, "old")
	callTool(t, cs, "host_get", nil)
	if got := f.last("host.get"); got.Auth != "tok-old" || got.Header != "" {
		t.Errorf("host.get on 6.0 = %+v, want the token in the body", got)
	}
}

func TestConfigurationExport(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"configuration.export": func(p map[string]any) any {
			if p["format"] != "json" {
				t.Errorf("export asked Zabbix for %v, want json", p["format"])
			}
			return `{"zabbix_export":{"version":"7.0","media_types":[{"name":"Mail","password":"hunter2"}]}}`
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "configuration_export", map[string]any{"params": map[string]any{"format": "yaml", "options": map[string]any{"mediaTypes": []any{"1"}}}})
	if isErr || strings.Contains(text, "hunter2") || !strings.Contains(text, "zabbix_export:") {
		t.Errorf("export: %s", text)
	}
	if text, isErr := callTool(t, cs, "configuration_export", map[string]any{"params": map[string]any{"format": "xml"}}); !isErr || !strings.Contains(text, "not offered") {
		t.Errorf("xml export: %s", text)
	}
}

func TestProblemActive(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"problem.get": func(map[string]any) any {
			return []any{
				map[string]any{"eventid": "9", "objectid": "100", "severity": "4", "name": "Disk full", "clock": "1797249600", "acknowledged": "0", "suppressed": "0"},
				map[string]any{"eventid": "8", "objectid": "200", "severity": "2", "name": "Old", "clock": "1797249000", "acknowledged": "1", "suppressed": "0"},
			}
		},
		"trigger.get": func(map[string]any) any {
			return []any{map[string]any{"triggerid": "100", "hosts": []any{map[string]any{"hostid": "1", "host": "db-1"}}}}
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "problem_active_get", map[string]any{"limit": 10, "groupids": []any{5}})
	if isErr {
		t.Fatal(text)
	}
	var out struct {
		Count       int          `json:"count"`
		FilteredOut int          `json:"filtered_out"`
		Problems    []problemRow `json:"problems"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	want := problemRow{EventID: "9", TriggerID: "100", Host: "db-1", Name: "Disk full", Severity: 4, SeverityLabel: "high", Time: "2026-12-14T15:00:00+03:00"}
	if out.Count != 1 || out.FilteredOut != 1 || out.Problems[0] != want {
		t.Errorf("problem_active_get = %+v", out)
	}
	if got := f.last("problem.get").Params; got["groupids"].([]any)[0] != "5" || got["limit"] != float64(10) {
		t.Errorf("problem.get params = %v", got)
	}
}

func TestHealthCheck(t *testing.T) {
	ok := &fakeZabbix{version: "6.0.20", methods: map[string]func(map[string]any) any{"hostgroup.get": func(map[string]any) any { return "3" }}}
	expired := &fakeZabbix{version: "7.0.30", errors: map[string]*api.Error{"hostgroup.get": {Code: -32602, Message: "Invalid params.", Data: "API token expired."}}}
	cs := connect(t, map[string]*fakeZabbix{"a": ok, "b": expired}, "a", "b")
	text, isErr := callTool(t, cs, "health_check", nil)
	if isErr {
		t.Fatal(text)
	}
	var out struct {
		Variant string                  `json:"variant"`
		Servers map[string]serverHealth `json:"zabbix_servers"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	a, b := out.Servers["server_1"], out.Servers["server_2"]
	if a.Status != "ok" || a.Timezone != "Europe/Istanbul" || !strings.Contains(strings.Join(a.UnavailableTools, ","), "mfa_get") {
		t.Errorf("server_1 = %+v", a)
	}
	if b.Status != "error" || b.Reason != "token_expired" {
		t.Errorf("server_2 = %+v", b)
	}
	if out.Variant != mcpserver.Variant {
		t.Errorf("variant = %q", out.Variant)
	}
}

func TestNotConfiguredAndUnknownServer(t *testing.T) {
	cs := connect(t, map[string]*fakeZabbix{})
	if text, isErr := callTool(t, cs, "host_get", nil); !isErr || !strings.Contains(text, "[zabbix.<name>]") {
		t.Errorf("unconfigured host_get: %s", text)
	}
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"host.get": func(map[string]any) any { return []any{} },
	}}
	cs = connect(t, map[string]*fakeZabbix{"main": f}, "main")
	if text, isErr := callTool(t, cs, "host_get", map[string]any{"server": "nope"}); !isErr || !strings.Contains(text, "Available: main") {
		t.Errorf("unknown server: %s", text)
	}
	if text, isErr := callTool(t, cs, "host_status_get", map[string]any{"host": "x"}); !isErr || !strings.Contains(text, "No host matched the query") {
		t.Errorf("host_status_get: %s", text)
	}
}
