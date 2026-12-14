// Package config loads the TOML configuration every server shares, and reads secret files.
//
// Credentials never sit in the configuration file itself: the file names a secret file
// (`api_token_file`, `bearer_token_file`…) and the server reads it with [ReadSecretFile].
package config

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// EnvPath names the environment variable that holds the configuration path when no --config
// flag is given.
const EnvPath = "SMS_CONFIG"

// Server is the [server] section.
type Server struct {
	// Transport is "stdio" (default) or "http".
	Transport string `toml:"transport"`
	// Listen is the HTTP address. Default 127.0.0.1:8811.
	Listen string `toml:"listen"`
	// BearerTokenFile holds the token HTTP clients must send. Required for "http".
	BearerTokenFile string `toml:"bearer_token_file"`
	// ResponseMaxChars cuts every tool answer at this many characters. Default 50000.
	ResponseMaxChars int `toml:"response_max_chars"`
	// ToolTimeout limits one tool call. Default 60s.
	ToolTimeout Duration `toml:"tool_timeout"`
}

// Audit is the [audit] section.
type Audit struct {
	// Path of the JSON Lines audit log. Empty: standard error.
	Path string `toml:"path"`
}

// Common holds the sections every server reads. A category embeds it in its own config type.
type Common struct {
	Server Server `toml:"server"`
	Audit  Audit  `toml:"audit"`
}

// Duration is a time.Duration written as "60s" or "2m" in TOML.
type Duration struct{ time.Duration }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

// Defaults fills unset values of c.
func (c *Common) Defaults() {
	if c.Server.Transport == "" {
		c.Server.Transport = "stdio"
	}
	if c.Server.Listen == "" {
		c.Server.Listen = "127.0.0.1:8811"
	}
	if c.Server.ResponseMaxChars <= 0 {
		c.Server.ResponseMaxChars = 50000
	}
	if c.Server.ToolTimeout.Duration <= 0 {
		c.Server.ToolTimeout.Duration = 60 * time.Second
	}
}

// Validate checks the values every server needs.
func (c *Common) Validate() error {
	switch c.Server.Transport {
	case "stdio":
	case "http":
		if c.Server.BearerTokenFile == "" {
			return errors.New("[server] transport = \"http\" needs bearer_token_file")
		}
	default:
		return fmt.Errorf("[server] transport %q: use \"stdio\" or \"http\"", c.Server.Transport)
	}
	return nil
}

// Load decodes the TOML file at path into dst. Unknown keys are refused, so a typo in a key
// does not silently fall back to a default.
func Load(path string, dst any) error {
	md, err := toml.DecodeFile(path, dst)
	if err != nil {
		return fmt.Errorf("config %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return fmt.Errorf("config %s: unknown keys: %s", path, strings.Join(keys, ", "))
	}
	return nil
}

// ReadSecretFile reads one secret from a file: an API token, a password, a bearer token. The
// file must not be readable by group or others. Surrounding white space is dropped.
func ReadSecretFile(path string) (string, error) {
	if path == "" {
		return "", errors.New("secret file path is empty")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("secret file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("secret file %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("secret file %s is readable by group or others (mode %04o): run chmod 600 %s",
			path, info.Mode().Perm(), path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("secret file: %w", err)
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "", fmt.Errorf("secret file %s is empty", path)
	}
	return s, nil
}
