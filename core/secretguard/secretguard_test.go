package secretguard

import (
	"encoding/json"
	"testing"
)

func TestIsSecretKey(t *testing.T) {
	secret := []string{
		"password", "passwd", "Password", "smtp_password", "ssl_key_password", "bind_password",
		"api_token", "apiToken", "X-Api-Key", "X-Auth-Token", "Authorization", "tls_psk",
		"privatekey", "private_key", "authpassphrase", "privpassphrase", "community",
		"client_secret", "secret", "token", "sid", "Set-Cookie", "connection_string",
	}
	for _, k := range secret {
		if !IsSecretKey(k) {
			t.Errorf("IsSecretKey(%q) = false, want true", k)
		}
	}
	plain := []string{
		"name", "host", "tokenid", "token_expired", "tls_psk_identity", "description",
		"passive", "username", "status", "", "secret_count_hint_id",
	}
	for _, k := range plain {
		if IsSecretKey(k) {
			t.Errorf("IsSecretKey(%q) = true, want false", k)
		}
	}
}

func TestRedact(t *testing.T) {
	var in any
	if err := json.Unmarshal([]byte(`{
		"name": "mail",
		"passwd": "hunter2",
		"empty_password": "",
		"headers": {"Authorization": "Bearer abc", "Accept": "json"},
		"interfaces": [{"ip": "10.0.0.1", "details": {"community": "public", "version": "2"}}],
		"macros": [{"macro": "{$X}", "type": "1", "value": "v"}]
	}`), &in); err != nil {
		t.Fatal(err)
	}
	extra := func(obj map[string]any, key string) bool {
		return key == "value" && obj["type"] == "1"
	}
	got, err := json.Marshal(Redact(in, extra))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"empty_password":"","headers":{"Accept":"json","Authorization":"[secret removed]"},` +
		`"interfaces":[{"details":{"community":"[secret removed]","version":"2"},"ip":"10.0.0.1"}],` +
		`"macros":[{"macro":"{$X}","type":"1","value":"[secret removed]"}],` +
		`"name":"mail","passwd":"[secret removed]"}`
	if string(got) != want {
		t.Errorf("Redact:\n got %s\nwant %s", got, want)
	}
}

func TestIsSecretPath(t *testing.T) {
	secret := []string{
		"/etc/shadow", "/etc/../etc/shadow", "/etc/gshadow", "/etc/ssh/ssh_host_ed25519_key",
		"/root/.ssh/id_ed25519", "/home/a/.ssh/id_rsa", "/srv/app/.env", "/srv/app/.env.production",
		"/etc/ssl/private/site.pem", "/etc/ssl/private/sub/x.pem", "/etc/pki/tls/private/a.pem",
		"/home/a/.bash_history", "/proc/1/environ", "/opt/app/tls.key", "/etc/krb5.keytab",
		"/home/a/.kube/config", "/home/a/.azure/profiles/x.json", "/run/secrets/db",
		"relative/path", "/home/a/.pgpass",
	}
	for _, p := range secret {
		if !IsSecretPath(p) {
			t.Errorf("IsSecretPath(%q) = false, want true", p)
		}
	}
	plain := []string{
		"/var/log/syslog", "/etc/nginx/nginx.conf", "/etc/ssh/ssh_host_ed25519_key.pub",
		"/home/a/.ssh/id_ed25519.pub", "/etc/os-release", "/var/log/nginx/error.log",
	}
	for _, p := range plain {
		if IsSecretPath(p) {
			t.Errorf("IsSecretPath(%q) = true, want false", p)
		}
	}
}
