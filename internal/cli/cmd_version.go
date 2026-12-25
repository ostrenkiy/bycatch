package cli

import (
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
)

func init() {
	register(&Command{
		Name:     "version",
		Unlisted: true,
		Summary:  "print the version of this binary and of the store schema",
		Help:     versionHelp,
		Run:      runVersion,
	})
}

const versionHelp = `usage: {cmd} version

Prints the version of this binary and the version of the store schema it reads
and writes. It needs no project and touches no store.

When a command fails against a server in a way that looks like a mismatch,
compare this on both machines.
`

func runVersion(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	res := api.VersionResult{Name: brand.Name, Version: Version, Schema: client.SchemaVersion()}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s %s (schema %d)\n", res.Name, res.Version, res.Schema)
	return nil
}
