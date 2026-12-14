package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
)

func (d *Deps) registerAnalysis(s *mcpserver.Server) {
	timeProp := func(desc string) *jsonschema.Schema {
		return &jsonschema.Schema{Types: []string{"string", "integer"}, Description: desc}
	}
	mcpserver.Read(s, &mcp.Tool{
		Name: "problem_history_get",
		Description: "Problems that started in a time range, resolved or not, Warning and above unless severities says otherwise. " +
			"Range: period (24h, 7d) or time_from / time_till (now-3d, now-3d/d, a date, ISO 8601 or a Unix time). Rows: eventid, triggerid, " +
			"hostid, host, name, severity, severity_label, clock, time, acknowledged, status (resolved or unresolved); a resolved one adds " +
			"resolved_clock, resolved_time, duration, duration_s and closed_manually. count, resolved and unresolved count this answer; " +
			"truncated true means there are more: call again with time_till set to the clock of the last row.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"hostids":    idsSchema("Only these hosts."),
			"groupids":   idsSchema("Only these host groups."),
			"period":     {Type: "string", Description: "How far back from now, instead of time_from: 24h, 7d."},
			"time_from":  timeProp("Start of the range."),
			"time_till":  timeProp("End of the range. Default now."),
			"severities": {Type: "array", Items: &jsonschema.Schema{Type: "integer"}, Description: "Severities 0-5. Default [2, 3, 4, 5]."},
			"status":     {Type: "string", Enum: []any{"all", "resolved", "unresolved"}, Description: "Default all."},
			"limit":      {Type: "integer", Description: "Most rows. Default 100, at most 1000."},
			"sortorder":  {Type: "string", Enum: []any{"ASC", "DESC"}, Description: "DESC (default) newest first."},
		}),
	}, serverTarget[historyRangeIn](d, "problem_history_get"), d.problemHistory)

	mcpserver.Read(s, &mcp.Tool{
		Name: "item_threshold_search",
		Description: "Numeric items whose last value passes a threshold, highest first: item_get parameters (hostids, groupids, search, " +
			"filter, output, extra_params) plus lastvalue_ge / lastvalue_gt / lastvalue_le / lastvalue_lt, sort_desc and result_limit. " +
			"The answer has scanned, matched, returned and items with lastvalue.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"hostids":      idsSchema("Only these hosts."),
			"groupids":     idsSchema("Only these host groups."),
			"search":       {Type: "object", Description: "Substring matches, such as {\"key_\": \"vfs.fs.size\"}."},
			"filter":       {Type: "object", Description: "Exact matches."},
			"output":       {Description: "Item fields; lastvalue is always added."},
			"extra_params": {Type: "object", Description: "More item.get parameters, such as selectHosts or monitored."},
			"lastvalue_ge": {Type: "number"}, "lastvalue_gt": {Type: "number"},
			"lastvalue_le": {Type: "number"}, "lastvalue_lt": {Type: "number"},
			"sort_desc":    {Type: "boolean", Description: "Highest first (default true)."},
			"result_limit": {Type: "integer", Description: "Most items returned. Default 20, at most 500."},
		}),
	}, d.target("item_threshold_search"), d.itemThresholdSearch)

	mcpserver.Read(s, &mcp.Tool{
		Name: "anomaly_detect",
		Description: "Hosts of a group whose average of one item stands out: each host's average from the hourly trends, scored as its " +
			"distance from the group mean in standard deviations (z_score). With N hosts no score can exceed sqrt(N-1). Answer: anomalies " +
			"(host, item, avg_value, z_score, global_mean, global_stddev) sorted by distance, hosts_analyzed, global_mean, global_stddev, threshold, period.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"hostgroupid": {Types: []string{"string", "integer"}, Description: "Host group ID."},
			"item_key":    {Type: "string", Description: "Exact item key."},
			"period":      {Type: "string", Description: "Trend range: 24h, 7d (default), 30d."},
			"threshold":   {Type: "number", Description: "Smallest |z_score| reported. Default 2.0."},
		}, "hostgroupid", "item_key"),
	}, serverTarget[anomalyIn](d, "anomaly_detect"), d.anomalyDetect)

	mcpserver.Read(s, &mcp.Tool{
		Name: "capacity_forecast",
		Description: "When one item reaches a threshold: a straight line through its hourly trend averages. Answer: host, item_name, units, " +
			"current_value, daily_change (units per day), days_until_threshold and forecast_date (UTC date; null when already at or over " +
			"the threshold, or when daily_change is zero or negative), r_squared, data_points.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"hostid":    {Types: []string{"string", "integer"}, Description: "Host ID."},
			"item_key":  {Type: "string", Description: "Exact item key."},
			"threshold": {Type: "number", Description: "Value to forecast, in the item's units."},
			"period":    {Type: "string", Description: "Trend range: 7d, 30d (default), 90d."},
		}, "hostid", "item_key", "threshold"),
	}, serverTarget[forecastIn](d, "capacity_forecast"), d.capacityForecast)
}

