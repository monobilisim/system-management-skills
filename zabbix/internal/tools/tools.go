// Package tools registers the Zabbix tools. Names, arguments and answer fields follow the tool
// catalog the copied initMAX skills are written against (upstream/tool-catalog.txt), so the
// skills work unchanged. The code is written from the skills and the Zabbix API documentation.
package tools

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
	"github.com/monobilisim/system-management-skills/zabbix/internal/redact"
)

// Deps is what every tool needs.
type Deps struct {
	Servers *api.Servers
	Now     func() time.Time

	reports *reportStore
}

// Register adds every read tool, then the write tools of a dcwrite build.
func Register(s *mcpserver.Server, d *Deps) error {
	if d.Now == nil {
		d.Now = time.Now
	}
	s.SecretField = redact.SecretField
	for _, g := range getTools {
		mcpserver.Read(s, &mcp.Tool{Name: g.name, Description: g.description, InputSchema: d.getSchema()},
			d.target(g.method), d.get(g.method))
	}
	d.registerConfiguration(s)
	d.registerComposite(s)
	d.registerAnalysis(s)
	d.registerGraph(s)
	d.registerReport(s)
	return registerWrite(s, d)
}

// getTool maps a tool to one Zabbix API read method.
type getTool struct{ name, method, description string }

var getTools = []getTool{
	{"action_get", "action.get", "Actions: conditions, operations, escalations."},
	{"alert_get", "alert.get", "Alerts: messages and commands sent by actions, with their status."},
	{"auditlog_get", "auditlog.get", "Audit log of the Zabbix frontend and API: who changed what."},
	{"authentication_get", "authentication.get", "Authentication settings (password policy, LDAP, SAML, MFA switches). Bind passwords and keys are never returned."},
	{"autoregistration_get", "autoregistration.get", "Autoregistration settings. The PSK is never returned."},
	{"connector_get", "connector.get", "Connectors that stream data to external systems (Zabbix 6.4+). Tokens and passwords are never returned."},
	{"correlation_get", "correlation.get", "Event correlation rules."},
	{"dashboard_get", "dashboard.get", "Dashboards and their pages and widgets."},
	{"discoveryrule_get", "discoveryrule.get", "Low-level discovery rules."},
	{"drule_get", "drule.get", "Network discovery rules."},
	{"event_get", "event.get", "Events: problems, recoveries, acknowledgements."},
	{"graph_get", "graph.get", "Graphs and their items."},
	{"history_get", "history.get", "History values of items. time_from and time_till take now, now-24h, a date or a Unix time."},
	{"host_get", "host.get", "Hosts. PSK, IPMI and SNMP secrets are never returned."},
	{"hostgroup_get", "hostgroup.get", "Host groups."},
	{"hostinterface_get", "hostinterface.get", "Host interfaces. SNMP community and passphrases are never returned."},
	{"housekeeping_get", "housekeeping.get", "Housekeeping settings: how long history, trends and events are kept."},
	{"item_get", "item.get", "Items. Passwords, keys and secret headers are never returned."},
	{"maintenance_get", "maintenance.get", "Maintenance periods."},
	{"map_get", "map.get", "Network maps."},
	{"mediatype_get", "mediatype.get", "Media types. Passwords and webhook parameter values are never returned."},
	{"mfa_get", "mfa.get", "Multi-factor authentication methods (Zabbix 7.0+). Secrets are never returned."},
	{"problem_get", "problem.get", "Problems, open and recently resolved."},
	{"proxy_get", "proxy.get", "Proxies. The PSK is never returned."},
	{"proxygroup_get", "proxygroup.get", "Proxy groups (Zabbix 7.0+)."},
	{"role_get", "role.get", "User roles and their rules."},
	{"script_get", "script.get", "Global scripts. Passwords and keys are never returned."},
	{"service_get", "service.get", "Services of the service tree."},
	{"settings_get", "settings.get", "Global settings of the frontend."},
	{"sla_get", "sla.get", "SLAs (Zabbix 6.0+)."},
	{"sla_getsli", "sla.getsli", "SLI of an SLA per period and service (Zabbix 6.0+)."},
	{"template_get", "template.get", "Templates."},
	{"templategroup_get", "templategroup.get", "Template groups (Zabbix 6.2+)."},
	{"token_get", "token.get", "API tokens: owner, status, expiry. The token itself is never returned."},
	{"trend_get", "trend.get", "Hourly trends of numeric items. time_from and time_till take now, now-24h, a date or a Unix time."},
	{"trigger_get", "trigger.get", "Triggers."},
	{"user_get", "user.get", "Users. Passwords are never returned."},
	{"usergroup_get", "usergroup.get", "User groups and their permissions."},
	{"usermacro_get", "usermacro.get", "User macros. Values of secret and vault macros are never returned."},
}

