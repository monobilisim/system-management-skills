package tools

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
	"github.com/monobilisim/system-management-skills/zabbix/internal/report"
)

// Reports live in memory only, as MCP resources, for reportTTL. Nothing is written to disk and
// nothing is mailed, so report_generate is a read tool in both variants.
const (
	reportTTL     = time.Hour
	reportsKept   = 20
	reportURIBase = "zabbix://reports/"
	maxEvents     = 20000
)

var reportTypes = []string{"availability", "capacity_host", "capacity_network", "backup"}

type reportIn struct {
	Server      string          `json:"server"`
	ReportType  string          `json:"report_type"`
	HostGroupID json.RawMessage `json:"hostgroupid"`
	Period      string          `json:"period"`
	Company     string          `json:"company"`
	Template    string          `json:"template"`
	AsLink      *bool           `json:"as_link"`
	SaveToFile  bool            `json:"save_to_file"`
	EmailTo     string          `json:"email_to"`
}

func (in reportIn) serverName() string { return in.Server }

type storedReport struct {
	data    []byte
	expires time.Time
	created time.Time
}

type reportStore struct {
	mu      sync.Mutex
	reports map[string]storedReport
}

func (st *reportStore) put(data []byte, now time.Time) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	name := hex.EncodeToString(b) + ".pdf"
	st.mu.Lock()
	defer st.mu.Unlock()
	for k, r := range st.reports {
		if now.After(r.expires) {
			delete(st.reports, k)
		}
	}
	for len(st.reports) >= reportsKept {
		oldest := ""
		for k, r := range st.reports {
			if oldest == "" || r.created.Before(st.reports[oldest].created) {
				oldest = k
			}
		}
		delete(st.reports, oldest)
	}
	st.reports[name] = storedReport{data: data, expires: now.Add(reportTTL), created: now}
	return name
}

func (st *reportStore) get(name string, now time.Time) ([]byte, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	r, ok := st.reports[name]
	if !ok || now.After(r.expires) {
		return nil, false
	}
	return r.data, true
}

func (d *Deps) registerReport(s *mcpserver.Server) {
	store := &reportStore{reports: map[string]storedReport{}}
	d.reports = store
	s.MCP.AddResourceTemplate(&mcp.ResourceTemplate{
		Name: "zabbix-report", URITemplate: reportURIBase + "{name}", MIMEType: "application/pdf",
		Description: "PDF reports made by report_generate, kept in memory for an hour.",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		uri := req.Params.URI
		data, ok := store.get(strings.TrimPrefix(uri, reportURIBase), d.Now())
		if !ok || !strings.HasPrefix(uri, reportURIBase) {
			return nil, mcp.ResourceNotFoundError(uri)
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/pdf", Blob: data}}}, nil
	})
	mcpserver.Read(s, &mcp.Tool{
		Name: "report_generate",
		Description: "PDF report of one host group, made on this server and kept in memory for an hour as an MCP resource " +
			"(report_uri). availability: High and Disaster problem time per host; capacity_host: CPU, memory, disk use per host " +
			"from trends; capacity_network: bandwidth per interface from trends; backup: problems of triggers named or tagged backup. " +
			"Changes nothing in Zabbix.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"report_type":  {Type: "string", Enum: []any{"availability", "capacity_host", "capacity_network", "backup"}},
			"hostgroupid":  {Types: []string{"string", "integer"}, Description: "Numeric ID of the host group."},
			"period":       {Type: "string", Description: "Whole days back from now: 7d, 30d, 90d (up to 400d). Default 30d."},
			"company":      {Type: "string", Description: "Company name for the header."},
			"template":     {Type: "string", Description: "Custom report template. Configured: none."},
			"as_link":      {Type: "boolean", Description: "Default true: answer with report_uri. false: the PDF inline, base64; small reports only."},
			"save_to_file": {Type: "boolean", Description: "Not enabled on this server."},
			"email_to":     {Type: "string", Description: "Not enabled on this server."},
		}, "report_type", "hostgroupid"),
	}, serverTarget[reportIn](d, "report_generate"), d.reportGenerate)
}

