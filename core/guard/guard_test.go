package guard

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func request(name, args, state string, answer *mcp.ElicitResult) *mcp.CallToolRequest {
	p := &mcp.CallToolParamsRaw{Name: name, Arguments: json.RawMessage(args), RequestState: state}
	if answer != nil {
		p.InputResponses = mcp.InputResponseMap{inputID: answer}
	}
	return &mcp.CallToolRequest{Params: p}
}

func accept() *mcp.ElicitResult {
	return &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": true}}
}

func TestCheck(t *testing.T) {
	c := New()
	now := time.Unix(1_800_000_000, 0)
	c.now = func() time.Time { return now }

	first, ok := c.Check(request("host_delete", `{"b":2,"a":1}`, "", nil), "Delete host web-1.")
	if ok || first.InputRequests == nil || first.RequestState == "" {
		t.Fatalf("first call: ok=%v result=%+v, want a confirmation question", ok, first)
	}
	state := first.RequestState

	// Same arguments in another key order: confirmed.
	if res, ok := c.Check(request("host_delete", `{"a":1,"b":2}`, state, accept()), "x"); !ok {
		t.Fatalf("confirmed call refused: %+v", res)
	}

	refusedCases := map[string]*mcp.CallToolRequest{
		"other arguments": request("host_delete", `{"a":1,"b":3}`, state, accept()),
		"other tool":      request("host_create", `{"a":1,"b":2}`, state, accept()),
		"declined":        request("host_delete", `{"a":1,"b":2}`, state, &mcp.ElicitResult{Action: "decline"}),
		"not ticked":      request("host_delete", `{"a":1,"b":2}`, state, &mcp.ElicitResult{Action: "accept", Content: map[string]any{"confirm": false}}),
		"forged state":    request("host_delete", `{"a":1,"b":2}`, "AAAA", accept()),
	}
	for name, req := range refusedCases {
		if res, ok := c.Check(req, "x"); ok || !res.IsError {
			t.Errorf("%s: ok=%v result=%+v, want refused", name, ok, res)
		}
	}

	now = now.Add(TTL + time.Second)
	if _, ok := c.Check(request("host_delete", `{"a":1,"b":2}`, state, accept()), "x"); ok {
		t.Error("expired state accepted")
	}
	if _, ok := New().Check(request("host_delete", `{"a":1,"b":2}`, state, accept()), "x"); ok {
		t.Error("state of another process accepted")
	}
}
