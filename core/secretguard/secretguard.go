// Package secretguard keeps secrets away from agents.
//
// No tool output may carry a secret, not even masked in part (AGENTS.md, "Secrets"). This
// package holds the deny-lists shared by every server: secret field names and secret file
// paths. The lists only grow: never remove an entry.
package secretguard

import (
	"path"
	"strings"
)

// Removed replaces the value of every secret field in tool output. It carries no part of the
// original value.
const Removed = "[secret removed]"

// secretKeys are normalised field names (lower case, without "_", "-", "." and spaces) whose
// value is always a secret.
var secretKeys = map[string]bool{
	"accesskey":          true,
	"accesstoken":        true,
	"apikey":             true,
	"apitoken":           true,
	"authorization":      true,
	"authpassphrase":     true,
	"authtoken":          true,
	"bearer":             true,
	"bindpassword":       true,
	"clientsecret":       true,
	"community":          true,
	"connectionstring":   true,
	"cookie":             true,
	"credential":         true,
	"credentials":        true,
	"pass":               true,
	"passphrase":         true,
	"passwd":             true,
	"password":           true,
	"privatekey":         true,
	"privpassphrase":     true,
	"proxyauthorization": true,
	"psk":                true,
	"refreshtoken":       true,
	"secret":             true,
	"secretkey":          true,
	"sessionid":          true,
	"setcookie":          true,
	"sid":                true,
	"token":              true,
	"tlspsk":             true,
}

// secretSuffixes catch the many vendor spellings: "smtp_password", "X-Api-Key", "bind_passwd",
// "ssl_key_password", "api_token".
var secretSuffixes = []string{
	"apikey",
	"passphrase",
	"passwd",
	"password",
	"privatekey",
	"secret",
	"token",
}

// normalise lowers a field name and drops the separators vendors put between words.
func normalise(key string) string {
	var b strings.Builder
	b.Grow(len(key))
	for _, r := range strings.ToLower(key) {
		switch r {
		case '_', '-', '.', ' ':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// IsSecretKey reports whether a field of this name holds a secret.
func IsSecretKey(key string) bool {
	n := normalise(key)
	if n == "" {
		return false
	}
	if secretKeys[n] {
		return true
	}
	for _, s := range secretSuffixes {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

// Redact returns a copy of v, a value decoded from JSON (map[string]any, []any and scalars),
// with the value of every secret field replaced by [Removed]. Extra decides per object which
// additional fields are secret; it may be nil.
func Redact(v any, extra func(obj map[string]any, key string) bool) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			if IsSecretKey(k) || (extra != nil && extra(t, k)) {
				if val == nil || val == "" {
					out[k] = val
					continue
				}
				out[k] = Removed
				continue
			}
			out[k] = Redact(val, extra)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = Redact(val, extra)
		}
		return out
	default:
		return v
	}
}

// secretPathPatterns are matched with path.Match against the cleaned absolute path. A "*/" at
// the start matches any directory depth.
var secretPathPatterns = []string{
	"/etc/shadow",
	"/etc/shadow-",
	"/etc/gshadow",
	"/etc/gshadow-",
	"/etc/security/opasswd",
	"/etc/ssh/ssh_host_*_key",
	"/etc/ssl/private/*",
	"/etc/pki/tls/private/*",
	"/etc/krb5.keytab",
	"/etc/sudoers.d/*.key",
	"/proc/*/environ",
	"/var/lib/docker/swarm/*",
	"/run/secrets/*",
	"/var/run/secrets/*",
	"*/.ssh/id_*",
	"*/.ssh/*_key",
	"*/.env",
	"*/.env.*",
	"*/.netrc",
	"*/.pgpass",
	"*/.my.cnf",
	"*/.git-credentials",
	"*/.docker/config.json",
	"*/.kube/config",
	"*/.aws/credentials",
	"*/.azure/*",
	"*/.config/gcloud/*",
	"*/.vault-token",
	"*/.bash_history",
	"*/.zsh_history",
	"*/.sh_history",
	"*/.mysql_history",
	"*/.psql_history",
	"*/.python_history",
	"*/.lesshst",
	"*/.viminfo",
}

// secretPathSuffixes refuse files by their extension anywhere.
var secretPathSuffixes = []string{
	".key",
	".keytab",
	".p12",
	".pfx",
	".jks",
	".kdbx",
	".token",
}

// IsSecretPath reports whether a file at p may hold a secret and must never be read. p is
// cleaned first, so "/etc/../etc/shadow" is refused too. Relative paths are refused: a server
// cannot tell where they point.
func IsSecretPath(p string) bool {
	if !strings.HasPrefix(p, "/") {
		return true
	}
	clean := path.Clean(p)
	lower := strings.ToLower(clean)
	for _, s := range secretPathSuffixes {
		if strings.HasSuffix(lower, s) {
			return true
		}
	}
	if strings.HasSuffix(lower, ".pub") {
		return false
	}
	for _, pattern := range secretPathPatterns {
		if matchPath(pattern, clean) {
			return true
		}
	}
	return false
}

// matchPath matches clean against pattern.
//
//   - A pattern starting with "*/" matches at any depth: "*/.env" matches "/srv/app/.env".
//   - A pattern ending with "/*" matches everything below that directory, at any depth:
//     "/etc/ssl/private/*" matches "/etc/ssl/private/a/b.pem".
func matchPath(pattern, clean string) bool {
	anyDepth := false
	if rest, ok := strings.CutPrefix(pattern, "*/"); ok {
		pattern, anyDepth = rest, true
	}
	candidates := []string{clean}
	if dir, ok := strings.CutSuffix(pattern, "/*"); ok {
		pattern = dir
		candidates = ancestors(clean)
	}
	for _, c := range candidates {
		if anyDepth {
			if matchTail(pattern, c) {
				return true
			}
			continue
		}
		if ok, _ := path.Match(pattern, c); ok {
			return true
		}
	}
	return false
}

// ancestors lists the directories above p, nearest first: "/a/b/c" gives "/a/b", "/a".
func ancestors(p string) []string {
	var out []string
	for d := path.Dir(p); d != "/" && d != "."; d = path.Dir(d) {
		out = append(out, d)
	}
	return out
}

// matchTail matches pattern against the last components of p, as many as pattern has.
func matchTail(pattern, p string) bool {
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	depth := strings.Count(pattern, "/") + 1
	if len(parts) < depth {
		return false
	}
	ok, _ := path.Match(pattern, strings.Join(parts[len(parts)-depth:], "/"))
	return ok
}