// --- problem_history_get ---

type historyRangeIn struct {
	Server     string          `json:"server"`
	HostIDs    IDList          `json:"hostids"`
	GroupIDs   IDList          `json:"groupids"`
	Period     string          `json:"period"`
	TimeFrom   json.RawMessage `json:"time_from"`
	TimeTill   json.RawMessage `json:"time_till"`
	Severities []int           `json:"severities"`
	Status     string          `json:"status"`
	Limit      int             `json:"limit"`
	SortOrder  string          `json:"sortorder"`
}

func (in historyRangeIn) serverName() string { return in.Server }

func rawTime(raw json.RawMessage, now time.Time, loc *time.Location) (int64, bool, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return 0, false, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false, err
	}
	ts, err := ParseTime(v, now, loc)
	return ts, true, err
}

func (d *Deps) problemHistory(ctx context.Context, req *mcp.CallToolRequest, in historyRangeIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	loc := c.Location(ctx)
	now := d.Now()
	till, hasTill, err := rawTime(in.TimeTill, now, loc)
	if err != nil {
		return nil, fmt.Errorf("time_till: %w", err)
	}
	if !hasTill {
		till = now.Unix()
	}
	from, hasFrom, err := rawTime(in.TimeFrom, now, loc)
	if err != nil {
		return nil, fmt.Errorf("time_from: %w", err)
	}
	switch {
	case hasFrom && in.Period != "":
		return nil, fmt.Errorf("give period or time_from, not both")
	case !hasFrom:
		p, err := ParsePeriod(cmp.Or(in.Period, "24h"))
		if err != nil {
			return nil, err
		}
		from = time.Unix(till, 0).Add(-p).Unix()
	}
	if from >= till {
		return nil, fmt.Errorf("time_from must be before time_till (equal values are refused)")
	}
	limit := cmp.Or(in.Limit, 100)
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("limit %d: use 1 to 1000", in.Limit)
	}
	severities := in.Severities
	if len(severities) == 0 {
		severities = operatorSeverities
	}
	status := cmp.Or(in.Status, "all")
	if status != "all" && status != "resolved" && status != "unresolved" {
		return nil, fmt.Errorf("status %q: use all, resolved or unresolved", in.Status)
	}
	order := cmp.Or(strings.ToUpper(in.SortOrder), "DESC")
	if order != "ASC" && order != "DESC" {
		return nil, fmt.Errorf("sortorder %q: use ASC or DESC", in.SortOrder)
	}
	params := map[string]any{
		"output":              []string{"eventid", "objectid", "clock", "name", "severity", "acknowledged", "r_eventid"},
		"source":              0,
		"object":              0,
		"value":               1,
		"time_from":           strconv.FormatInt(from, 10),
		"time_till":           strconv.FormatInt(till, 10),
		"severities":          severities,
		"selectHosts":         []string{"hostid", "host"},
		"select_acknowledges": []string{"action"},
		"sortfield":           []string{"clock", "eventid"},
		"sortorder":           order,
		"limit":               limit + 1,
	}
	if len(in.HostIDs) > 0 {
		params["hostids"] = []string(in.HostIDs)
	}
	if len(in.GroupIDs) > 0 {
		params["groupids"] = []string(in.GroupIDs)
	}
	var events []struct {
		EventID      string    `json:"eventid"`
		ObjectID     string    `json:"objectid"`
		Clock        string    `json:"clock"`
		Name         string    `json:"name"`
		Severity     string    `json:"severity"`
		Acknowledged string    `json:"acknowledged"`
		REventID     string    `json:"r_eventid"`
		Hosts        []hostRef `json:"hosts"`
		Acknowledges []struct {
			Action string `json:"action"`
		} `json:"acknowledges"`
	}
	if err := c.Call(ctx, "event.get", params, &events); err != nil {
		return nil, err
	}
	truncated := len(events) > limit
	if truncated {
		events = events[:limit]
	}
	var recoveryIDs []string
	for _, e := range events {
		if e.REventID != "" && e.REventID != "0" {
			recoveryIDs = append(recoveryIDs, e.REventID)
		}
	}
	recoveredAt := map[string]int64{}
	if len(recoveryIDs) > 0 {
		var recoveries []struct {
			EventID string `json:"eventid"`
			Clock   string `json:"clock"`
		}
		if err := c.Call(ctx, "event.get", map[string]any{"eventids": recoveryIDs, "output": []string{"eventid", "clock"}}, &recoveries); err != nil {
			return nil, err
		}
		for _, r := range recoveries {
			recoveredAt[r.EventID], _ = strconv.ParseInt(r.Clock, 10, 64)
		}
	}
	rows := []map[string]any{}
	resolved, unresolved := 0, 0
	for _, e := range events {
		clock, _ := strconv.ParseInt(e.Clock, 10, 64)
		sev, _ := strconv.Atoi(e.Severity)
		ack, _ := strconv.Atoi(e.Acknowledged)
		rclock, isResolved := recoveredAt[e.REventID]
		if (status == "resolved" && !isResolved) || (status == "unresolved" && isResolved) {
			continue
		}
		hostIDs, hostNames := []string{}, []string{}
		for _, h := range e.Hosts {
			hostIDs, hostNames = append(hostIDs, h.HostID), append(hostNames, h.Host)
		}
		row := map[string]any{
			"eventid": e.EventID, "triggerid": e.ObjectID, "hostid": strings.Join(hostIDs, ","), "host": strings.Join(hostNames, ", "),
			"name": e.Name, "severity": sev, "severity_label": label(sev), "clock": clock, "time": localTime(clock, loc),
			"acknowledged": ack, "status": "unresolved",
		}
		if isResolved {
			resolved++
			closedManually := false
			for _, a := range e.Acknowledges {
				if n, err := strconv.Atoi(a.Action); err == nil && n&1 == 1 {
					closedManually = true
				}
			}
			row["status"] = "resolved"
			row["resolved_clock"] = rclock
			row["resolved_time"] = localTime(rclock, loc)
			row["duration_s"] = rclock - clock
			row["duration"] = humanDuration(rclock - clock)
			row["closed_manually"] = closedManually
		} else {
			unresolved++
		}
		rows = append(rows, row)
	}
	return map[string]any{
		"time_from": localTime(from, loc), "time_till": localTime(till, loc), "severities": severities,
		"count": len(rows), "resolved": resolved, "unresolved": unresolved, "truncated": truncated, "problems": rows,
	}, nil
}

