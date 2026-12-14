// Command check-readonly proves that a `-ro` server binary holds only read tools.
//
// Usage: check-readonly <category> <path to the <category>-ro binary>
//
// It starts the binary without a configuration, checks that the server calls itself
// "<category>-ro", lists every tool and fails when any tool is not marked readOnlyHint true
// and destructiveHint false. `just release` runs it before anything is built for release.
package main

import (
	"fmt"
	"os"

	"github.com/monobilisim/system-management-skills/core/internal/toollist"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: check-readonly <category> <binary>")
		os.Exit(2)
	}
	category, binary := os.Args[1], os.Args[2]
	res, err := toollist.List(binary)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check-readonly:", err)
		os.Exit(1)
	}
	failed := false
	if want := category + "-ro"; res.ServerName != want {
		fmt.Fprintf(os.Stderr, "check-readonly: server calls itself %q, want %q: this is not the read-only build\n", res.ServerName, want)
		failed = true
	}
	if len(res.Tools) == 0 {
		fmt.Fprintln(os.Stderr, "check-readonly: the server lists no tools")
		failed = true
	}
	for _, t := range res.Tools {
		if !toollist.ReadOnly(t) {
			fmt.Fprintf(os.Stderr, "check-readonly: %s is not marked read-only (readOnlyHint true, destructiveHint false)\n", t.Name)
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
	fmt.Printf("check-readonly: %s: %d tools, all read-only\n", res.ServerName, len(res.Tools))
}
