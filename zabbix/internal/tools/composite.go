package tools

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
)

// severityLabels by Zabbix severity number.
var severityLabels = []string{"not_classified", "information", "warning", "average", "high", "disaster"}

// operatorSeverities: Warning and above, what an operator acts on.
var operatorSeverities = []int{2, 3, 4, 5}

// IDList is a list of Zabbix IDs written as strings or numbers.
type IDList []string

// UnmarshalJSON accepts ["1", 2] and a single "1" or 2.
func (l *IDList) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		raw = []json.RawMessage{b}
	}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		var s string
		if err := json.Unmarshal(r, &s); err == nil {
			out = append(out, s)
			continue
		}
		var n json.Number
		if err := json.Unmarshal(r, &n); err != nil {
			return fmt.Errorf("IDs must be strings or numbers")
		}
		out = append(out, n.String())
	}
	*l = out
	return nil
}

func idsSchema(desc string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Types: []string{"string", "integer"}}, Description: desc}
}

func (d *Deps) schema(props map[string]*jsonschema.Schema, required ...string) *jsonschema.Schema {
	all := map[string]*jsonschema.Schema{"server": d.serverProp()}
	for k, v := range props {
		all[k] = v
	}
	return &jsonschema.Schema{Type: "object", Properties: all, Required: required}
}

func serverTarget[T interface{ serverName() string }](d *Deps, tool string) func(T) string {
	return func(in T) string {
		if c, err := d.Servers.Get(in.serverName()); err == nil {
			return c.Name + " " + tool
		}
		return tool
	}
}

func (d *Deps) registerComposite(s *mcpserver.Server) {
	mcpserver.Read(s, &mcp.Tool{
		Name: "health_check",
		Description: "Checks every configured Zabbix server: reachable, token accepted, release, time zone. " +
			"Under zabbix_servers it answers server_1, server_2... in the order of the names in the server parameter. " +
			"A failing server has status error and a reason: dns, refused, network, timeout, tls, http, not_zabbix, auth, token_expired or api.",
		InputSchema: &jsonschema.Schema{Type: "object"},
	}, nil, d.healthCheck)

	mcpserver.Read(s, &mcp.Tool{
		Name: "infrastructure_summary_get",
		Description: "Totals of one Zabbix server: host_count, enabled_host_count, item_count, trigger_count, template_count " +
			"(item and trigger counts include templates), active_problem_count, active_problem_count_by_severity (all six severities) " +
			"and top_hosts_by_problem_count. Problems on disabled triggers or hosts are not counted.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{"top_n": {Type: "integer", Description: "Hosts in top_hosts_by_problem_count. Default 10."}}),
	}, serverTarget[summaryIn](d, "infrastructure_summary_get"), d.infrastructureSummary)

	mcpserver.Read(s, &mcp.Tool{
		Name: "hostgroup_overview_get",
		Description: "Overview of one host group by its exact name: host_count, enabled_host_count, hosts_with_problems_count, " +
			"active_problem_count, active_problem_count_by_severity (Warning and above) and top_hosts_by_problem_count. " +
			`A name that is not exact is refused with "No host group matched".`,
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"group": {Type: "string", Description: "Exact host group name."},
			"top_n": {Type: "integer", Description: "Hosts in top_hosts_by_problem_count. Default 10."},
		}, "group"),
	}, serverTarget[groupIn](d, "hostgroup_overview_get"), d.hostgroupOverview)

	mcpserver.Read(s, &mcp.Tool{
		Name: "problem_active_get",
		Description: "Open problems an operator acts on: trigger and host enabled, Warning and above unless severities says otherwise. " +
			"Rows: eventid, triggerid, host, name, severity (0-5), severity_label, time (ISO 8601 with zone), acknowledged, suppressed; newest first. " +
			"count is the number of rows, filtered_out the number dropped because their trigger or host is disabled.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"limit":      {Type: "integer", Description: "Most rows. Default 50, at most 1000."},
			"severities": {Type: "array", Items: &jsonschema.Schema{Type: "integer"}, Description: "Severities 0-5. Default [2, 3, 4, 5]."},
			"groupids":   idsSchema("Only these host groups."),
			"hostids":    idsSchema("Only these hosts."),
			"sortorder":  {Type: "string", Enum: []any{"ASC", "DESC"}, Description: "DESC (default) newest first, ASC oldest first."},
		}),
	}, serverTarget[problemsIn](d, "problem_active_get"), d.problemActive)

	mcpserver.Read(s, &mcp.Tool{
		Name: "host_status_get",
		Description: "One host at a glance: host (hostid, host, name, status enabled or disabled, description, inventory), interfaces " +
			"(ip, dns, port, type), active_problems (Warning and above, at most 25) and last_values (eight items). host matches the " +
			`technical name, exact first, then as a fragment (the first match is taken). "No host matched the query" when none fits.`,
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"host":    {Type: "string", Description: "Technical host name, or a fragment of it."},
			"host_id": {Types: []string{"string", "integer"}, Description: "Host ID, instead of host."},
		}),
	}, serverTarget[hostIn](d, "host_status_get"), d.hostStatus)

	mcpserver.Read(s, &mcp.Tool{
		Name: "item_history_summary_get",
		Description: "Latest values of one item with statistics: item, stats (samples, min, max, avg, first_value, last_value) and history " +
			"(newest first, with clock_local). The item is itemid, or host and key (both exact). Statistics cover the returned values " +
			"only (at most limit, 100 by default).",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"itemid": {Types: []string{"string", "integer"}, Description: "Item ID."},
			"host":   {Type: "string", Description: "Exact technical host name, with key."},
			"key":    {Type: "string", Description: "Exact item key, with host."},
			"period": {Type: "string", Description: "How far back: 30m, 1h (default), 24h, 7d."},
			"limit":  {Type: "integer", Description: "Most values. Default 100, at most 1000."},
		}),
	}, serverTarget[historyIn](d, "item_history_summary_get"), d.itemHistorySummary)
}

