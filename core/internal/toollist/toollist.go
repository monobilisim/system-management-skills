// Package toollist starts a server binary over stdio and lists its tools.
package toollist

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Result is what a server answered.
type Result struct {
	ServerName string
	Tools      []*mcp.Tool
}

// List runs binary without a configuration file and lists every tool, page by page.
func List(binary string) (*Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary)
	cmd.Env = append(os.Environ(), "SMS_CONFIG=")
	cmd.Stderr = os.Stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "system-management-skills-check", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", binary, err)
	}
	defer cs.Close()
	res := &Result{}
	if info := cs.InitializeResult(); info != nil && info.ServerInfo != nil {
		res.ServerName = info.ServerInfo.Name
	}
	for tool, err := range cs.Tools(ctx, nil) {
		if err != nil {
			return nil, fmt.Errorf("list tools of %s: %w", binary, err)
		}
		res.Tools = append(res.Tools, tool)
	}
	return res, nil
}

// ReadOnly reports whether t is marked read-only and not destructive.
func ReadOnly(t *mcp.Tool) bool {
	a := t.Annotations
	return a != nil && a.ReadOnlyHint && a.DestructiveHint != nil && !*a.DestructiveHint
}
