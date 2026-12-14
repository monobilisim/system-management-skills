// Package audit writes one JSON line per tool call: who asked what, on which target, with
// which result. The log is evidence for ISO/IEC 27001; it never holds a secret.
package audit

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/monobilisim/system-management-skills/core/secretguard"
)

// Outcome values.
const (
	OK       = "ok"
	Error    = "error"
	Declined = "declined"
	Pending  = "confirmation_requested"
)

// Entry is one audit line.
type Entry struct {
	Time       time.Time `json:"time"`
	Server     string    `json:"server"`
	Variant    string    `json:"variant"`
	Version    string    `json:"version"`
	Session    string    `json:"session,omitempty"`
	Tool       string    `json:"tool"`
	Write      bool      `json:"write"`
	Target     string    `json:"target,omitempty"`
	Arguments  any       `json:"arguments,omitempty"`
	Outcome    string    `json:"outcome"`
	Error      string    `json:"error,omitempty"`
	DurationMS int64     `json:"duration_ms"`
}

// Logger writes entries. It is safe for concurrent use.
type Logger struct {
	mu      sync.Mutex
	w       io.Writer
	closer  io.Closer
	server  string
	variant string
	version string
}

// Open writes to path, appending, with mode 0600. An empty path writes to standard error,
// never to standard output: stdout carries the MCP stdio transport.
func Open(path, server, variant, version string) (*Logger, error) {
	l := &Logger{w: os.Stderr, server: server, variant: variant, version: version}
	if path == "" {
		return l, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("audit log: %w", err)
	}
	l.w, l.closer = f, f
	return l, nil
}

// New writes to w. For tests.
func New(w io.Writer, server, variant, version string) *Logger {
	return &Logger{w: w, server: server, variant: variant, version: version}
}

// Log writes e. Arguments pass through secretguard first.
func (l *Logger) Log(e Entry) {
	e.Server, e.Variant, e.Version = l.server, l.variant, l.version
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	if e.Arguments != nil {
		e.Arguments = secretguard.Redact(toJSONValue(e.Arguments), nil)
	}
	b, err := json.Marshal(e)
	if err != nil {
		b, _ = json.Marshal(Entry{Time: e.Time, Server: e.Server, Variant: e.Variant, Tool: e.Tool,
			Outcome: Error, Error: "audit: arguments not encodable"})
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = l.w.Write(append(b, '\n'))
}

// Close closes the log file.
func (l *Logger) Close() error {
	if l.closer == nil {
		return nil
	}
	return l.closer.Close()
}

// toJSONValue turns raw JSON and structs into the generic form secretguard walks.
func toJSONValue(v any) any {
	var raw []byte
	switch t := v.(type) {
	case json.RawMessage:
		raw = t
	case []byte:
		raw = t
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		raw = b
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}