func label(sev int) string {
	if sev >= 0 && sev < len(severityLabels) {
		return severityLabels[sev]
	}
	return ""
}

// humanDuration writes 3725 as "1h 2m 5s".
func humanDuration(s int64) string {
	if s < 0 {
		s = 0
	}
	d, h, m, sec := s/86400, s%86400/3600, s%3600/60, s%60
	var parts []string
	if d > 0 {
		parts = append(parts, strconv.FormatInt(d, 10)+"d")
	}
	if h > 0 {
		parts = append(parts, strconv.FormatInt(h, 10)+"h")
	}
	if m > 0 {
		parts = append(parts, strconv.FormatInt(m, 10)+"m")
	}
	if sec > 0 || len(parts) == 0 {
		parts = append(parts, strconv.FormatInt(sec, 10)+"s")
	}
	return strings.Join(parts, " ")
}

// --- item_threshold_search ---

func (d *Deps) itemThresholdSearch(ctx context.Context, req *mcp.CallToolRequest, in map[string]any) (any, error) {
	server, params, err := splitArgs(in)
	if err != nil {
		return nil, err
	}
	c, err := d.Servers.Get(server)
	if err != nil {
		return nil, err
	}
	bounds := map[string]float64{}
	for _, k := range []string{"lastvalue_ge", "lastvalue_gt", "lastvalue_le", "lastvalue_lt"} {
		if v, ok := params[k]; ok {
			f, isNum := v.(float64)
			if !isNum {
				return nil, fmt.Errorf("%s must be a number", k)
			}
			bounds[k] = f
			delete(params, k)
		}
	}
	sortDesc := true
	if v, ok := params["sort_desc"]; ok {
		b, isBool := v.(bool)
		if !isBool {
			return nil, fmt.Errorf("sort_desc must be true or false")
		}
		sortDesc = b
		delete(params, "sort_desc")
	}
	resultLimit := 20
	if v, ok := params["result_limit"]; ok {
		f, isNum := v.(float64)
		if !isNum || f < 1 || f > 500 {
			return nil, fmt.Errorf("result_limit: use 1 to 500")
		}
		resultLimit = int(f)
		delete(params, "result_limit")
	}
	params["output"] = withField(params["output"], "lastvalue")
	if _, ok := params["filter"]; !ok {
		params["filter"] = map[string]any{}
	}
	filter, isMap := params["filter"].(map[string]any)
	if !isMap {
		return nil, fmt.Errorf("filter must be an object")
	}
	if _, ok := filter["value_type"]; !ok {
		filter["value_type"] = []int{0, 3}
	}
	const scanLimit = 10000
	params["limit"] = scanLimit
	var items []map[string]any
	if err := c.Call(ctx, "item.get", params, &items); err != nil {
		return nil, err
	}
	type scored struct {
		item  map[string]any
		value float64
	}
	var matched []scored
	for _, it := range items {
		s, _ := it["lastvalue"].(string)
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			continue
		}
		if b, ok := bounds["lastvalue_ge"]; ok && v < b {
			continue
		}
		if b, ok := bounds["lastvalue_gt"]; ok && v <= b {
			continue
		}
		if b, ok := bounds["lastvalue_le"]; ok && v > b {
			continue
		}
		if b, ok := bounds["lastvalue_lt"]; ok && v >= b {
			continue
		}
		matched = append(matched, scored{it, v})
	}
	slices.SortStableFunc(matched, func(a, b scored) int {
		if sortDesc {
			return cmp.Compare(b.value, a.value)
		}
		return cmp.Compare(a.value, b.value)
	})
	out := make([]map[string]any, 0, min(len(matched), resultLimit))
	for i := 0; i < len(matched) && i < resultLimit; i++ {
		out = append(out, matched[i].item)
	}
	res := map[string]any{"scanned": len(items), "matched": len(matched), "returned": len(out), "items": out}
	if len(items) == scanLimit {
		res["scan_limit_reached"] = true
	}
	return res, nil
}

