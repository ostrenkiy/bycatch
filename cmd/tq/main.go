// Command tq is a shared backlog for coding agents that outlives any single session.
package main

import (
	"os"

	"github.com/ostrenkiy/tq/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Environ()))
}
