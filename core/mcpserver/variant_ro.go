//go:build !dcwrite

package mcpserver

// Variant is "ro": this binary was built without the dcwrite tag and holds no write tool.
const Variant = VariantReadOnly