// --- health_check ---

type serverHealth struct {
	Name             string   `json:"name"`
	Status           string   `json:"status"`
	ZabbixVersion    string   `json:"zabbix_version,omitempty"`
	Timezone         string   `json:"timezone,omitempty"`
	NowLocal         string   `json:"now_local,omitempty"`
	Reason           string   `json:"reason,omitempty"`
	Detail           string   `json:"detail,omitempty"`
	UnavailableTools []string `json:"unavailable_tools,omitempty"`
	DeprecatedTools  []string `json:"deprecated_tools"`
}

// minVersions lists tools that need a newer Zabbix release.
var minVersions = []struct {
	tool         string
	major, minor int
}{
	{"configuration_importcompare", 6, 0},
	{"sla_get", 6, 0},
	{"sla_getsli", 6, 0},
	{"templategroup_get", 6, 2},
	{"connector_get", 6, 4},
	{"mfa_get", 7, 0},
	{"proxygroup_get", 7, 0},
}

func (d *Deps) healthCheck(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (any, error) {
	clients := d.Servers.All()
	if len(clients) == 0 {
		return nil, api.ErrNotConfigured
	}
	results := make([]serverHealth, len(clients))
	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Go(func() { results[i] = d.checkOne(ctx, c) })
	}
	wg.Wait()
	servers := map[string]serverHealth{}
	for i, r := range results {
		servers["server_"+strconv.Itoa(i+1)] = r
	}
	return map[string]any{
		"server":         mcpserver.ImplementationName("zabbix"),
		"variant":        mcpserver.Variant,
		"version":        mcpserver.Version,
		"write_tools":    mcpserver.Variant == mcpserver.VariantFull,
		"zabbix_servers": servers,
	}, nil
}