// withField adds field to an output list; "extend" or no output keeps everything.
func withField(output any, field string) any {
	switch o := output.(type) {
	case nil:
		return "extend"
	case []any:
		for _, f := range o {
			if f == field {
				return o
			}
		}
		return append(o, field)
	}
	return output
}

// --- trends ---

type trendRow struct {
	Clock    string `json:"clock"`
	Num      string `json:"num"`
	ValueAvg string `json:"value_avg"`
}

func trends(ctx context.Context, c *api.Client, itemIDs []string, from int64) ([]struct {
	ItemID string
	trendRow
}, error) {
	var rows []struct {
		ItemID   string `json:"itemid"`
		Clock    string `json:"clock"`
		Num      string `json:"num"`
		ValueAvg string `json:"value_avg"`
	}
	if err := c.Call(ctx, "trend.get", map[string]any{
		"itemids": itemIDs, "time_from": strconv.FormatInt(from, 10),
		"output": []string{"itemid", "clock", "num", "value_avg"},
	}, &rows); err != nil {
		return nil, err
	}
	out := make([]struct {
		ItemID string
		trendRow
	}, len(rows))
	for i, r := range rows {
		out[i].ItemID = r.ItemID
		out[i].trendRow = trendRow{Clock: r.Clock, Num: r.Num, ValueAvg: r.ValueAvg}
	}
	return out, nil
}

