// Package mcpserver is the bootstrap every category server shares: flags, configuration, the
// MCP server, read tools with audit and secret removal, and the stdio or HTTP transport.
//
// Write tools are registered with Write, which exists only in builds with the dcwrite tag
// (write.go). A `-ro` binary is built without the tag, so it cannot even compile a write tool.
package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/monobilisim/system-management-skills/core/audit"
	"github.com/monobilisim/system-management-skills/core/config"
	"github.com/monobilisim/system-management-skills/core/guard"
	"github.com/monobilisim/system-management-skills/core/secretguard"
)

// Version is set at build time: -ldflags "-X github.com/monobilisim/system-management-skills/core/mcpserver.Version=1.2.3".
var Version = "dev"

// Text is a tool answer that is already text (an export file, a rendered report). It is sent
// as it is: the tool must have removed secrets from it itself.
type Text string

// Handler runs one tool call and returns a value that encodes to JSON, or Text.
type Handler[In any] func(ctx context.Context, req *mcp.CallToolRequest, in In) (any, error)

// Server is one category server.
type Server struct {
	// Name is the category, such as "zabbix". The MCP implementation name adds "-ro" for the
	// read-only variant.
	Name string
	// MCP is the underlying SDK server.
	MCP *mcp.Server
	// SecretField marks extra secret fields of the category (beyond secretguard's lists). It
	// may be nil.
	SecretField func(obj map[string]any, key string) bool

	common  config.Common
	audit   *audit.Logger
	confirm *guard.Confirmer
	logger  *slog.Logger
}

// ImplementationName is the name a client sees: "<category>-ro" or "<category>".
func ImplementationName(category string) string {
	if Variant == VariantReadOnly {
		return category + "-ro"
	}
	return category
}

// New builds a server for category with the shared configuration.
func New(category, instructions string, common config.Common) (*Server, error) {
	common.Defaults()
	if err := common.Validate(); err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	auditLog, err := audit.Open(common.Audit.Path, category, Variant, Version)
	if err != nil {
		return nil, err
	}
	name := ImplementationName(category)
	if Variant == VariantReadOnly {
		instructions += "\n\nThis is the read-only variant (" + name + "): it has no tool that changes anything."
	} else {
		instructions += "\n\nThis is the full variant (" + name + "): write tools ask the person to confirm before they run."
	}
	instructions += " No tool returns a secret (passwords, keys, tokens): such values appear as \"" + secretguard.Removed + "\"."
	m := mcp.NewServer(&mcp.Implementation{Name: name, Title: name, Version: Version}, &mcp.ServerOptions{
		Instructions: instructions,
		Logger:       logger,
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: true}},
	})
	return &Server{Name: category, MCP: m, common: common, audit: auditLog, confirm: guard.New(), logger: logger}, nil
}

// Logger is the server's logger (standard error).
func (s *Server) Logger() *slog.Logger { return s.logger }

// Read registers a read tool. It is marked readOnlyHint true and destructiveHint false; its
// answer passes through secret removal and the response size limit; every call is audited.
// target names the system the call reads, for the audit log; it may be nil.
func Read[In any](s *Server, t *mcp.Tool, target func(In) string, h Handler[In]) {
	tool := *t
	ann := mcp.ToolAnnotations{}
	if t.Annotations != nil {
		ann = *t.Annotations
	}
	ann.ReadOnlyHint = true
	ann.DestructiveHint = new(false)
	ann.IdempotentHint = true
	tool.Annotations = &ann
	mcp.AddTool(s.MCP, &tool, func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		return callTyped(ctx, s, req, in, false, target, h), nil, nil
	})
}