func (d *Deps) checkOne(ctx context.Context, c *api.Client) serverHealth {
	h := serverHealth{Name: c.Name, Status: "error", DeprecatedTools: []string{}}
	version, err := c.Version(ctx)
	if err != nil {
		h.Reason, h.Detail = classify(err), err.Error()
		return h
	}
	h.ZabbixVersion = version
	if err := c.Call(ctx, "hostgroup.get", map[string]any{"countOutput": true}, nil); err != nil {
		h.Reason, h.Detail = classify(err), err.Error()
		return h
	}
	loc := c.Location(ctx)
	h.Status = "ok"
	h.Timezone = loc.String()
	h.NowLocal = d.Now().In(loc).Format(time.RFC3339)
	for _, m := range minVersions {
		if !api.AtLeast(version, m.major, m.minor) {
			h.UnavailableTools = append(h.UnavailableTools, m.tool)
		}
	}
	return h
}

// classify names why a Zabbix server could not be used.
func classify(err error) string {
	var apiErr *api.Error
	var dnsErr *net.DNSError
	var unknownCA x509.UnknownAuthorityError
	var hostnameErr x509.HostnameError
	var invalidCert x509.CertificateInvalidError
	var verifyErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	var httpErr *api.HTTPError
	var notZabbix *api.NotZabbixError
	var netErr net.Error
	switch {
	case errors.As(err, &apiErr):
		msg := strings.ToLower(apiErr.Message + " " + apiErr.Data)
		switch {
		case strings.Contains(msg, "expired"):
			return "token_expired"
		case strings.Contains(msg, "not authori"), strings.Contains(msg, "session terminated"), strings.Contains(msg, "re-login"):
			return "auth"
		}
		return "api"
	case errors.As(err, &dnsErr):
		return "dns"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	case errors.As(err, &unknownCA), errors.As(err, &hostnameErr), errors.As(err, &invalidCert),
		errors.As(err, &verifyErr), errors.As(err, &recordErr):
		return "tls"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &httpErr):
		return "http"
	case errors.As(err, &notZabbix):
		return "not_zabbix"
	}
	return "network"
}

// --- problems ---

type rawProblem struct {
	EventID      string `json:"eventid"`
	ObjectID     string `json:"objectid"`
	Severity     string `json:"severity"`
	Name         string `json:"name"`
	Clock        string `json:"clock"`
	Acknowledged string `json:"acknowledged"`
	Suppressed   string `json:"suppressed"`
}

type activeProblem struct {
	rawProblem
	hosts []hostRef
}

type hostRef struct {
	HostID string `json:"hostid"`
	Host   string `json:"host"`
}

