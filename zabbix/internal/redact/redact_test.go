package redact

import (
	"strings"
	"testing"

	"github.com/monobilisim/system-management-skills/core/secretguard"
)

const export = `{"zabbix_export":{"version":"7.0","media_types":[{"name":"Mail","type":"EMAIL",` +
	`"username":"zbx","password":"hunter2","parameters":[{"name":"token","value":"abc"},{"name":"URL","value":"https://x"}]}],` +
	`"hosts":[{"host":"web-1","tls_psk":"0123abcd","macros":[{"macro":"{$DB}","type":"SECRET_TEXT","value":"s3cret"},` +
	`{"macro":"{$PORT}","value":"10050"}],"interfaces":[{"details":{"community":"public","version":"2"}}]}]}}`

func TestExport(t *testing.T) {
	for _, format := range []string{"json", "yaml"} {
		out, err := Export(export, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		for _, leaked := range []string{"hunter2", "abc", "https://x", "0123abcd", "s3cret", "public"} {
			if strings.Contains(out, leaked) {
				t.Errorf("%s export leaks %q:\n%s", format, leaked, out)
			}
		}
		for _, kept := range []string{"web-1", "10050", "zbx", "{$PORT}", secretguard.Removed} {
			if !strings.Contains(out, kept) {
				t.Errorf("%s export lost %q:\n%s", format, kept, out)
			}
		}
	}
	out, _ := Export(export, "yaml")
	if !strings.Contains(out, "zabbix_export:\n  version: '7.0'") && !strings.Contains(out, "zabbix_export:\n  version: \"7.0\"") {
		t.Errorf("yaml export: version must stay a quoted string:\n%s", out)
	}
	if !strings.Contains(out, "value: '10050'") && !strings.Contains(out, "value: \"10050\"") {
		t.Errorf("yaml export: macro value must stay a string:\n%s", out)
	}
	if out, _ := Export(export, "json"); !strings.HasPrefix(out, `{"zabbix_export":{"version":"7.0","media_types"`) {
		t.Errorf("json export lost the key order: %s", out)
	}
}

func TestSecretField(t *testing.T) {
	cases := []struct {
		obj  map[string]any
		want bool
	}{
		{map[string]any{"macro": "{$A}", "type": "1", "value": "x"}, true},
		{map[string]any{"macro": "{$A}", "type": "2", "value": "path"}, true},
		{map[string]any{"macro": "{$A}", "type": "0", "value": "x"}, false},
		{map[string]any{"name": "token", "value": "x"}, true},
		{map[string]any{"tag": "env", "value": "prod"}, false},
	}
	for _, c := range cases {
		if got := SecretField(c.obj, "value"); got != c.want {
			t.Errorf("SecretField(%v) = %v, want %v", c.obj, got, c.want)
		}
	}
}
