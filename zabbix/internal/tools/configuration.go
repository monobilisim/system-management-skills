package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/redact"
)

type serverOnly struct {
	Server string `json:"server,omitempty"`
}

func (d *Deps) registerConfiguration(s *mcpserver.Server) {
	mcpserver.Read(s, &mcp.Tool{
		Name:        "apiinfo_version",
		Description: "Release of the Zabbix server, such as 7.0.30. Needs no login.",
		InputSchema: &jsonschema.Schema{Type: "object", Properties: map[string]*jsonschema.Schema{"server": d.serverProp()}},
	}, func(in serverOnly) string { return in.Server }, func(ctx context.Context, req *mcp.CallToolRequest, in serverOnly) (any, error) {
		c, err := d.Servers.Get(in.Server)
		if err != nil {
			return nil, err
		}
		return c.Version(ctx)
	})

	paramsSchema := func(desc string) *jsonschema.Schema {
		return &jsonschema.Schema{
			Type: "object",
			Properties: map[string]*jsonschema.Schema{
				"server": d.serverProp(),
				"params": {Type: "object", Description: desc},
			},
			Required: []string{"params"},
		}
	}

	mcpserver.Read(s, &mcp.Tool{
		Name: "configuration_export",
		Description: `Export Zabbix configuration as a file Zabbix can import: params {"format": "yaml" or "json", "options": {"templates": [ids]}} ` +
			`(or hosts, host_groups, template_groups, maps, mediaTypes, images). Secrets are removed: media type passwords, ` +
			`webhook parameter values, PSKs, SNMP secrets and secret or vault macro values come out as "[secret removed]". ` +
			`XML is not offered, because secrets cannot be removed from it here.`,
		InputSchema: paramsSchema(`{"format": "yaml" | "json", "options": {...}}`),
	}, d.target("configuration.export"), d.export)

	mcpserver.Read(s, &mcp.Tool{
		Name: "configuration_importcompare",
		Description: `Compare an export with the configuration on this Zabbix server without importing it (dry run): ` +
			`params {"format", "source", "rules"} as for configuration.import. Changes nothing. Zabbix 6.0+.`,
		InputSchema: paramsSchema(`{"format": "yaml" | "json" | "xml", "source": "<export>", "rules": {...}}`),
	}, d.target("configuration.importcompare"), d.get("configuration.importcompare"))
}

func (d *Deps) export(ctx context.Context, req *mcp.CallToolRequest, in map[string]any) (any, error) {
	server, params, err := splitArgs(in)
	if err != nil {
		return nil, err
	}
	format := "yaml"
	if f, ok := params["format"]; ok {
		s, isString := f.(string)
		if !isString {
			return nil, fmt.Errorf("format must be a string")
		}
		format = s
	}
	if format != "yaml" && format != "json" {
		return nil, fmt.Errorf("format %q is not offered: use yaml or json (secrets cannot be removed from %s here)", format, format)
	}
	c, err := d.Servers.Get(server)
	if err != nil {
		return nil, err
	}
	params["format"] = "json"
	delete(params, "prettyprint")
	var raw string
	if err := c.Call(ctx, "configuration.export", params, &raw); err != nil {
		return nil, err
	}
	if !json.Valid([]byte(raw)) {
		return nil, fmt.Errorf("Zabbix returned an export that is not JSON")
	}
	out, err := redact.Export(raw, format)
	if err != nil {
		return nil, err
	}
	return mcpserver.Text(out), nil
}