// reportPeriod reads <n>d (or <n>h) for report_generate.
func reportPeriod(s string) (time.Duration, error) {
	s = cmp.Or(strings.TrimSpace(s), "30d")
	bad := refuse("Invalid period format %q: use whole days such as 7d, 30d or 90d", s)
	if len(s) < 2 {
		return 0, bad
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n <= 0 {
		return 0, bad
	}
	switch s[len(s)-1] {
	case 'd':
		if n > 400 {
			return 0, refuse("Invalid period format %q: at most 400d", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	case 'h':
		if n > 400*24 {
			return 0, refuse("Invalid period format %q: at most 400d", s)
		}
		return time.Duration(n) * time.Hour, nil
	}
	return 0, bad
}

// reportData is what one report type found: a summary, an optional gauge, a table and notes.
type reportData struct {
	title   string
	summary []string
	gauge   *float64 // percent
	cols    []report.Column
	rows    [][]string
	colors  func(row, col int) *report.Color
	notes   []string
}

func (d *Deps) reportGenerate(ctx context.Context, req *mcp.CallToolRequest, in reportIn) (any, error) {
	if !slices.Contains(reportTypes, in.ReportType) {
		return nil, refuse("Invalid report_type %q: use %s", in.ReportType, strings.Join(reportTypes, ", "))
	}
	if in.Template != "" {
		return nil, refuse("Unknown template %q. Configured: none", in.Template)
	}
	if in.SaveToFile {
		return nil, refuse("Saving reports to disk is not enabled on this server: use the report_uri")
	}
	if in.EmailTo != "" {
		return nil, refuse("Emailing reports is not enabled on this server: use the report_uri")
	}
	groupID, err := oneID(in.HostGroupID, "hostgroupid")
	if err == nil {
		_, err = strconv.ParseUint(groupID, 10, 64)
	}
	if err != nil {
		return nil, fmt.Errorf("hostgroupid must be the numeric id of a host group")
	}
	period, err := reportPeriod(in.Period)
	if err != nil {
		return nil, err
	}
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	var groups []struct {
		Name string `json:"name"`
	}
	if err := c.Call(ctx, "hostgroup.get", map[string]any{"groupids": []string{groupID}, "output": []string{"name"}}, &groups); err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("host group %s not found", groupID)
	}
	var hosts []reportHost
	if err := c.Call(ctx, "host.get", map[string]any{
		"groupids": []string{groupID}, "monitored_hosts": true, "output": []string{"hostid", "host", "name"},
	}, &hosts); err != nil {
		return nil, err
	}
	now := d.Now()
	till := now.Unix()
	from := now.Add(-period).Unix()
	loc := c.Location(ctx)

	var data *reportData
	switch in.ReportType {
	case "availability":
		data, err = availabilityReport(ctx, c, groupID, hosts, from, till)
	case "capacity_host":
		data, err = capacityHostReport(ctx, c, groupID, hosts, from, till)
	case "capacity_network":
		data, err = capacityNetworkReport(ctx, c, groupID, hosts, from, till)
	case "backup":
		data, err = backupReport(ctx, c, groupID, from, till, loc)
	}
	if err != nil {
		return nil, err
	}

	periodText := cmp.Or(strings.TrimSpace(in.Period), "30d")
	doc := report.New()
	doc.Footer = fmt.Sprintf("%s, Zabbix '%s', made %s by system-management-skills", data.title, c.Name, localTime(till, loc))
	y := doc.Y
	if in.Company != "" {
		doc.Text(report.Margin, y+10, 10, true, report.Grey, in.Company)
		y += 16
	}
	doc.Text(report.Margin, y+20, 20, true, report.Head, data.title)
	y += 32
	doc.Text(report.Margin, y+11, 11, false, report.Black, fmt.Sprintf("Host group: %s (%d monitored hosts)", groups[0].Name, len(hosts)))
	y += 16
	doc.Text(report.Margin, y+11, 11, false, report.Black, fmt.Sprintf("Period: %s, %s to %s", periodText, localTime(from, loc), localTime(till, loc)))
	doc.Y = y + 26
	if data.gauge != nil {
		g := *data.gauge
		color := report.Green
		switch {
		case g < 99:
			color = report.Red
		case g < 99.9:
			color = report.Amber
		}
		doc.Gauge(report.PageWidth/2, doc.Y+80, 75, g/100, color, fmt.Sprintf("%.3f %%", g))
		doc.Y += 100
	}
	for _, line := range data.summary {
		doc.Paragraph(report.Margin, report.PageWidth-2*report.Margin, 10, report.Black, line)
	}
	doc.Y += 6
	if len(data.rows) == 0 {
		doc.Paragraph(report.Margin, report.PageWidth-2*report.Margin, 10, report.Grey, "Nothing to show for this group and period.")
	} else {
		doc.Table(data.cols, data.rows, data.colors)
	}
	for _, n := range data.notes {
		doc.Paragraph(report.Margin, report.PageWidth-2*report.Margin, 8, report.Grey, n)
	}
	pdf := doc.Bytes()
	name := d.reports.put(pdf, now)
	uri := reportURIBase + name
	answer := map[string]any{
		"report_type":              in.ReportType,
		"hostgroup":                groups[0].Name,
		"period":                   periodText,
		"pages":                    doc.Pages(),
		"size_kb":                  int(math.Ceil(float64(len(pdf)) / 1024)),
		"report_uri":               uri,
		"download_url_unavailable": "This MCP server has no web address for downloads. An MCP client reads report_uri; a person cannot open it in a browser.",
		"note":                     fmt.Sprintf("The report is kept in memory for %d minutes, then report_uri stops working.", int(reportTTL.Minutes())),
	}
	if in.AsLink != nil && !*in.AsLink {
		text, _ := json.Marshal(answer)
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: string(text)},
			&mcp.EmbeddedResource{Resource: &mcp.ResourceContents{URI: uri, MIMEType: "application/pdf", Blob: pdf}},
		}}, nil
	}
	return answer, nil
}

