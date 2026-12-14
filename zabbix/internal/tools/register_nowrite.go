//go:build !dcwrite

package tools

import "github.com/monobilisim/system-management-skills/core/mcpserver"

// registerWrite adds nothing: this is the -ro build.
func registerWrite(*mcpserver.Server, *Deps) error { return nil }
