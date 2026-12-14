// Package api talks JSON-RPC to the Zabbix API of one or more Zabbix servers.
package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monobilisim/system-management-skills/core/config"
)

// maxResponseBytes stops a runaway answer before it fills memory.
const maxResponseBytes = 64 << 20

// ServerConfig is one [zabbix.<name>] section.
type ServerConfig struct {
	// URL of the Zabbix frontend, such as https://zabbix.example.com. "/api_jsonrpc.php" is
	// added when missing.
	URL string `toml:"url"`
	// APITokenFile holds the Zabbix API token (mode 0600). Use a token of a user whose role only
	// reads for the -ro variant.
	APITokenFile string `toml:"api_token_file"`
	// VerifySSL checks the certificate of the frontend. Default true.
	VerifySSL *bool `toml:"verify_ssl"`
	// CAFile adds a CA certificate (PEM) to trust.
	CAFile string `toml:"ca_file"`
	// Default marks the server a call without "server" goes to. Without one, the first name in
	// alphabetical order.
	Default bool `toml:"default"`
	// Timeout of one API request. Default 30s.
	Timeout config.Duration `toml:"timeout"`
	// ReadOnly refuses every write tool of the full variant on this server. The -ro variant
	// has no write tool anyway.
	ReadOnly bool `toml:"read_only"`
	// FrontendUsername and FrontendPasswordFile (mode 0600) log in to the Zabbix web frontend,
	// which alone draws graph images (graph_render). Use a user whose role only reads.
	FrontendUsername     string `toml:"frontend_username"`
	FrontendPasswordFile string `toml:"frontend_password_file"`
}

// Client is one Zabbix server.
type Client struct {
	Name string
	// ReadOnly: write tools refuse this server.
	ReadOnly bool

	endpoint string
	token    string
	http     *http.Client
	nextID   atomic.Int64

	mu       sync.Mutex
	version  string
	location *time.Location

	frontend frontend
}

// NewClient builds a client and reads the API token file.
func NewClient(name string, cfg ServerConfig) (*Client, error) {
	if cfg.URL == "" {
		return nil, fmt.Errorf("[zabbix.%s] has no url", name)
	}
	if !strings.HasPrefix(cfg.URL, "https://") {
		return nil, fmt.Errorf("[zabbix.%s] url %q must start with https://: the API token must not travel in clear text", name, cfg.URL)
	}
	if cfg.APITokenFile == "" {
		return nil, fmt.Errorf("[zabbix.%s] has no api_token_file", name)
	}
	token, err := config.ReadSecretFile(cfg.APITokenFile)
	if err != nil {
		return nil, fmt.Errorf("[zabbix.%s]: %w", name, err)
	}
	endpoint := strings.TrimRight(cfg.URL, "/")
	if !strings.HasSuffix(endpoint, "/api_jsonrpc.php") {
		endpoint += "/api_jsonrpc.php"
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if cfg.VerifySSL != nil && !*cfg.VerifySSL {
		tlsConfig.InsecureSkipVerify = true
	}
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("[zabbix.%s] ca_file: %w", name, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("[zabbix.%s] ca_file %s holds no PEM certificate", name, cfg.CAFile)
		}
		tlsConfig.RootCAs = pool
	}
	timeout := cfg.Timeout.Duration
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = tlsConfig
	c := &Client{
		Name:     name,
		ReadOnly: cfg.ReadOnly,
		endpoint: endpoint,
		token:    token,
		http:     &http.Client{Timeout: timeout, Transport: transport},
	}
	if cfg.FrontendUsername != "" || cfg.FrontendPasswordFile != "" {
		if cfg.FrontendUsername == "" || cfg.FrontendPasswordFile == "" {
			return nil, fmt.Errorf("[zabbix.%s]: set frontend_username and frontend_password_file together", name)
		}
		password, err := config.ReadSecretFile(cfg.FrontendPasswordFile)
		if err != nil {
			return nil, fmt.Errorf("[zabbix.%s] frontend_password_file: %w", name, err)
		}
		c.SetFrontendLogin(cfg.FrontendUsername, password)
	}
	return c, nil
}

// NewTestClient builds a client against a test server.
func NewTestClient(name, url, token string, h *http.Client) *Client {
	return &Client{Name: name, endpoint: url, token: token, http: h}
}

// Error is an error answer of the Zabbix API.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data"`
}

func (e *Error) Error() string {
	msg := "Zabbix API: " + e.Message
	if e.Data != "" {
		msg += " " + e.Data
	}
	return msg
}

