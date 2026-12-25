package cli

import (
	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:     "version",
		Unlisted: true,
		Summary:  "print the version of this binary and of the inbox format",
		Help:     versionHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("latest", false, "")
			f.String("notice", "", "")
		},
		Run: runVersion,
	})
}

const versionHelp = `usage: {cmd} version [--latest | --notice on|off]

Prints the version of this binary and the version of the inbox format it
reads and writes. It needs no project and touches no inbox.

When a command fails against a server in a way that looks like a mismatch,
compare this on both machines.

  --latest         asks the download page whether there is a newer version, and
                   says how to update this one
  --notice on|off  whether a session may start with a word about a new version.
                   With a server the word comes with its answers. Without one
                   the download page is asked, once a day at most
`

func runVersion(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	switch {
	case c.Has("latest") && c.Has("notice"):
		return usagef("--latest asks now, and --notice is a setting: give one")
	case c.Has("notice"):
		return versionNotice(c, c.Str("notice"))
	case c.Bool("latest"):
		return versionLatest(c)
	}
	res := api.VersionResult{Name: brand.Name, Version: Version, Schema: buffer.SchemaVersion}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s %s (inbox format %d)\n", res.Name, res.Version, res.Schema)
	return nil
}

// versionNotice switches the word about a new version off or on for this computer.
func versionNotice(c *Context, what string) error {
	if what != "on" && what != "off" {
		return usagef("--notice takes on or off, not %s", quote(what))
	}
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return err
	}
	s := readNewer(dataDir)
	s.Off = what == "off"
	if err := s.write(dataDir); err != nil {
		return setupDataFailure(dataDir, err)
	}
	if c.JSON {
		return c.PrintJSON(map[string]bool{"notice": !s.Off})
	}
	if s.Off {
		c.Printf("Nothing is asked or said about new versions on this computer any more. `%s` asks once.\n", brand.Cmd("version", "--latest"))
	} else {
		c.Printf("A session says once when there is a new version.\n")
	}
	return nil
}

func versionLatest(c *Context) error {
	newest, err := c.askNewest(c.Context(), checkTimeout)
	if err != nil {
		return err
	}
	newer, how := newerThan(newest, Version), newerCommand(c)
	if c.JSON {
		return c.PrintJSON(map[string]any{"version": Version, "newest": newest, "newer": newer, "update": how})
	}
	switch {
	case !client.Released(Version):
		c.Printf("The newest version is %s. This one is %s, which is no release, so the two are not compared.\n", newest, Version)
	case !newer:
		c.Printf("%s is the newest version.\n", Version)
	case how == "":
		c.Printf("%s is out, and this is %s. Update it the way it was installed: %s\n", newest, Version, newerWhere())
	default:
		c.Printf("%s is out, and this is %s. This updates it, then restart your agent:\n  %s\n", newest, Version, how)
	}
	return nil
}
