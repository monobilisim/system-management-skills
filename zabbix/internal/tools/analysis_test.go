package tools

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

// testNow matches the clock connect gives the tools.
var testNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC).Unix()

func ts(offset int64) string { return strconv.FormatInt(testNow+offset, 10) }

func TestProblemHistory(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"event.get": func(p map[string]any) any {
			if _, recovery := p["eventids"]; recovery {
				return []any{map[string]any{"eventid": "11", "clock": ts(-3600 + 3725)}}
			}
			return []any{
				map[string]any{"eventid": "10", "objectid": "100", "clock": ts(-3600), "name": "CPU", "severity": "3", "acknowledged": "1",
					"r_eventid": "11", "hosts": []any{map[string]any{"hostid": "1", "host": "web-1"}}, "acknowledges": []any{map[string]any{"action": "1"}}},
				map[string]any{"eventid": "9", "objectid": "101", "clock": ts(-7200), "name": "Disk", "severity": "4", "acknowledged": "0",
					"r_eventid": "0", "hosts": []any{map[string]any{"hostid": "1", "host": "web-1"}}},
				map[string]any{"eventid": "8", "objectid": "102", "clock": ts(-9000), "name": "Extra", "severity": "2", "acknowledged": "0", "r_eventid": "0"},
			}
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "problem_history_get", map[string]any{"hostids": []any{"1"}, "period": "24h", "limit": 2})
	if isErr {
		t.Fatal(text)
	}
	var out struct {
		Count, Resolved, Unresolved int
		Truncated                   bool
		Problems                    []map[string]any
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Resolved != 1 || out.Unresolved != 1 || !out.Truncated {
		t.Fatalf("answer = %s", text)
	}
	first := out.Problems[0]
	if first["duration"] != "1h 2m 5s" || first["closed_manually"] != true || first["status"] != "resolved" || first["host"] != "web-1" {
		t.Errorf("resolved row = %v", first)
	}
	sent := f.last("event.get")
	if sent.Params["eventids"] == nil {
		t.Fatal("recovery events not read")
	}
	if text, isErr := callTool(t, cs, "problem_history_get", map[string]any{"time_from": 100, "time_till": 100}); !isErr || !strings.Contains(text, "equal values are refused") {
		t.Errorf("equal range: %s", text)
	}
}

func TestItemThresholdSearch(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"item.get": func(map[string]any) any {
			return []any{
				map[string]any{"itemid": "1", "lastvalue": "65"},
				map[string]any{"itemid": "2", "lastvalue": "91.5"},
				map[string]any{"itemid": "3", "lastvalue": "78"},
			}
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, _ := callTool(t, cs, "item_threshold_search", map[string]any{"lastvalue_ge": 70, "result_limit": 1, "output": []any{"itemid"}})
	var out struct {
		Scanned, Matched, Returned int
		Items                      []map[string]any
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(text)
	}
	if out.Scanned != 3 || out.Matched != 2 || out.Returned != 1 || out.Items[0]["itemid"] != "2" {
		t.Errorf("answer = %s", text)
	}
	sent := f.last("item.get").Params
	if !strings.Contains(strings.Join(anyStrings(sent["output"]), ","), "lastvalue") {
		t.Errorf("lastvalue not requested: %v", sent["output"])
	}
}

func anyStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestAnomalyDetect(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"item.get": func(map[string]any) any {
			var items []any
			for i := 1; i <= 5; i++ {
				items = append(items, map[string]any{"itemid": strconv.Itoa(i), "name": "CPU", "hosts": []any{map[string]any{"host": "h" + strconv.Itoa(i)}}})
			}
			return items
		},
		"trend.get": func(map[string]any) any {
			avgs := []string{"10", "10", "10", "10", "50"}
			var rows []any
			for i, a := range avgs {
				rows = append(rows, map[string]any{"itemid": strconv.Itoa(i + 1), "clock": ts(-3600), "num": "60", "value_avg": a})
			}
			return rows
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "anomaly_detect", map[string]any{"hostgroupid": 4, "item_key": "system.cpu.util", "threshold": 1.5})
	if isErr {
		t.Fatal(text)
	}
	var out struct {
		Anomalies     []map[string]any `json:"anomalies"`
		HostsAnalyzed int              `json:"hosts_analyzed"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	// Mean 18, population stddev 16: h5 scores 2.0, the others -0.5.
	if out.HostsAnalyzed != 5 || len(out.Anomalies) != 1 || out.Anomalies[0]["host"] != "h5" || out.Anomalies[0]["z_score"] != 2.0 {
		t.Errorf("answer = %s", text)
	}
}

func TestCapacityForecast(t *testing.T) {
	f := &fakeZabbix{version: "7.0.30", methods: map[string]func(map[string]any) any{
		"item.get": func(map[string]any) any {
			return []any{map[string]any{"itemid": "7", "name": "Disk used", "units": "%", "lastvalue": "60", "hosts": []any{map[string]any{"host": "db-1"}}}}
		},
		"trend.get": func(map[string]any) any {
			var rows []any
			for day := int64(10); day >= 0; day-- { // 2 % per day, ending at 60
				rows = append(rows, map[string]any{"itemid": "7", "clock": ts(-day * 86400), "num": "60", "value_avg": strconv.FormatInt(60-2*day, 10)})
			}
			return rows
		},
	}}
	cs := connect(t, map[string]*fakeZabbix{"main": f}, "main")
	text, isErr := callTool(t, cs, "capacity_forecast", map[string]any{"hostid": "3", "item_key": "vfs.fs.size[/,pused]", "threshold": 90})
	if isErr {
		t.Fatal(text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	if math.Abs(out["daily_change"].(float64)-2) > 1e-6 || out["days_until_threshold"] != 15.0 || out["forecast_date"] != "2026-12-29" || out["r_squared"] != 1.0 {
		t.Errorf("answer = %s", text)
	}
	text, _ = callTool(t, cs, "capacity_forecast", map[string]any{"hostid": "3", "item_key": "k", "threshold": 50})
	if err := json.Unmarshal([]byte(text), &out); err != nil || out["days_until_threshold"] != nil {
		t.Errorf("already over the threshold: %s", text)
	}
}