func (d *Deps) serverProp() *jsonschema.Schema {
	return &jsonschema.Schema{Type: "string", Description: d.Servers.Describe()}
}

// getSchema accepts the Zabbix get parameters as they are, plus server and extra_params.
func (d *Deps) getSchema() *jsonschema.Schema {
	return &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"server":       d.serverProp(),
			"extra_params": {Type: "object", Description: "More Zabbix API parameters merged into the call, such as selectHosts or monitored."},
			"params":       {Type: "object", Description: "Zabbix API parameters as one object; merged with the top-level ones."},
			"output":       {Description: `Fields to return: "extend" or a list of field names.`},
			"filter":       {Type: "object", Description: "Exact matches: {\"field\": value or [values]}."},
			"search":       {Type: "object", Description: "Substring matches: {\"field\": \"text\"}."},
			"limit":        {Type: "integer", Description: "Most rows to return."},
			"countOutput":  {Type: "boolean", Description: "Return the number of rows only."},
			"sortfield":    {Description: "Field or fields to sort by."},
			"sortorder":    {Type: "string", Description: "ASC or DESC."},
		},
		AdditionalProperties: &jsonschema.Schema{},
	}
}

// splitArgs takes server out of the arguments and merges params and extra_params into the rest.
func splitArgs(in map[string]any) (server string, params map[string]any, err error) {
	params = maps.Clone(in)
	if params == nil {
		params = map[string]any{}
	}
	if v, ok := params["server"]; ok {
		s, isString := v.(string)
		if !isString {
			return "", nil, fmt.Errorf("server must be a string")
		}
		server = s
		delete(params, "server")
	}
	for _, key := range []string{"params", "extra_params"} {
		v, ok := params[key]
		if !ok {
			continue
		}
		delete(params, key)
		m, isMap := v.(map[string]any)
		if !isMap {
			return "", nil, fmt.Errorf("%s must be an object", key)
		}
		maps.Copy(params, m)
	}
	return server, params, nil
}

func (d *Deps) target(method string) func(map[string]any) string {
	return func(in map[string]any) string {
		server, _ := in["server"].(string)
		if c, err := d.Servers.Get(server); err == nil {
			return c.Name + " " + method
		}
		return method
	}
}

func (d *Deps) get(method string) mcpserver.Handler[map[string]any] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in map[string]any) (any, error) {
		server, params, err := splitArgs(in)
		if err != nil {
			return nil, err
		}
		c, err := d.Servers.Get(server)
		if err != nil {
			return nil, err
		}
		if _, hasFrom := params["time_from"]; hasFrom || params["time_till"] != nil {
			if err := resolveTimes(params, d.Now(), c.Location(ctx)); err != nil {
				return nil, err
			}
		}
		var out any
		if err := c.Call(ctx, method, params, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// refusal is an error whose text the copied skills match word for word ("Invalid period
// format", "Server 'x' is configured as read-only"), so it keeps its capital letter.
type refusal string

func (r refusal) Error() string { return string(r) }

// refuse formats a refusal.
func refuse(format string, a ...any) error { return refusal(fmt.Sprintf(format, a...)) }
