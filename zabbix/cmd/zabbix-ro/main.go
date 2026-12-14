//go:build !dcwrite

// Command zabbix-ro is the read-only Zabbix MCP server. It is built without the dcwrite tag,
// so it holds no write tool; building it with the tag fails.
package main

import "github.com/monobilisim/system-management-skills/zabbix/internal/server"

func main() { server.Main() }
