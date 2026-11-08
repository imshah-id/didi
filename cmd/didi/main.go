// Command didi is the local CLI and MCP server for Didi.
package main

import (
	"os"

	"github.com/phbpx/didi/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
