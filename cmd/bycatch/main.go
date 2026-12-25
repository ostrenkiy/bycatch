// Command Bycatch is an inbox for what coding agent sessions leave behind.
package main

import (
	"os"

	"github.com/ostrenkiy/bycatch/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Environ()))
}
