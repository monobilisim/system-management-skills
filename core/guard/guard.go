// Package guard asks a person to confirm every write before it runs.
//
// A write tool first answers with an input request (MCP multi round-trip, SEP-2322): the client
// shows the summary and asks the person. The client retries the call with the answer and the
// request state. The state is signed and bound to the tool name and the exact arguments, and it
// expires: a confirmation never carries over to another call. For clients on older protocol
// versions the SDK sends the same question as a plain elicitation request.
package guard

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// inputID names the confirmation in the input request map.
const inputID = "confirm_write"

// TTL is how long a confirmation question stays valid.
const TTL = 5 * time.Minute

// Confirmer signs and checks confirmation states. One per process: a restart voids every
// pending question.
type Confirmer struct {
	key []byte
	now func() time.Time
}

// New returns a Confirmer with a random key.
func New() *Confirmer {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("guard: no randomness: " + err.Error())
	}
	return &Confirmer{key: key, now: time.Now}
}

// Check decides whether the write may run.
//
//   - (nil, true): the person confirmed this exact call. Run the write.
//   - (result, false): return result as the tool's answer. It either asks for confirmation or
//     reports that the write did not run.
func (c *Confirmer) Check(req *mcp.CallToolRequest, summary string) (*mcp.CallToolResult, bool) {
	name := req.Params.Name
	args, err := canonical(req.Params.Arguments)
	if err != nil {
		return refused("The arguments could not be read, so nothing was changed."), false
	}
	resp, answered := req.Params.InputResponses[inputID]
	if !answered || req.Params.RequestState == "" {
		return c.ask(name, args, summary), false
	}
	if err := c.verify(req.Params.RequestState, name, args); err != nil {
		return refused("The confirmation does not match this call (" + err.Error() + "). Nothing was changed. Call the tool again to get a new question."), false
	}
	result, ok := resp.(*mcp.ElicitResult)
	if !ok || result == nil {
		return refused("No answer to the confirmation question. Nothing was changed."), false
	}
	if result.Action != "accept" {
		return refused("The change was not confirmed (" + result.Action + "). Nothing was changed."), false
	}
	if confirmed, _ := result.Content["confirm"].(bool); !confirmed {
		return refused("The change was not confirmed. Nothing was changed."), false
	}
	return nil, true
}

func (c *Confirmer) ask(name string, args []byte, summary string) *mcp.CallToolResult {
	schema := &jsonschema.Schema{
		Type: "object",
		Properties: map[string]*jsonschema.Schema{
			"confirm": {Type: "boolean", Title: "Run this change", Description: "Yes runs the change once, exactly as shown."},
		},
		Required: []string{"confirm"},
	}
	msg := strings.TrimSpace(summary) + "\n\nTool: " + name + "\nThis changes the target system. Run it?"
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{inputID: &mcp.ElicitParams{Message: msg, RequestedSchema: schema}},
		RequestState:  c.sign(name, args),
	}
}

// State layout: base64url(expiry unix seconds (8 bytes) | nonce (16 bytes) | mac (32 bytes)).
func (c *Confirmer) sign(name string, args []byte) string {
	buf := make([]byte, 8+16, 8+16+32)
	binary.BigEndian.PutUint64(buf, uint64(c.now().Add(TTL).Unix()))
	if _, err := rand.Read(buf[8:24]); err != nil {
		panic("guard: no randomness: " + err.Error())
	}
	buf = append(buf, c.mac(buf[:24], name, args)...)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func (c *Confirmer) verify(state, name string, args []byte) error {
	buf, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(buf) != 8+16+32 {
		return fmt.Errorf("unreadable state")
	}
	if !hmac.Equal(buf[24:], c.mac(buf[:24], name, args)) {
		return fmt.Errorf("other tool or other arguments")
	}
	if c.now().Unix() > int64(binary.BigEndian.Uint64(buf[:8])) {
		return fmt.Errorf("expired")
	}
	return nil
}

func (c *Confirmer) mac(head []byte, name string, args []byte) []byte {
	m := hmac.New(sha256.New, c.key)
	m.Write(head)
	m.Write([]byte(name))
	m.Write([]byte{0})
	m.Write(args)
	return m.Sum(nil)
}

// canonical re-encodes JSON arguments with sorted keys, so the same arguments always sign the
// same way.
func canonical(raw json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte("null"), nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func refused(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}
