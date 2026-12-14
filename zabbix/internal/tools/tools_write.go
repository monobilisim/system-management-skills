//go:build dcwrite

package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/core/secretguard"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
	"github.com/monobilisim/system-management-skills/zabbix/internal/redact"
)

// writeTool maps a tool to one Zabbix API method that changes state. Names and argument shapes
// follow the copied skills (skills-write/): create, update and mass calls take one params
// object, delete calls take ids.
type writeTool struct {
	name, method, description string
	// destructive: deletes, or replaces lists (whatever is left out is removed).
	destructive bool
	// ids: the call takes a list of IDs ("ids"), not a params object.
	ids bool
}

var writeTools = []writeTool{
	{name: "action_delete", method: "action.delete", ids: true, destructive: true, description: "Delete actions for good."},
	{name: "configuration_import", method: "configuration.import", destructive: true, description: `Import configuration: params {"format", "source", "rules"}. Run configuration_importcompare with the same params first. Rules with updateExisting replace lists and empty secret macro values; deleteMissing deletes.`},
	{name: "dashboard_create", method: "dashboard.create", description: "Create a dashboard: params {name, pages: [{widgets: [...]}], ...}."},
	{name: "dashboard_delete", method: "dashboard.delete", ids: true, destructive: true, description: "Delete dashboards for good."},
	{name: "dashboard_update", method: "dashboard.update", destructive: true, description: "Update a dashboard: params {dashboardid, ...}. pages replaces every page and widget."},
	{name: "event_acknowledge", method: "event.acknowledge", description: "Update problems: eventids and action (bit sum: 1 close, 2 acknowledge, 4 message, 8 severity, 16 unacknowledge, 32 suppress, 64 unsuppress, 128 change to cause, 256 change to symptom), with message, severity, suppress_until or cause_eventid as the action needs."},
	{name: "host_create", method: "host.create", description: "Create a host: params {host, groups, interfaces, templates, tags, macros, ...}."},
	{name: "host_delete", method: "host.delete", ids: true, destructive: true, description: "Delete hosts for good, with their items, history and trends."},
	{name: "host_massadd", method: "host.massadd", description: "Add groups, templates, macros or interfaces to hosts: params {hosts: [{hostid}], groups|templates|macros|interfaces: [...]}."},
	{name: "host_massremove", method: "host.massremove", destructive: true, description: "Remove groups, templates, macros or interfaces from hosts: params {hostids, groupids|templateids|macros|interfaces}."},
	{name: "host_massupdate", method: "host.massupdate", destructive: true, description: "Set properties on several hosts: params {hosts: [{hostid}], <property>: value}. A list given replaces the whole list on every host."},
	{name: "host_update", method: "host.update", destructive: true, description: "Update one host: params {hostid, ...}. A list given (groups, tags, macros, templates) replaces the whole list."},
	{name: "hostgroup_create", method: "hostgroup.create", description: "Create a host group: params {name}."},
	{name: "hostgroup_delete", method: "hostgroup.delete", ids: true, destructive: true, description: "Delete host groups for good."},
	{name: "item_create", method: "item.create", description: "Create an item: params {hostid, name, key_, type, value_type, delay, interfaceid, units, tags, ...}."},
	{name: "maintenance_create", method: "maintenance.create", description: "Create a maintenance period: params {name, active_since, active_till, hosts|groups, timeperiods, maintenance_type, tags, ...}."},
	{name: "maintenance_delete", method: "maintenance.delete", ids: true, destructive: true, description: "Delete maintenance periods for good."},
	{name: "maintenance_update", method: "maintenance.update", destructive: true, description: "Update a maintenance period: params {maintenanceid, ...}. A list given replaces the whole list."},
	{name: "proxy_update", method: "proxy.update", destructive: true, description: "Update a proxy: params {proxyid, ...}. hosts replaces every host assignment of the proxy."},
	{name: "template_delete", method: "template.delete", ids: true, destructive: true, description: "Delete templates for good; hosts linked to them lose the template's items, triggers and graphs."},
	{name: "templategroup_delete", method: "templategroup.delete", ids: true, destructive: true, description: "Delete template groups for good (Zabbix 6.2+)."},
	{name: "trigger_create", method: "trigger.create", description: "Create a trigger: params {description, expression, priority, recovery_mode, recovery_expression, tags, manual_close, ...}."},
	{name: "trigger_update", method: "trigger.update", destructive: true, description: "Update a trigger: params {triggerid, ...}. A list given (tags, dependencies) replaces the whole list."},
	{name: "user_create", method: "user.create", description: "Create a user: params {username, name, surname, passwd, roleid, usrgrps, medias, ...}. The password is never returned, shown in the confirmation, or logged."},
	{name: "user_delete", method: "user.delete", ids: true, destructive: true, description: "Delete users for good."},
}