// activeProblems reads problems and keeps those whose trigger is enabled on a monitored host.
func activeProblems(ctx context.Context, c *api.Client, params map[string]any) ([]activeProblem, int, error) {
	p := map[string]any{
		"output": []string{"eventid", "objectid", "severity", "name", "clock", "acknowledged", "suppressed"},
		"source": 0, "object": 0,
		"sortfield": []string{"eventid"}, "sortorder": "DESC",
	}
	for k, v := range params {
		p[k] = v
	}
	var problems []rawProblem
	if err := c.Call(ctx, "problem.get", p, &problems); err != nil {
		return nil, 0, err
	}
	if len(problems) == 0 {
		return nil, 0, nil
	}
	ids := make([]string, 0, len(problems))
	for _, pr := range problems {
		ids = append(ids, pr.ObjectID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	var triggers []struct {
		TriggerID string    `json:"triggerid"`
		Hosts     []hostRef `json:"hosts"`
	}
	if err := c.Call(ctx, "trigger.get", map[string]any{
		"triggerids": ids, "output": []string{"triggerid"}, "selectHosts": []string{"hostid", "host"}, "monitored": true,
	}, &triggers); err != nil {
		return nil, 0, err
	}
	hostsOf := make(map[string][]hostRef, len(triggers))
	for _, t := range triggers {
		hostsOf[t.TriggerID] = t.Hosts
	}
	out := make([]activeProblem, 0, len(problems))
	for _, pr := range problems {
		hosts, ok := hostsOf[pr.ObjectID]
		if !ok {
			continue
		}
		out = append(out, activeProblem{rawProblem: pr, hosts: hosts})
	}
	return out, len(problems) - len(out), nil
}

func severityCounts(problems []activeProblem, severities []int) map[string]int {
	counts := map[string]int{}
	for _, s := range severities {
		counts[severityLabels[s]] = 0
	}
	for _, p := range problems {
		if s, err := strconv.Atoi(p.Severity); err == nil && s >= 0 && s < len(severityLabels) {
			if _, tracked := counts[severityLabels[s]]; tracked {
				counts[severityLabels[s]]++
			}
		}
	}
	return counts
}

type hostCount struct {
	Host               string `json:"host"`
	ActiveProblemCount int    `json:"active_problem_count"`
}

func topHosts(problems []activeProblem, n int) ([]hostCount, int) {
	per := map[string]int{}
	for _, p := range problems {
		for _, h := range p.hosts {
			per[h.Host]++
		}
	}
	out := make([]hostCount, 0, len(per))
	for host, count := range per {
		out = append(out, hostCount{Host: host, ActiveProblemCount: count})
	}
	slices.SortFunc(out, func(a, b hostCount) int {
		return cmp.Or(cmp.Compare(b.ActiveProblemCount, a.ActiveProblemCount), cmp.Compare(a.Host, b.Host))
	})
	hostsWithProblems := len(out)
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out, hostsWithProblems
}

func count(ctx context.Context, c *api.Client, method string, params map[string]any) (int, error) {
	p := map[string]any{"countOutput": true}
	for k, v := range params {
		p[k] = v
	}
	var s string
	if err := c.Call(ctx, method, p, &s); err != nil {
		return 0, err
	}
	return strconv.Atoi(s)
}

type summaryIn struct {
	Server string `json:"server"`
	TopN   int    `json:"top_n"`
}

func (in summaryIn) serverName() string { return in.Server }

func (d *Deps) infrastructureSummary(ctx context.Context, req *mcp.CallToolRequest, in summaryIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for key, q := range map[string]struct {
		method string
		params map[string]any
	}{
		"host_count":         {"host.get", nil},
		"enabled_host_count": {"host.get", map[string]any{"filter": map[string]any{"status": 0}}},
		"item_count":         {"item.get", nil},
		"trigger_count":      {"trigger.get", nil},
		"template_count":     {"template.get", nil},
	} {
		n, err := count(ctx, c, q.method, q.params)
		if err != nil {
			return nil, err
		}
		out[key] = n
	}
	problems, _, err := activeProblems(ctx, c, nil)
	if err != nil {
		return nil, err
	}
	top, _ := topHosts(problems, cmp.Or(in.TopN, 10))
	out["active_problem_count"] = len(problems)
	out["active_problem_count_by_severity"] = severityCounts(problems, []int{0, 1, 2, 3, 4, 5})
	out["top_hosts_by_problem_count"] = top
	return out, nil
}

type groupIn struct {
	Server string `json:"server"`
	Group  string `json:"group"`
	TopN   int    `json:"top_n"`
}

func (in groupIn) serverName() string { return in.Server }

func (d *Deps) hostgroupOverview(ctx context.Context, req *mcp.CallToolRequest, in groupIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	var groups []struct {
		GroupID string `json:"groupid"`
		Name    string `json:"name"`
	}
	if err := c.Call(ctx, "hostgroup.get", map[string]any{"filter": map[string]any{"name": []string{in.Group}}, "output": []string{"groupid", "name"}}, &groups); err != nil {
		return nil, err
	}
	if len(groups) == 0 {
		return nil, fmt.Errorf("No host group matched %q. Look it up with hostgroup_get and search: {\"name\": \"<fragment>\"}, then repeat with the exact name", in.Group)
	}
	g := groups[0]
	ids := []string{g.GroupID}
	hosts, err := count(ctx, c, "host.get", map[string]any{"groupids": ids})
	if err != nil {
		return nil, err
	}
	enabled, err := count(ctx, c, "host.get", map[string]any{"groupids": ids, "filter": map[string]any{"status": 0}})
	if err != nil {
		return nil, err
	}
	problems, _, err := activeProblems(ctx, c, map[string]any{"groupids": ids, "severities": operatorSeverities})
	if err != nil {
		return nil, err
	}
	top, withProblems := topHosts(problems, cmp.Or(in.TopN, 10))
	return map[string]any{
		"group":                            map[string]string{"groupid": g.GroupID, "name": g.Name},
		"host_count":                       hosts,
		"enabled_host_count":               enabled,
		"hosts_with_problems_count":        withProblems,
		"active_problem_count":             len(problems),
		"active_problem_count_by_severity": severityCounts(problems, operatorSeverities),
		"top_hosts_by_problem_count":       top,
	}, nil
}

type problemsIn struct {
	Server     string `json:"server"`
	Limit      int    `json:"limit"`
	Severities []int  `json:"severities"`
	GroupIDs   IDList `json:"groupids"`
	HostIDs    IDList `json:"hostids"`
	SortOrder  string `json:"sortorder"`
}

func (in problemsIn) serverName() string { return in.Server }

type problemRow struct {
	EventID       string `json:"eventid"`
	TriggerID     string `json:"triggerid"`
	Host          string `json:"host"`
	Name          string `json:"name"`
	Severity      int    `json:"severity"`
	SeverityLabel string `json:"severity_label"`
	Time          string `json:"time"`
	Acknowledged  int    `json:"acknowledged"`
	Suppressed    int    `json:"suppressed"`
}

func toRows(problems []activeProblem, loc *time.Location) []problemRow {
	rows := make([]problemRow, 0, len(problems))
	for _, p := range problems {
		sev, _ := strconv.Atoi(p.Severity)
		clock, _ := strconv.ParseInt(p.Clock, 10, 64)
		ack, _ := strconv.Atoi(p.Acknowledged)
		sup, _ := strconv.Atoi(p.Suppressed)
		hosts := make([]string, len(p.hosts))
		for i, h := range p.hosts {
			hosts[i] = h.Host
		}
		label := ""
		if sev >= 0 && sev < len(severityLabels) {
			label = severityLabels[sev]
		}
		rows = append(rows, problemRow{
			EventID: p.EventID, TriggerID: p.ObjectID, Host: strings.Join(hosts, ", "), Name: p.Name,
			Severity: sev, SeverityLabel: label, Time: localTime(clock, loc), Acknowledged: ack, Suppressed: sup,
		})
	}
	return rows
}

func (d *Deps) problemActive(ctx context.Context, req *mcp.CallToolRequest, in problemsIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(in.Limit, 50)
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("limit %d: use 1 to 1000", in.Limit)
	}
	severities := in.Severities
	if len(severities) == 0 {
		severities = operatorSeverities
	}
	for _, s := range severities {
		if s < 0 || s > 5 {
			return nil, fmt.Errorf("severity %d: use 0 to 5", s)
		}
	}
	order := cmp.Or(strings.ToUpper(in.SortOrder), "DESC")
	if order != "ASC" && order != "DESC" {
		return nil, fmt.Errorf("sortorder %q: use ASC or DESC", in.SortOrder)
	}
	params := map[string]any{"severities": severities, "limit": limit, "sortorder": order}
	if len(in.GroupIDs) > 0 {
		params["groupids"] = []string(in.GroupIDs)
	}
	if len(in.HostIDs) > 0 {
		params["hostids"] = []string(in.HostIDs)
	}
	problems, filtered, err := activeProblems(ctx, c, params)
	if err != nil {
		return nil, err
	}
	rows := toRows(problems, c.Location(ctx))
	return map[string]any{"count": len(rows), "filtered_out": filtered, "problems": rows}, nil
}

// --- host_status_get ---

type hostIn struct {
	Server string          `json:"server"`
	Host   string          `json:"host"`
	HostID json.RawMessage `json:"host_id"`
}

func (in hostIn) serverName() string { return in.Server }

func (d *Deps) hostStatus(ctx context.Context, req *mcp.CallToolRequest, in hostIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	base := map[string]any{
		"output":           []string{"hostid", "host", "name", "status", "description"},
		"selectInventory":  "extend",
		"selectInterfaces": []string{"ip", "dns", "port", "type"},
		"limit":            1,
	}
	type hostRow struct {
		HostID      string              `json:"hostid"`
		Host        string              `json:"host"`
		Name        string              `json:"name"`
		Status      string              `json:"status"`
		Description string              `json:"description"`
		Inventory   json.RawMessage     `json:"inventory"`
		Interfaces  []map[string]string `json:"interfaces"`
	}
	var found []hostRow
	lookup := func(extra map[string]any) error {
		p := map[string]any{}
		for k, v := range base {
			p[k] = v
		}
		for k, v := range extra {
			p[k] = v
		}
		return c.Call(ctx, "host.get", p, &found)
	}
	switch {
	case len(in.HostID) > 0:
		var ids IDList
		if err := json.Unmarshal(in.HostID, &ids); err != nil || len(ids) != 1 {
			return nil, fmt.Errorf("host_id must be one ID")
		}
		err = lookup(map[string]any{"hostids": ids})
	case in.Host != "":
		err = lookup(map[string]any{"filter": map[string]any{"host": []string{in.Host}}})
		if err == nil && len(found) == 0 {
			err = lookup(map[string]any{"search": map[string]any{"host": in.Host}, "sortfield": "host"})
		}
	default:
		return nil, fmt.Errorf("give host or host_id")
	}
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("No host matched the query. Look the host up by its visible name with host_get (search: {\"name\": \"<fragment>\"}) and repeat with host_id")
	}
	h := found[0]
	status := "enabled"
	if h.Status == "1" {
		status = "disabled"
	}
	inventory := map[string]any{}
	var inv map[string]any
	if json.Unmarshal(h.Inventory, &inv) == nil {
		for k, v := range inv {
			if s, ok := v.(string); ok && s == "" {
				continue
			}
			inventory[k] = v
		}
	}
	loc := c.Location(ctx)
	rows := []problemRow{}
	if status == "enabled" {
		problems, _, err := activeProblems(ctx, c, map[string]any{"hostids": []string{h.HostID}, "severities": operatorSeverities, "limit": 25})
		if err != nil {
			return nil, err
		}
		rows = toRows(problems, loc)
	}
	var items []struct {
		ItemID    string `json:"itemid"`
		Name      string `json:"name"`
		Key       string `json:"key_"`
		LastValue string `json:"lastvalue"`
		Units     string `json:"units"`
		LastClock string `json:"lastclock"`
	}
	if err := c.Call(ctx, "item.get", map[string]any{
		"hostids": []string{h.HostID}, "output": []string{"itemid", "name", "key_", "lastvalue", "units", "lastclock"},
		"monitored": true, "sortfield": "name", "limit": 100,
	}, &items); err != nil {
		return nil, err
	}
	last := []map[string]any{}
	for _, it := range items {
		if it.LastClock == "" || it.LastClock == "0" {
			continue
		}
		clock, _ := strconv.ParseInt(it.LastClock, 10, 64)
		last = append(last, map[string]any{"itemid": it.ItemID, "name": it.Name, "key_": it.Key, "lastvalue": it.LastValue,
			"units": it.Units, "lastclock_local": localTime(clock, loc)})
		if len(last) == 8 {
			break
		}
	}
	return map[string]any{
		"host": map[string]any{"hostid": h.HostID, "host": h.Host, "name": h.Name, "status": status,
			"description": h.Description, "inventory": inventory},
		"interfaces":      h.Interfaces,
		"active_problems": rows,
		"last_values":     last,
	}, nil
}