type reportHost struct {
	HostID string `json:"hostid"`
	Host   string `json:"host"`
	Name   string `json:"name"`
}

func hostNames(hosts []reportHost) map[string]string {
	out := map[string]string{}
	for _, h := range hosts {
		out[h.HostID] = cmp.Or(h.Name, h.Host)
	}
	return out
}

func pct(v float64) string { return fmt.Sprintf("%.1f %%", v) }

func severityColor(v float64) *report.Color {
	switch {
	case v >= 90:
		return &report.Red
	case v >= 80:
		return &report.Amber
	}
	return nil
}

// --- availability ---

func availabilityReport(ctx context.Context, c *api.Client, groupID string, hosts []reportHost, from, till int64) (*reportData, error) {
	var events []struct {
		Clock    string `json:"clock"`
		REventID string `json:"r_eventid"`
		Hosts    []struct {
			HostID string `json:"hostid"`
		} `json:"hosts"`
	}
	if err := c.Call(ctx, "event.get", map[string]any{
		"source": 0, "object": 0, "value": 1, "groupids": []string{groupID}, "severities": []int{4, 5},
		"time_from": strconv.FormatInt(from, 10), "time_till": strconv.FormatInt(till, 10),
		"output": []string{"clock", "r_eventid"}, "selectHosts": []string{"hostid"},
		"sortfield": []string{"clock"}, "sortorder": "ASC", "limit": maxEvents + 1,
	}, &events); err != nil {
		return nil, err
	}
	truncated := len(events) > maxEvents
	if truncated {
		events = events[:maxEvents]
	}
	var rids []string
	for _, e := range events {
		if e.REventID != "" && e.REventID != "0" {
			rids = append(rids, e.REventID)
		}
	}
	recovered := map[string]int64{}
	for chunk := range slices.Chunk(rids, 1000) {
		var rs []struct {
			EventID string `json:"eventid"`
			Clock   string `json:"clock"`
		}
		if err := c.Call(ctx, "event.get", map[string]any{"eventids": chunk, "output": []string{"eventid", "clock"}}, &rs); err != nil {
			return nil, err
		}
		for _, r := range rs {
			recovered[r.EventID], _ = strconv.ParseInt(r.Clock, 10, 64)
		}
	}
	intervals := map[string][][2]int64{}
	for _, e := range events {
		start, _ := strconv.ParseInt(e.Clock, 10, 64)
		end, ok := recovered[e.REventID]
		if !ok || end > till {
			end = till
		}
		start = max(start, from)
		if end <= start {
			continue
		}
		for _, h := range e.Hosts {
			intervals[h.HostID] = append(intervals[h.HostID], [2]int64{start, end})
		}
	}
	type row struct {
		name                     string
		avail                    float64
		down, longest, incidents int64
	}
	names := hostNames(hosts)
	span := float64(till - from)
	var rows []row
	total := 0.0
	for _, h := range hosts {
		iv := intervals[h.HostID]
		slices.SortFunc(iv, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
		var merged [][2]int64
		for _, x := range iv {
			if n := len(merged); n > 0 && x[0] <= merged[n-1][1] {
				merged[n-1][1] = max(merged[n-1][1], x[1])
				continue
			}
			merged = append(merged, x)
		}
		r := row{name: names[h.HostID], incidents: int64(len(merged))}
		for _, m := range merged {
			r.down += m[1] - m[0]
			r.longest = max(r.longest, m[1]-m[0])
		}
		r.avail = 100 * (span - float64(r.down)) / span
		total += r.avail
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b row) int { return cmp.Or(cmp.Compare(a.avail, b.avail), strings.Compare(a.name, b.name)) })
	out := &reportData{
		title: "Availability report",
		cols: []report.Column{
			{Title: "Host", Width: 205}, {Title: "Availability", Width: 75, Right: true}, {Title: "Downtime", Width: 80, Right: true},
			{Title: "Incidents", Width: 65, Right: true}, {Title: "Longest outage", Width: 90, Right: true},
		},
		notes: []string{"Method: downtime is the time of High and Disaster problems of each host, overlapping problems counted once. " +
			"Maintenance windows are not left out, and a problem that started before the period is not seen. This is an estimate, not the SLA of Zabbix services."},
	}
	for _, r := range rows {
		out.rows = append(out.rows, []string{r.name, fmt.Sprintf("%.3f %%", r.avail), humanDuration(r.down), strconv.FormatInt(r.incidents, 10), humanDuration(r.longest)})
	}
	out.colors = func(i, j int) *report.Color {
		if j != 1 {
			return nil
		}
		switch a := rows[i].avail; {
		case a < 99:
			return &report.Red
		case a < 99.9:
			return &report.Amber
		}
		return nil
	}
	if len(hosts) > 0 {
		g := total / float64(len(hosts))
		out.gauge = &g
		down := 0
		for _, r := range rows {
			if r.down > 0 {
				down++
			}
		}
		out.summary = append(out.summary, fmt.Sprintf("Mean availability of %d hosts: %.3f %%. %d hosts had High or Disaster problems.", len(hosts), g, down))
	}
	if truncated {
		out.notes = append(out.notes, fmt.Sprintf("Incomplete: more than %d problems in the period; only the first %d were counted. Use a shorter period.", maxEvents, maxEvents))
	}
	return out, nil
}

