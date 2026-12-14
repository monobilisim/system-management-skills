package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/monobilisim/system-management-skills/core/config"
)

func TestConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zabbix.toml")
	content := `
[server]
response_max_chars = 80000
tool_timeout = "90s"

[audit]
path = "/var/log/sms/zabbix.jsonl"

[zabbix.prod]
url = "https://zabbix.example.com"
api_token_file = "/etc/sms/prod.token"
default = true

[zabbix.lab]
url = "https://lab.example.com"
api_token_file = "/etc/sms/lab.token"
verify_ssl = false
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := config.Load(path, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.ResponseMaxChars != 80000 || cfg.Server.ToolTimeout.Seconds() != 90 || cfg.Audit.Path == "" {
		t.Errorf("shared sections = %+v", cfg.Common)
	}
	if len(cfg.Zabbix) != 2 || !cfg.Zabbix["prod"].Default || *cfg.Zabbix["lab"].VerifySSL {
		t.Errorf("zabbix sections = %+v", cfg.Zabbix)
	}
}
