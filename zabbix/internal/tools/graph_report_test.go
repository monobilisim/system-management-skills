package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
)

func TestGraphRenderLogsInOnceAndReturnsPNG(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake")
	f := &fakeZabbix{version: "7.0.30", user: "viewer", pass: "pw", png: png}
	cs := connectWith(t, map[string]*fakeZabbix{"main": f}, nil, func(c *api.Client) { c.SetFrontendLogin("viewer", "pw") }, "main")
	for range 2 {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "graph_render", Arguments: map[string]any{"graphid": 42, "period": "6h"}})
		if err != nil || res.IsError {
			t.Fatalf("graph_render: %v %+v", err, res)
		}
		if img, ok := res.Content[0].(*mcp.ImageContent); !ok || !bytes.Equal(img.Data, png) || img.MIMEType != "image/png" {
			t.Fatalf("graph_render content = %#v", res.Content[0])
		}
	}
	if f.logins != 1 {
		t.Errorf("logins = %d, want one session reused", f.logins)
	}
	if text, isErr := callTool(t, cs, "graph_render", map[string]any{"graphid": "7"}); !isErr || strings.Contains(text, "pw") {
		t.Errorf("wrong graph: %s", text)
	}
	plain := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	if text, isErr := callTool(t, plain, "graph_render", map[string]any{"graphid": "42"}); !isErr || !strings.Contains(text, "frontend_username") {
		t.Errorf("without a frontend login: %s", text)
	}
}

func TestReportGenerateAvailability(t *testing.T) {
	// now is 2026-12-14 12:00 UTC (connect); web-1 is down 1h of the last 1d: 95.833 %.
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"hostgroup.get": func(map[string]any) any { return []any{map[string]any{"name": "Linux servers"}} },
		"host.get": func(map[string]any) any {
			return []any{map[string]any{"hostid": "1", "host": "web-1", "name": "web-1"}, map[string]any{"hostid": "2", "host": "db-1", "name": "db-1"}}
		},
		"event.get": func(p map[string]any) any {
			if p["eventids"] != nil {
				return []any{map[string]any{"eventid": "11", "clock": "1797249600"}} // 12:00
			}
			return []any{
				map[string]any{"clock": "1797246000", "r_eventid": "11", "hosts": []any{map[string]any{"hostid": "1"}}}, // 11:00
				map[string]any{"clock": "1797247800", "r_eventid": "11", "hosts": []any{map[string]any{"hostid": "1"}}}, // overlaps
			}
		},
	}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	data, err := availabilityReport(context.Background(), api.NewTestClient("main", srv.URL, "tok", srv.Client()), "5",
		[]reportHost{{HostID: "1", Name: "web-1"}, {HostID: "2", Name: "db-1"}}, 1797249600-86400, 1797249600)
	if err != nil || len(data.rows) != 2 || data.rows[0][0] != "web-1" || data.rows[0][1] != "95.833 %" || data.rows[0][3] != "1" || data.rows[1][1] != "100.000 %" {
		t.Fatalf("availability rows = %v, %v", data, err)
	}

	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "report_generate", map[string]any{"report_type": "availability", "hostgroupid": "5", "period": "1d"})
	if isErr {
		t.Fatal(text)
	}
	var answer struct {
		Pages     int    `json:"pages"`
		ReportURI string `json:"report_uri"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil || answer.Pages != 1 || !strings.HasPrefix(answer.ReportURI, "zabbix://reports/") {
		t.Fatalf("answer = %s", text)
	}
	res, err := cs.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: answer.ReportURI})
	if err != nil || !bytes.HasPrefix(res.Contents[0].Blob, []byte("%PDF-1.4")) {
		t.Fatalf("resource: %v", err)
	}
	if text, isErr := callTool(t, cs, "report_generate", map[string]any{"report_type": "availability", "hostgroupid": "5", "period": "1m"}); !isErr || !strings.Contains(text, "Invalid period format") {
		t.Errorf("period 1m: %s", text)
	}
}