// --- capacity from trends ---

type trendStat struct {
	avg, max float64
	ok       bool
}

// trendStats reads trends of items and returns per item the weighted mean and the maximum.
func trendStats(ctx context.Context, c *api.Client, itemIDs []string, from, till int64) (map[string]trendStat, error) {
	sum, num, mx := map[string]float64{}, map[string]float64{}, map[string]float64{}
	for chunk := range slices.Chunk(itemIDs, 100) {
		var rows []struct {
			ItemID   string `json:"itemid"`
			Num      string `json:"num"`
			ValueAvg string `json:"value_avg"`
			ValueMax string `json:"value_max"`
		}
		if err := c.Call(ctx, "trend.get", map[string]any{
			"itemids": chunk, "time_from": strconv.FormatInt(from, 10), "time_till": strconv.FormatInt(till, 10),
			"output": []string{"itemid", "num", "value_avg", "value_max"},
		}, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			n, _ := strconv.ParseFloat(r.Num, 64)
			a, errA := strconv.ParseFloat(r.ValueAvg, 64)
			m, errM := strconv.ParseFloat(r.ValueMax, 64)
			if errA != nil || errM != nil || n <= 0 {
				continue
			}
			if _, seen := mx[r.ItemID]; !seen || m > mx[r.ItemID] {
				mx[r.ItemID] = m
			}
			sum[r.ItemID] += a * n
			num[r.ItemID] += n
		}
	}
	out := map[string]trendStat{}
	for id, n := range num {
		out[id] = trendStat{avg: sum[id] / n, max: mx[id], ok: true}
	}
	return out, nil
}

