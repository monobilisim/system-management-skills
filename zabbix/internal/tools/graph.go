package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/mcpserver"
)

type graphIn struct {
	Server  string          `json:"server"`
	GraphID json.RawMessage `json:"graphid"`
	Period  string          `json:"period"`
	Width   int             `json:"width"`
	Height  int             `json:"height"`
	Output  string          `json:"output"`
}

func (in graphIn) serverName() string { return in.Server }

func (d *Deps) registerGraph(s *mcpserver.Server) {
	mcpserver.Read(s, &mcp.Tool{
		Name: "graph_render",
		Description: "Draw a Zabbix graph (graph_get gives the graphid) as a PNG image, ending now. Needs a frontend login: " +
			"frontend_username and frontend_password_file under [zabbix.<name>]; the API token cannot draw graphs.",
		InputSchema: d.schema(map[string]*jsonschema.Schema{
			"graphid": {Types: []string{"string", "integer"}, Description: "ID of the graph."},
			"period":  {Type: "string", Description: "How far back from now: 30m, 6h, 7d, 2w. Default 1h."},
			"width":   {Type: "integer", Description: "Width in pixels, 100 to 4096. Default 800."},
			"height":  {Type: "integer", Description: "Height in pixels, 50 to 2048. Default 200."},
			"output":  {Type: "string", Description: `"image" (the only one here). Chart links are switched off on this server.`},
		}, "graphid"),
	}, serverTarget[graphIn](d, "graph_render"), d.graphRender)
}

func (d *Deps) graphRender(ctx context.Context, req *mcp.CallToolRequest, in graphIn) (any, error) {
	id, err := oneID(in.GraphID, "graphid")
	if err != nil {
		return nil, err
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return nil, fmt.Errorf("graphid must be the numeric ID of a graph")
	}
	if o := cmp.Or(in.Output, "image"); o != "image" {
		return nil, refuse(`Chart links are switched off on this server: call graph_render with output: "image"`)
	}
	period, err := ParsePeriod(cmp.Or(in.Period, "1h"))
	if err != nil {
		return nil, err
	}
	width, height := cmp.Or(in.Width, 800), cmp.Or(in.Height, 200)
	if width < 100 || width > 4096 || height < 50 || height > 2048 {
		return nil, fmt.Errorf("width must be 100 to 4096 and height 50 to 2048")
	}
	c, err := d.Servers.Get(in.Server)
	if err != nil {
		return nil, err
	}
	png, err := c.Image(ctx, "chart2.php", url.Values{
		"graphid": {id},
		"from":    {fmt.Sprintf("now-%ds", int64(period.Seconds()))},
		"to":      {"now"},
		"width":   {strconv.Itoa(width)},
		"height":  {strconv.Itoa(height)},
	})
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: png, MIMEType: "image/png"}}}, nil
}