// --- anomaly_detect ---

type anomalyIn struct {
	Server      string          `json:"server"`
	HostGroupID json.RawMessage `json:"hostgroupid"`
	ItemKey     string          `json:"item_key"`
	Period      string          `json:"period"`
	Threshold   *float64        `json:"threshold"`
}

func (in anomalyIn) serverName() string { return in.Server }

func oneID(raw json.RawMessage, name string) (string, error) {
	var ids IDList
	if err := json.Unmarshal(raw, &ids); err != nil || len(ids) != 1 || ids[0] == "" {
		return "", fmt.Errorf("%s must be one ID", name)
	}
	return ids[0], nil
}

func (d *Deps) anomalyDetect(ctx context.Context, req *mcp.CallToolRequest, in anomalyIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	groupID, err := oneID(in.HostGroupID, "hostgroupid")
	if err != nil {
		return nil, err
	}
	period := cmp.Or(in.Period, "7d")
	p, err := ParsePeriod(period)
	if err != nil {
		return nil, err
	}
	threshold := 2.0
	if in.Threshold != nil {
		threshold = *in.Threshold
	}
	var items []struct {
		ItemID string    `json:"itemid"`
		Name   string    `json:"name"`
		Hosts  []hostRef `json:"hosts"`
	}
	if err := c.Call(ctx, "item.get", map[string]any{
		"groupids": []string{groupID}, "filter": map[string]any{"key_": []string{in.ItemKey}, "value_type": []int{0, 3}},
		"monitored": true, "output": []string{"itemid", "name"}, "selectHosts": []string{"host"},
	}, &items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("No enabled items matching key %q in host group %s", in.ItemKey, groupID)
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ItemID
	}
	rows, err := trends(ctx, c, ids, d.Now().Add(-p).Unix())
	if err != nil {
		return nil, err
	}
	sum, weight := map[string]float64{}, map[string]float64{}
	for _, r := range rows {
		avg, err1 := strconv.ParseFloat(r.ValueAvg, 64)
		num, err2 := strconv.ParseFloat(r.Num, 64)
		if err1 != nil || err2 != nil || num <= 0 {
			continue
		}
		sum[r.ItemID] += avg * num
		weight[r.ItemID] += num
	}
	type hostAvg struct {
		host, item string
		avg        float64
	}
	var avgs []hostAvg
	for _, it := range items {
		if weight[it.ItemID] == 0 {
			continue
		}
		host := ""
		if len(it.Hosts) > 0 {
			host = it.Hosts[0].Host
		}
		avgs = append(avgs, hostAvg{host, it.Name, sum[it.ItemID] / weight[it.ItemID]})
	}
	if len(avgs) < 2 {
		return nil, fmt.Errorf("Need at least 2 hosts with trend data to detect anomalies (got %d)", len(avgs))
	}
	var mean float64
	for _, a := range avgs {
		mean += a.avg
	}
	mean /= float64(len(avgs))
	var variance float64
	for _, a := range avgs {
		variance += (a.avg - mean) * (a.avg - mean)
	}
	stddev := math.Sqrt(variance / float64(len(avgs)))
	anomalies := []map[string]any{}
	if stddev > 0 {
		for _, a := range avgs {
			z := (a.avg - mean) / stddev
			if math.Abs(z) >= threshold {
				anomalies = append(anomalies, map[string]any{"host": a.host, "item": a.item, "avg_value": round(a.avg),
					"z_score": round(z), "global_mean": round(mean), "global_stddev": round(stddev)})
			}
		}
	}
	slices.SortFunc(anomalies, func(a, b map[string]any) int {
		return cmp.Compare(math.Abs(b["z_score"].(float64)), math.Abs(a["z_score"].(float64)))
	})
	return map[string]any{"anomalies": anomalies, "hosts_analyzed": len(avgs), "global_mean": round(mean),
		"global_stddev": round(stddev), "threshold": threshold, "period": period, "item_key": in.ItemKey}, nil
}

