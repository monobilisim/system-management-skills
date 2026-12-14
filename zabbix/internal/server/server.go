// Package server wires the Zabbix category into the shared bootstrap. Both binaries, zabbix
// and zabbix-ro, call Main; the dcwrite build tag decides which tools exist.
package server

import (
	"github.com/monobilisim/system-management-skills/core/config"
	"github.com/monobilisim/system-management-skills/core/mcpserver"
	"github.com/monobilisim/system-management-skills/zabbix/internal/api"
	"github.com/monobilisim/system-management-skills/zabbix/internal/tools"
)

// Config is the whole configuration file.
type Config struct {
	config.Common
	// Zabbix holds one [zabbix.<name>] section per Zabbix server.
	Zabbix map[string]api.ServerConfig `toml:"zabbix"`
}

const instructions = "Zabbix monitoring through the Zabbix API: problems, hosts, items, history, trends, " +
	"configuration, audits. Every tool takes an optional server (see its description) when several Zabbix servers " +
	"are configured. Start with health_check when a call fails."

// Main runs the server.
func Main() {
	var servers *api.Servers
	mcpserver.Main(mcpserver.Category{
		Name:         "zabbix",
		Instructions: instructions,
		Load: func(path string) (config.Common, error) {
			var cfg Config
			if path != "" {
				if err := config.Load(path, &cfg); err != nil {
					return config.Common{}, err
				}
			}
			s, err := api.NewServers(cfg.Zabbix)
			if err != nil {
				return config.Common{}, err
			}
			servers = s
			return cfg.Common, nil
		},
		Register: func(s *mcpserver.Server) error {
			return tools.Register(s, &tools.Deps{Servers: servers})
		},
	})
}