// --- item_history_summary_get ---

type historyIn struct {
	Server string          `json:"server"`
	ItemID json.RawMessage `json:"itemid"`
	Host   string          `json:"host"`
	Key    string          `json:"key"`
	Period string          `json:"period"`
	Limit  int             `json:"limit"`
}

func (in historyIn) serverName() string { return in.Server }

func (d *Deps) itemHistorySummary(ctx context.Context, req *mcp.CallToolRequest, in historyIn) (any, error) {
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	period, err := ParsePeriod(cmp.Or(in.Period, "1h"))
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(in.Limit, 100)
	if limit < 1 || limit > 1000 {
		return nil, fmt.Errorf("limit %d: use 1 to 1000", in.Limit)
	}
	params := map[string]any{
		"output":      []string{"itemid", "name", "key_", "value_type", "units", "lastvalue", "lastclock"},
		"selectHosts": []string{"host"},
	}
	switch {
	case len(in.ItemID) > 0:
		var ids IDList
		if err := json.Unmarshal(in.ItemID, &ids); err != nil || len(ids) != 1 {
			return nil, fmt.Errorf("itemid must be one ID")
		}
		params["itemids"] = ids
	case in.Host != "" && in.Key != "":
		params["host"] = in.Host
		params["filter"] = map[string]any{"key_": []string{in.Key}}
	default:
		return nil, fmt.Errorf("give itemid, or host and key")
	}
	var items []struct {
		ItemID    string    `json:"itemid"`
		Name      string    `json:"name"`
		Key       string    `json:"key_"`
		ValueType string    `json:"value_type"`
		Units     string    `json:"units"`
		LastValue string    `json:"lastvalue"`
		LastClock string    `json:"lastclock"`
		Hosts     []hostRef `json:"hosts"`
	}
	if err := c.Call(ctx, "item.get", params, &items); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("no item matched: check itemid, or the exact host and key with item_get")
	}
	it := items[0]
	loc := c.Location(ctx)
	now := d.Now()
	var history []struct {
		Clock string `json:"clock"`
		Value string `json:"value"`
	}
	if it.ValueType != "5" {
		if err := c.Call(ctx, "history.get", map[string]any{
			"history": it.ValueType, "itemids": []string{it.ItemID}, "time_from": strconv.FormatInt(now.Add(-period).Unix(), 10),
			"sortfield": "clock", "sortorder": "DESC", "limit": limit,
		}, &history); err != nil {
			return nil, err
		}
	}
	rows := make([]map[string]any, len(history))
	numeric := it.ValueType == "0" || it.ValueType == "3"
	stats := map[string]any{"samples": len(history)}
	var minV, maxV, sum float64
	for i, h := range history {
		clock, _ := strconv.ParseInt(h.Clock, 10, 64)
		rows[i] = map[string]any{"clock": clock, "clock_local": localTime(clock, loc), "value": h.Value}
		if numeric {
			v, err := strconv.ParseFloat(h.Value, 64)
			if err != nil {
				continue
			}
			if i == 0 || v < minV {
				minV = v
			}
			if i == 0 || v > maxV {
				maxV = v
			}
			sum += v
		}
	}
	if len(history) > 0 {
		stats["last_value"] = history[0].Value
		stats["first_value"] = history[len(history)-1].Value
		if numeric {
			stats["min"], stats["max"], stats["avg"] = minV, maxV, sum/float64(len(history))
		}
	}
	host := ""
	if len(it.Hosts) > 0 {
		host = it.Hosts[0].Host
	}
	lastClock, _ := strconv.ParseInt(it.LastClock, 10, 64)
	item := map[string]any{"itemid": it.ItemID, "host": host, "name": it.Name, "key_": it.Key, "value_type": it.ValueType,
		"units": it.Units, "lastvalue": it.LastValue}
	if lastClock > 0 {
		item["lastclock_local"] = localTime(lastClock, loc)
	}
	return map[string]any{"item": item, "period": cmp.Or(in.Period, "1h"), "stats": stats, "history": rows}, nil
}