func round(v float64) float64 { return math.Round(v*10000) / 10000 }

// --- capacity_forecast ---

type forecastIn struct {
	Server    string          `json:"server"`
	HostID    json.RawMessage `json:"hostid"`
	ItemKey   string          `json:"item_key"`
	Threshold float64         `json:"threshold"`
	Period    string          `json:"period"`
}

func (in forecastIn) serverName() string { return in.Server }

func (d *Deps) capacityForecast(ctx context.Context, req *mcp.CallToolRequest, in forecastIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	hostID, err := oneID(in.HostID, "hostid")
	if err != nil {
		return nil, err
	}
	period := cmp.Or(in.Period, "30d")
	p, err := ParsePeriod(period)
	if err != nil {
		return nil, err
	}
	var items []struct {
		ItemID    string    `json:"itemid"`
		Name      string    `json:"name"`
		Units     string    `json:"units"`
		LastValue string    `json:"lastvalue"`
		Hosts     []hostRef `json:"hosts"`
	}
	if err := c.Call(ctx, "item.get", map[string]any{
		"hostids": []string{hostID}, "filter": map[string]any{"key_": []string{in.ItemKey}},
		"output": []string{"itemid", "name", "units", "lastvalue"}, "selectHosts": []string{"host"},
	}, &items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("No item with key %q on host %s", in.ItemKey, hostID)
	}
	it := items[0]
	now := d.Now()
	rows, err := trends(ctx, c, []string{it.ItemID}, now.Add(-p).Unix())
	if err != nil {
		return nil, err
	}
	var xs, ys []float64
	for _, r := range rows {
		clock, err1 := strconv.ParseInt(r.Clock, 10, 64)
		v, err2 := strconv.ParseFloat(r.ValueAvg, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		xs = append(xs, float64(clock)/86400)
		ys = append(ys, v)
	}
	if len(xs) < 2 {
		return nil, fmt.Errorf("No trend data available for %q on this host in the last %s", in.ItemKey, period)
	}
	slope, r2 := linearFit(xs, ys)
	current, err := strconv.ParseFloat(it.LastValue, 64)
	if err != nil {
		current = ys[len(ys)-1]
	}
	host := ""
	if len(it.Hosts) > 0 {
		host = it.Hosts[0].Host
	}
	out := map[string]any{
		"host": host, "item_name": it.Name, "units": it.Units, "threshold": in.Threshold, "period": period,
		"current_value": round(current), "daily_change": round(slope), "r_squared": round(r2), "data_points": len(xs),
		"days_until_threshold": nil, "forecast_date": nil,
	}
	if current < in.Threshold && slope > 0 {
		days := (in.Threshold - current) / slope
		out["days_until_threshold"] = math.Round(days*10) / 10
		out["forecast_date"] = now.UTC().Add(time.Duration(days * 24 * float64(time.Hour))).Format("2006-01-02")
	}
	return out, nil
}

// linearFit returns the slope of the least-squares line through (xs, ys) and its R².
func linearFit(xs, ys []float64) (slope, r2 float64) {
	n := float64(len(xs))
	var sx, sy, sxx, sxy, syy float64
	for i := range xs {
		sx += xs[i]
		sy += ys[i]
		sxx += xs[i] * xs[i]
		sxy += xs[i] * ys[i]
		syy += ys[i] * ys[i]
	}
	den := n*sxx - sx*sx
	if den == 0 {
		return 0, 0
	}
	slope = (n*sxy - sx*sy) / den
	vy := n*syy - sy*sy
	if vy == 0 {
		return slope, 1
	}
	r := (n*sxy - sx*sy) / math.Sqrt(den*vy)
	return slope, r * r
}
