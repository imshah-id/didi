package cli

import (
	"runtime/debug"
	"strings"
)

// Version is the version the binary reports. A release build sets it with
//
//	go build -ldflags "-X github.com/phbpx/didi/internal/cli.Version=1.2.3"
//
// Without that, a binary installed with `go install module@version` (or
// built inside a checkout) reports what the Go toolchain recorded for the
// main module; "dev" is what is left when it recorded nothing.
var Version = "dev"

func init() {
	if Version != "dev" {
		return
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		if v := bi.Main.Version; v != "" && v != "(devel)" {
			Version = strings.TrimPrefix(v, "v")
		}
	}
}
