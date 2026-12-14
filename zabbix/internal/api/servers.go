package api

import (
	"fmt"
	"slices"
	"strings"
)

// Servers holds every configured Zabbix server.
type Servers struct {
	clients []*Client // default first, then by name
	byName  map[string]*Client
}

// NewServers builds clients for every section. An empty map gives a Servers that answers
// ErrNotConfigured.
func NewServers(cfgs map[string]ServerConfig) (*Servers, error) {
	s := &Servers{byName: map[string]*Client{}}
	names := make([]string, 0, len(cfgs))
	defaultName := ""
	for name, cfg := range cfgs {
		names = append(names, name)
		if cfg.Default {
			if defaultName != "" {
				return nil, fmt.Errorf("[zabbix.%s] and [zabbix.%s] are both default", defaultName, name)
			}
			defaultName = name
		}
	}
	slices.Sort(names)
	if defaultName != "" {
		names = slices.DeleteFunc(names, func(n string) bool { return n == defaultName })
		names = append([]string{defaultName}, names...)
	}
	for _, name := range names {
		c, err := NewClient(name, cfgs[name])
		if err != nil {
			return nil, err
		}
		s.add(c)
	}
	return s, nil
}

// NewTestServers wraps ready clients, the first being the default.
func NewTestServers(clients ...*Client) *Servers {
	s := &Servers{byName: map[string]*Client{}}
	for _, c := range clients {
		s.add(c)
	}
	return s
}

func (s *Servers) add(c *Client) {
	s.clients = append(s.clients, c)
	s.byName[c.Name] = c
}

// All returns every client, default first.
func (s *Servers) All() []*Client { return s.clients }

// Get returns the named client, or the default for "".
func (s *Servers) Get(name string) (*Client, error) {
	if len(s.clients) == 0 {
		return nil, ErrNotConfigured
	}
	if name == "" {
		return s.clients[0], nil
	}
	if c, ok := s.byName[name]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("unknown Zabbix server %q. Available: %s", name, strings.Join(s.Names(), ", "))
}

// Names lists the server names, default first.
func (s *Servers) Names() []string {
	out := make([]string, len(s.clients))
	for i, c := range s.clients {
		out[i] = c.Name
	}
	return out
}

// Describe is the description of the "server" parameter of every tool.
func (s *Servers) Describe() string {
	if len(s.clients) == 0 {
		return "Zabbix server to query. None is configured yet."
	}
	return fmt.Sprintf("Zabbix server to query. Available: %s. Defaults to '%s' if omitted.",
		strings.Join(s.Names(), ", "), s.clients[0].Name)
}