// readOnlyRefusal is the text the copied skills expect for a server set to read_only.
func readOnlyRefusal(c *api.Client) error {
	return refuse("Server '%s' is configured as read-only", c.Name)
}

type idsIn struct {
	Server string `json:"server,omitempty"`
	IDs    IDList `json:"ids"`
}

func (d *Deps) registerWriteTools(s *mcpserver.Server) {
	for _, w := range writeTools {
		desc := w.description + " Asks for confirmation before it changes anything."
		if w.ids {
			schema := d.schema(map[string]*jsonschema.Schema{"ids": idsSchema("IDs to delete.")}, "ids")
			mcpserver.Write(s, &mcp.Tool{Name: w.name, Description: desc, InputSchema: schema}, w.destructive,
				func(in idsIn) string { return d.serverLabel(in.Server) + " " + w.method },
				func(in idsIn) string {
					return fmt.Sprintf("Zabbix %s: %s %s. This cannot be undone.", d.serverLabel(in.Server), w.method, strings.Join(in.IDs, ", "))
				},
				func(ctx context.Context, req *mcp.CallToolRequest, in idsIn) (any, error) {
					if len(in.IDs) == 0 {
						return nil, fmt.Errorf("ids must name at least one ID")
					}
					c, err := d.writable(in.Server)
					if err != nil {
						return nil, err
					}
					var out any
					if err := c.Call(ctx, w.method, []string(in.IDs), &out); err != nil {
						return nil, err
					}
					return out, nil
				})
			continue
		}
		schema := d.getSchema()
		schema.Properties = map[string]*jsonschema.Schema{
			"server": d.serverProp(),
			"params": {Type: "object", Description: "Zabbix API parameters of " + w.method + " as one object; top-level fields are merged into it."},
		}
		mcpserver.Write(s, &mcp.Tool{Name: w.name, Description: desc, InputSchema: schema}, w.destructive,
			func(in map[string]any) string {
				server, _ := in["server"].(string)
				return d.serverLabel(server) + " " + w.method
			},
			func(in map[string]any) string { return d.paramsSummary(w.method, in) },
			func(ctx context.Context, req *mcp.CallToolRequest, in map[string]any) (any, error) {
				server, params, err := splitArgs(in)
				if err != nil {
					return nil, err
				}
				if len(params) == 0 {
					return nil, fmt.Errorf("params is empty: say what %s should do", w.method)
				}
				c, err := d.writable(server)
				if err != nil {
					return nil, err
				}
				var out any
				if err := c.Call(ctx, w.method, params, &out); err != nil {
					return nil, err
				}
				return out, nil
			})
	}
}

// writable returns the client of server unless it is set read_only.
func (d *Deps) writable(server string) (*api.Client, error) {
	c, err := d.Servers.Get(server)
	if err != nil {
		return nil, err
	}
	if c.ReadOnly {
		return nil, readOnlyRefusal(c)
	}
	return c, nil
}

func (d *Deps) serverLabel(server string) string {
	if c, err := d.Servers.Get(server); err == nil {
		label := "'" + c.Name + "'"
		if c.ReadOnly {
			label += " (read-only: this call will be refused)"
		}
		return label
	}
	return "'" + server + "' (unknown server)"
}

// maxSummary keeps the confirmation question readable.
const maxSummary = 1500

// paramsSummary is the confirmation text: the method and its parameters with every secret
// removed. An import shows its rules and the size of the file, not the file.
func (d *Deps) paramsSummary(method string, in map[string]any) string {
	server, params, err := splitArgs(in)
	if err != nil {
		return fmt.Sprintf("Zabbix: %s with invalid arguments (%v); the call will be refused.", method, err)
	}
	shown := map[string]any{}
	for k, v := range params {
		shown[k] = v
	}
	if src, ok := shown["source"].(string); ok && method == "configuration.import" {
		shown["source"] = fmt.Sprintf("<%s file, %d characters>", shown["format"], len(src))
	}
	b, _ := json.Marshal(secretguard.Redact(shown, redact.SecretField))
	text := string(b)
	if len(text) > maxSummary {
		text = strings.ToValidUTF8(text[:maxSummary], "") + " …[cut]"
	}
	return fmt.Sprintf("Zabbix %s: %s %s", d.serverLabel(server), method, text)
}