type reportItem struct {
	ItemID string `json:"itemid"`
	HostID string `json:"hostid"`
	Key    string `json:"key_"`
}

func searchItems(ctx context.Context, c *api.Client, groupID string, prefixes []string) ([]reportItem, error) {
	var items []reportItem
	err := c.Call(ctx, "item.get", map[string]any{
		"groupids": []string{groupID}, "monitored": true, "output": []string{"itemid", "hostid", "key_"},
		"search": map[string]any{"key_": prefixes}, "searchByAny": true, "startSearch": true,
		"filter": map[string]any{"value_type": []int{0, 3}},
	}, &items)
	return items, err
}

// keyArg is the first argument of an item key: "/" in vfs.fs.size[/,pused].
func keyArg(key string) string {
	_, rest, ok := strings.Cut(key, "[")
	if !ok {
		return ""
	}
	rest = strings.TrimSuffix(rest, "]")
	first, _, _ := strings.Cut(rest, ",")
	return strings.Trim(first, `"`)
}

func capacityHostReport(ctx context.Context, c *api.Client, groupID string, hosts []reportHost, from, till int64) (*reportData, error) {
	items, err := searchItems(ctx, c, groupID, []string{"system.cpu.util", "vm.memory.util", "vfs.fs.size[", "vfs.fs.dependent.size["})
	if err != nil {
		return nil, err
	}
	kind := map[string]string{}
	var ids []string
	for _, it := range items {
		switch {
		case it.Key == "system.cpu.util" || it.Key == "system.cpu.util[]":
			kind[it.ItemID] = "cpu"
		case it.Key == "vm.memory.utilization" || it.Key == "vm.memory.util" || it.Key == "vm.memory.util[]":
			kind[it.ItemID] = "mem"
		case strings.HasPrefix(it.Key, "vfs.fs") && strings.HasSuffix(it.Key, ",pused]"):
			kind[it.ItemID] = "disk"
		default:
			continue
		}
		ids = append(ids, it.ItemID)
	}
	stats, err := trendStats(ctx, c, ids, from, till)
	if err != nil {
		return nil, err
	}
	type hostRow struct {
		cpu, mem, disk trendStat
		fs             string
	}
	per := map[string]*hostRow{}
	for _, it := range items {
		st, ok := stats[it.ItemID]
		k := kind[it.ItemID]
		if !ok || k == "" {
			continue
		}
		r := per[it.HostID]
		if r == nil {
			r = &hostRow{}
			per[it.HostID] = r
		}
		switch k {
		case "cpu":
			r.cpu = st
		case "mem":
			r.mem = st
		case "disk":
			if !r.disk.ok || st.max > r.disk.max {
				r.disk, r.fs = st, keyArg(it.Key)
			}
		}
	}
	names := hostNames(hosts)
	cell := func(s trendStat) (string, string) {
		if !s.ok {
			return "-", "-"
		}
		return pct(s.avg), pct(s.max)
	}
	out := &reportData{
		title: "Capacity report: hosts",
		cols: []report.Column{
			{Title: "Host", Width: 135}, {Title: "CPU avg", Width: 50, Right: true}, {Title: "CPU max", Width: 50, Right: true},
			{Title: "Mem avg", Width: 50, Right: true}, {Title: "Mem max", Width: 50, Right: true},
			{Title: "Fullest disk", Width: 75}, {Title: "Disk avg", Width: 52, Right: true}, {Title: "Disk max", Width: 53, Right: true},
		},
		notes: []string{"From hourly trends: avg is the mean over the period, max the highest hourly maximum. Items: system.cpu.util, " +
			"vm.memory.utilization or vm.memory.util, and vfs.fs.size or vfs.fs.dependent.size with pused (the disk with the highest maximum). " +
			"Red: 90 % or more, amber: 80 % or more. A dash: no such item or no trends in the period."},
	}
	type sortable struct {
		name string
		row  []string
		vals []float64
	}
	var list []sortable
	without := 0
	for _, h := range hosts {
		r := per[h.HostID]
		if r == nil {
			without++
			continue
		}
		ca, cm := cell(r.cpu)
		ma, mm := cell(r.mem)
		da, dm := cell(r.disk)
		list = append(list, sortable{
			name: names[h.HostID],
			row:  []string{names[h.HostID], ca, cm, ma, mm, cmp.Or(r.fs, "-"), da, dm},
			vals: []float64{0, r.cpu.avg, r.cpu.max, r.mem.avg, r.mem.max, 0, r.disk.avg, r.disk.max},
		})
	}
	slices.SortFunc(list, func(a, b sortable) int {
		return cmp.Or(cmp.Compare(max(b.vals[2], b.vals[4], b.vals[7]), max(a.vals[2], a.vals[4], a.vals[7])), strings.Compare(a.name, b.name))
	})
	for _, s := range list {
		out.rows = append(out.rows, s.row)
	}
	out.colors = func(i, j int) *report.Color {
		if j == 0 || j == 5 || list[i].row[j] == "-" {
			return nil
		}
		return severityColor(list[i].vals[j])
	}
	out.summary = append(out.summary, fmt.Sprintf("%d hosts with CPU, memory or disk trends; %d without. Sorted by the highest maximum.", len(list), without))
	return out, nil
}

