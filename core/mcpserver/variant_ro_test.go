//go:build !dcwrite

package mcpserver

import "testing"

func TestReadOnlyName(t *testing.T) {
	if Variant != VariantReadOnly || ImplementationName("zabbix") != "zabbix-ro" {
		t.Fatalf("Variant = %q, name = %q", Variant, ImplementationName("zabbix"))
	}
}