// NotZabbixError means the URL answered, but not as a Zabbix API.
type NotZabbixError struct{ Detail string }

func (e *NotZabbixError) Error() string { return "the URL did not answer as a Zabbix API: " + e.Detail }

// HTTPError is a non-200 answer.
type HTTPError struct{ Status int }

func (e *HTTPError) Error() string { return "Zabbix frontend answered HTTP " + strconv.Itoa(e.Status) }

type request struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
	ID      int64  `json:"id"`
	Auth    string `json:"auth,omitempty"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	Result  json.RawMessage `json:"result"`
	Error   *Error          `json:"error"`
}

// Version returns the API version, such as "7.0.30". It is read once per client.
func (c *Client) Version(ctx context.Context) (string, error) {
	c.mu.Lock()
	v := c.version
	c.mu.Unlock()
	if v != "" {
		return v, nil
	}
	var out string
	if err := c.send(ctx, "apiinfo.version", []any{}, "", false, &out); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.version = out
	c.mu.Unlock()
	return out, nil
}

// Call runs method with params and decodes the result into out (a pointer, or nil).
func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	if method == "apiinfo.version" {
		v, err := c.Version(ctx)
		if err != nil {
			return err
		}
		if out == nil {
			return nil
		}
		b, _ := json.Marshal(v)
		return json.Unmarshal(b, out)
	}
	v, err := c.Version(ctx)
	if err != nil {
		return err
	}
	major, minor := ParseVersion(v)
	switch {
	case major > 6 || (major == 6 && minor >= 4):
		return c.send(ctx, method, params, "", true, out)
	case major > 5 || (major == 5 && minor >= 4):
		return c.send(ctx, method, params, c.token, false, out)
	default:
		return textErrorf("Zabbix %s has no API tokens (they came with 5.4); this server needs Zabbix 5.4 or later", v)
	}
}

func (c *Client) send(ctx context.Context, method string, params any, bodyAuth string, header bool, out any) error {
	if params == nil {
		params = map[string]any{}
	}
	body, err := json.Marshal(request{JSONRPC: "2.0", Method: method, Params: params, ID: c.nextID.Add(1), Auth: bodyAuth})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json-rpc")
	if header {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &HTTPError{Status: resp.StatusCode}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return err
	}
	if len(raw) > maxResponseBytes {
		return textErrorf("Zabbix answered more than %d MiB; ask for less", maxResponseBytes>>20)
	}
	var r response
	if err := json.Unmarshal(raw, &r); err != nil || r.JSONRPC != "2.0" {
		detail := "not JSON-RPC 2.0"
		if err != nil {
			detail = "not JSON"
		}
		return &NotZabbixError{Detail: detail}
	}
	if r.Error != nil {
		return r.Error
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(r.Result, out); err != nil {
		return fmt.Errorf("decode %s result: %w", method, err)
	}
	return nil
}

// Location is the time zone of the Zabbix server (settings default_timezone), or the zone of
// this machine when Zabbix does not say.
func (c *Client) Location(ctx context.Context) *time.Location {
	c.mu.Lock()
	loc := c.location
	c.mu.Unlock()
	if loc != nil {
		return loc
	}
	loc = time.Local
	var settings struct {
		DefaultTimezone string `json:"default_timezone"`
	}
	if err := c.Call(ctx, "settings.get", map[string]any{"output": []string{"default_timezone"}}, &settings); err == nil &&
		settings.DefaultTimezone != "" && settings.DefaultTimezone != "system" {
		if l, err := time.LoadLocation(settings.DefaultTimezone); err == nil {
			loc = l
		}
	}
	c.mu.Lock()
	c.location = loc
	c.mu.Unlock()
	return loc
}

// ParseVersion reads major and minor from "7.0.30".
func ParseVersion(v string) (major, minor int) {
	parts := strings.SplitN(v, ".", 3)
	if len(parts) > 0 {
		major, _ = strconv.Atoi(parts[0])
	}
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	return major, minor
}

// AtLeast reports whether version v is major.minor or later.
func AtLeast(v string, major, minor int) bool {
	ma, mi := ParseVersion(v)
	return ma > major || (ma == major && mi >= minor)
}

// ErrNotConfigured is returned when the server has no [zabbix.<name>] section.
var ErrNotConfigured = errors.New("no Zabbix server is configured: add a [zabbix.<name>] section with url and api_token_file to the configuration file")