func bps(v float64) string {
	switch {
	case v >= 1e9:
		return fmt.Sprintf("%.2f Gbps", v/1e9)
	case v >= 1e6:
		return fmt.Sprintf("%.2f Mbps", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1f kbps", v/1e3)
	}
	return fmt.Sprintf("%.0f bps", v)
}

func capacityNetworkReport(ctx context.Context, c *api.Client, groupID string, hosts []reportHost, from, till int64) (*reportData, error) {
	items, err := searchItems(ctx, c, groupID, []string{"net.if.in[", "net.if.out["})
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ItemID
	}
	stats, err := trendStats(ctx, c, ids, from, till)
	if err != nil {
		return nil, err
	}
	type ifRow struct {
		host, iface string
		in, out     trendStat
	}
	per := map[string]*ifRow{}
	names := hostNames(hosts)
	for _, it := range items {
		st, ok := stats[it.ItemID]
		if !ok {
			continue
		}
		iface := keyArg(it.Key)
		k := it.HostID + "\x00" + iface
		r := per[k]
		if r == nil {
			r = &ifRow{host: names[it.HostID], iface: iface}
			per[k] = r
		}
		if strings.HasPrefix(it.Key, "net.if.in[") {
			r.in = st
		} else {
			r.out = st
		}
	}
	list := make([]*ifRow, 0, len(per))
	for _, r := range per {
		list = append(list, r)
	}
	slices.SortFunc(list, func(a, b *ifRow) int {
		return cmp.Or(cmp.Compare(max(b.in.max, b.out.max), max(a.in.max, a.out.max)), strings.Compare(a.host, b.host), strings.Compare(a.iface, b.iface))
	})
	show := func(s trendStat, avg bool) string {
		switch {
		case !s.ok:
			return "-"
		case avg:
			return bps(s.avg)
		}
		return bps(s.max)
	}
	out := &reportData{
		title: "Capacity report: network",
		cols: []report.Column{
			{Title: "Host", Width: 135}, {Title: "Interface", Width: 100}, {Title: "In avg", Width: 70, Right: true},
			{Title: "In max", Width: 70, Right: true}, {Title: "Out avg", Width: 70, Right: true}, {Title: "Out max", Width: 70, Right: true},
		},
		notes: []string{"From hourly trends of net.if.in and net.if.out items (bits per second as Zabbix stores them): avg is the mean over the period, " +
			"max the highest hourly maximum. Sorted by the highest maximum. Interface speed is not known here, so no percentage is given."},
	}
	for _, r := range list {
		out.rows = append(out.rows, []string{r.host, r.iface, show(r.in, true), show(r.in, false), show(r.out, true), show(r.out, false)})
	}
	out.summary = append(out.summary, fmt.Sprintf("%d interfaces with traffic trends.", len(list)))
	return out, nil
}

