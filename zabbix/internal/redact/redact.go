// Package redact removes the Zabbix secrets that secretguard's field names do not catch.
//
// secretguard already removes fields such as passwd, tls_psk, community, authpassphrase,
// privpassphrase, ipmi_password, ssl_key_password, password, privatekey, token. This package
// adds what Zabbix stores under generic names:
//
//   - the value of a secret (type 1) or vault (type 2) user macro, also "SECRET_TEXT" and
//     "VAULT" in exports;
//   - the value of every name/value pair: webhook media type parameters, script item
//     parameters, web scenario headers and variables. Any of them may carry a token.
package redact

import (
	"encoding/json"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/monobilisim/system-management-skills/core/secretguard"
)

// SecretField reports whether key of obj holds a Zabbix secret. It plugs into
// secretguard.Redact and mcpserver.Server.SecretField.
func SecretField(obj map[string]any, key string) bool {
	if key != "value" {
		return false
	}
	if _, ok := obj["macro"]; ok {
		return secretMacroType(fmt.Sprint(obj["type"]))
	}
	return isNameValuePair(len(obj), func(k string) bool { _, ok := obj[k]; return ok })
}

func secretMacroType(t string) bool {
	switch strings.ToUpper(t) {
	case "1", "2", "SECRET_TEXT", "VAULT":
		return true
	}
	return false
}

// isNameValuePair: an object of exactly "name" and "value" (exports may add nothing else).
func isNameValuePair(size int, has func(string) bool) bool {
	return size == 2 && has("name") && has("value")
}

// Node removes secrets from a YAML (or JSON) document tree in place. Exports go through it
// before they leave the server.
func Node(n *yaml.Node) {
	switch n.Kind {
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, c := range n.Content {
			Node(c)
		}
	case yaml.MappingNode:
		keys := map[string]*yaml.Node{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			keys[n.Content[i].Value] = n.Content[i+1]
		}
		macroType := ""
		_, isMacro := keys["macro"]
		if t, ok := keys["type"]; ok && isMacro {
			macroType = t.Value
		}
		if isMacro && keys["type"] == nil {
			// Exports leave out the default type (text); nothing to remove.
			macroType = "0"
		}
		pair := isNameValuePair(len(keys), func(k string) bool { _, ok := keys[k]; return ok })
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, val := n.Content[i].Value, n.Content[i+1]
			secret := secretguard.IsSecretKey(key) ||
				(key == "value" && isMacro && secretMacroType(macroType)) ||
				(key == "value" && pair)
			if secret && val.Kind == yaml.ScalarNode && val.Value != "" {
				*val = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: secretguard.Removed}
				continue
			}
			if secret && val.Kind != yaml.ScalarNode {
				*val = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: secretguard.Removed}
				continue
			}
			Node(val)
		}
	}
}

// Export removes secrets from a Zabbix export in JSON and returns it in format "yaml" or
// "json". The export is parsed as YAML (JSON is YAML), so the key order of Zabbix stays.
func Export(jsonExport string, format string) (string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(jsonExport), &doc); err != nil {
		return "", fmt.Errorf("read export: %w", err)
	}
	Node(&doc)
	switch format {
	case "json":
		var b strings.Builder
		if err := writeJSON(&b, &doc); err != nil {
			return "", err
		}
		return b.String(), nil
	case "yaml":
		blockStyle(&doc)
		var b strings.Builder
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(&doc); err != nil {
			return "", err
		}
		if err := enc.Close(); err != nil {
			return "", err
		}
		return b.String(), nil
	}
	return "", fmt.Errorf("format %q: use yaml or json", format)
}

// blockStyle drops the flow style JSON brings, so the YAML reads like a Zabbix YAML export.
func blockStyle(n *yaml.Node) {
	if n.Kind != yaml.ScalarNode {
		n.Style = 0
	} else if n.Style == yaml.DoubleQuotedStyle {
		n.Style = 0
	}
	for _, c := range n.Content {
		blockStyle(c)
	}
}

// writeJSON writes the tree as compact JSON in its own key order.
func writeJSON(b *strings.Builder, n *yaml.Node) error {
	switch n.Kind {
	case yaml.DocumentNode:
		if len(n.Content) == 0 {
			b.WriteString("null")
			return nil
		}
		return writeJSON(b, n.Content[0])
	case yaml.MappingNode:
		b.WriteByte('{')
		for i := 0; i+1 < len(n.Content); i += 2 {
			if i > 0 {
				b.WriteByte(',')
			}
			k, _ := json.Marshal(n.Content[i].Value)
			b.Write(k)
			b.WriteByte(':')
			if err := writeJSON(b, n.Content[i+1]); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	case yaml.SequenceNode:
		b.WriteByte('[')
		for i, c := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			if err := writeJSON(b, c); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case yaml.ScalarNode:
		switch n.Tag {
		case "!!int", "!!float", "!!bool":
			b.WriteString(n.Value)
		case "!!null":
			b.WriteString("null")
		default:
			v, _ := json.Marshal(n.Value)
			b.Write(v)
		}
	default:
		return fmt.Errorf("export: unexpected YAML node kind %d", n.Kind)
	}
	return nil
}
