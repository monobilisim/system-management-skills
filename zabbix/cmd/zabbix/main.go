//go:build dcwrite

// Command zabbix is the full Zabbix MCP server: reads and writes. It must be built with
// -tags dcwrite; every write asks for confirmation before it runs.
package main

import "github.com/monobilisim/system-management-skills/zabbix/internal/server"

func main() { server.Main() }