// --- backup ---

type backupTrigger struct {
	TriggerID   string `json:"triggerid"`
	Description string `json:"description"`
	Value       string `json:"value"`
	LastChange  string `json:"lastchange"`
	Hosts       []struct {
		Host string `json:"host"`
		Name string `json:"name"`
	} `json:"hosts"`
}

func backupReport(ctx context.Context, c *api.Client, groupID string, from, till int64, loc *time.Location) (*reportData, error) {
	base := map[string]any{
		"groupids": []string{groupID}, "monitored": true, "expandDescription": true,
		"output": []string{"triggerid", "description", "value", "lastchange"}, "selectHosts": []string{"host", "name"},
	}
	byName := map[string]any{"search": map[string]any{"description": "backup"}}
	byTag := map[string]any{"tags": []map[string]any{{"tag": "backup", "value": "", "operator": 0}}}
	found := map[string]backupTrigger{}
	for _, extra := range []map[string]any{byName, byTag} {
		params := map[string]any{}
		for k, v := range base {
			params[k] = v
		}
		for k, v := range extra {
			params[k] = v
		}
		var ts []backupTrigger
		if err := c.Call(ctx, "trigger.get", params, &ts); err != nil {
			return nil, err
		}
		for _, t := range ts {
			found[t.TriggerID] = t
		}
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	problems := map[string]int{}
	if len(ids) > 0 {
		var events []struct {
			ObjectID string `json:"objectid"`
		}
		if err := c.Call(ctx, "event.get", map[string]any{
			"source": 0, "object": 0, "value": 1, "objectids": ids,
			"time_from": strconv.FormatInt(from, 10), "time_till": strconv.FormatInt(till, 10),
			"output": []string{"objectid"}, "limit": maxEvents,
		}, &events); err != nil {
			return nil, err
		}
		for _, e := range events {
			problems[e.ObjectID]++
		}
	}
	list := make([]backupTrigger, 0, len(found))
	for _, t := range found {
		list = append(list, t)
	}
	host := func(t backupTrigger) string {
		if len(t.Hosts) == 0 {
			return ""
		}
		return cmp.Or(t.Hosts[0].Name, t.Hosts[0].Host)
	}
	slices.SortFunc(list, func(a, b backupTrigger) int {
		return cmp.Or(cmp.Compare(b.Value, a.Value), cmp.Compare(problems[b.TriggerID], problems[a.TriggerID]), strings.Compare(host(a), host(b)))
	})
	out := &reportData{
		title: "Backup report",
		cols: []report.Column{
			{Title: "Host", Width: 120}, {Title: "Check (trigger)", Width: 195}, {Title: "Problems", Width: 55, Right: true},
			{Title: "Now", Width: 55}, {Title: "Last change", Width: 90},
		},
		notes: []string{"Backup checks are the triggers of the group whose name holds \"backup\" or that carry a tag named backup. " +
			"Problems: how often each went into problem in the period. A host without such a trigger is not in this report."},
	}
	failing, now := 0, 0
	for _, t := range list {
		state := "OK"
		if t.Value == "1" {
			state = "PROBLEM"
			now++
		}
		if problems[t.TriggerID] > 0 {
			failing++
		}
		lc, _ := strconv.ParseInt(t.LastChange, 10, 64)
		last := "-"
		if lc > 0 {
			last = localTime(lc, loc)
		}
		out.rows = append(out.rows, []string{host(t), t.Description, strconv.Itoa(problems[t.TriggerID]), state, last})
	}
	out.colors = func(i, j int) *report.Color {
		switch {
		case j == 3 && list[i].Value == "1":
			return &report.Red
		case j == 2 && problems[list[i].TriggerID] > 0:
			return &report.Amber
		}
		return nil
	}
	out.summary = append(out.summary, fmt.Sprintf("%d backup checks: %d had problems in the period, %d are in problem now.", len(list), failing, now))
	return out, nil
}
