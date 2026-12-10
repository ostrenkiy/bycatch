// Command tq is a shared backlog for coding agents that outlives any single session.
package main

import (
	"fmt"
	"os"

	"github.com/ostrenkiy/tq/internal/brand"
)

func main() {
	fmt.Fprintf(os.Stderr, "%s: not built yet\n", brand.Name)
	os.Exit(1)
}