// callTyped runs h with timeout, audit, secret removal and the size limit.
func callTyped[In any](ctx context.Context, s *Server, req *mcp.CallToolRequest, in In, write bool, target func(In) string, h Handler[In]) *mcp.CallToolResult {
	start := time.Now()
	ctx, cancel := context.WithTimeout(ctx, s.common.Server.ToolTimeout.Duration)
	defer cancel()
	entry := audit.Entry{Tool: req.Params.Name, Write: write, Arguments: req.Params.Arguments}
	if req.Session != nil {
		entry.Session = req.Session.ID()
	}
	if target != nil {
		entry.Target = target(in)
	}
	v, err := h(ctx, req, in)
	entry.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("the call took longer than %s and was stopped", s.common.Server.ToolTimeout.Duration)
		}
		entry.Outcome, entry.Error = audit.Error, err.Error()
		s.audit.Log(entry)
		return errorResult(err.Error())
	}
	if r, ok := v.(*mcp.CallToolResult); ok {
		entry.Outcome = audit.OK
		switch {
		case r.InputRequests != nil:
			entry.Outcome = audit.Pending
		case r.IsError:
			entry.Outcome = audit.Declined
		}
		s.audit.Log(entry)
		return r
	}
	text, err := s.render(v)
	if err != nil {
		entry.Outcome, entry.Error = audit.Error, err.Error()
		s.audit.Log(entry)
		return errorResult(err.Error())
	}
	entry.Outcome = audit.OK
	s.audit.Log(entry)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// render encodes v, removes secrets, and cuts the text at response_max_chars.
func (s *Server) render(v any) (string, error) {
	var text string
	if t, ok := v.(Text); ok {
		text = string(t)
	} else {
		b, err := json.Marshal(v)
		if err != nil {
			return "", fmt.Errorf("encode answer: %w", err)
		}
		var generic any
		if err := json.Unmarshal(b, &generic); err != nil {
			return "", fmt.Errorf("encode answer: %w", err)
		}
		b, err = json.Marshal(secretguard.Redact(generic, s.SecretField))
		if err != nil {
			return "", fmt.Errorf("encode answer: %w", err)
		}
		text = string(b)
	}
	return Truncate(text, s.common.Server.ResponseMaxChars), nil
}

// Truncate cuts text at max characters and says so at the end.
func Truncate(text string, max int) string {
	total := utf8.RuneCountInString(text)
	if max <= 0 || total <= max {
		return text
	}
	cut := 0
	for i := range text {
		if cut == max {
			text = text[:i]
			break
		}
		cut++
	}
	return text + fmt.Sprintf("\n[TRUNCATED: showing %d of %d characters. Ask for less: fewer fields in output, a filter, or a limit.]", max, total)
}

func errorResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// Category is what a category main package hands to Main.
type Category struct {
	// Name, such as "zabbix".
	Name string
	// Instructions for the client: what the server does.
	Instructions string
	// Load reads the configuration file at path (empty when none was given) and returns the
	// shared sections. Without a file the server still starts and lists its tools; tools that
	// need a target then answer that the server is not configured.
	Load func(path string) (config.Common, error)
	// Register adds the tools.
	Register func(s *Server) error
}

// Main runs a category server: parses flags, loads the configuration, registers the tools and
// serves until SIGINT or SIGTERM. It exits the process.
func Main(c Category) {
	fs := flag.NewFlagSet(ImplementationName(c.Name), flag.ExitOnError)
	configPath := fs.String("config", os.Getenv(config.EnvPath), "configuration file (TOML); default $"+config.EnvPath)
	showVersion := fs.Bool("version", false, "print the version and exit")
	_ = fs.Parse(os.Args[1:])
	if *showVersion {
		fmt.Printf("%s %s (%s)\n", ImplementationName(c.Name), Version, Variant)
		return
	}
	if err := run(c, *configPath); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", ImplementationName(c.Name), err)
		os.Exit(1)
	}
}

func run(c Category, path string) error {
	common, err := c.Load(path)
	if err != nil {
		return err
	}
	s, err := New(c.Name, c.Instructions, common)
	if err != nil {
		return err
	}
	defer s.audit.Close()
	if err := c.Register(s); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return s.serve(ctx)
}
