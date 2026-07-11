package main

import "fmt"

// version, commit, and date are injected at build time via -ldflags
// (see scripts/build.sh). They stay at these defaults for `go run`/`go build`
// without ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func versionString() string {
	return fmt.Sprintf("dbdump %s (commit %s, built %s)", version, commit, date)
}
