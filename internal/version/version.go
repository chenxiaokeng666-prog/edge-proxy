// Package version identifies the running build.
package version

import (
	"fmt"
	"io"
)

// Version is set by scripts/release/build.sh.
var Version = "dev"

// PrintIfRequested handles the -version argument of a command. It returns whether
// the version was printed and the command should exit.
func PrintIfRequested(args []string, out io.Writer) bool {
	if len(args) != 1 || args[0] != "-version" && args[0] != "--version" {
		return false
	}
	_, _ = fmt.Fprintln(out, Version)
	return true
}
