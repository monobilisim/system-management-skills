//go:build dcwrite

package tools

import "github.com/monobilisim/system-management-skills/core/mcpserver"

// registerWrite adds the write tools of the full variant. Each one is registered with
// mcpserver.Write, so it asks for confirmation before it changes anything.
func registerWrite(s *mcpserver.Server, d *Deps) error {
	d.registerWriteTools(s)
	return nil
}
