package cli

import (
	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// notBuilt is the Run of a command that is registered but not written yet. It goes
// away with the last placeholder.
func notBuilt(c *Context) error {
	return api.Errorf(api.CodeInternal, "the %s command is not built yet", c.Cmd.Name).
		Hint("this build of %s was made before the command was written: use a newer build", brand.Name)
}
