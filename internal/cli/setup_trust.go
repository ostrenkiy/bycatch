package cli

import (
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// setupTrust changes the list of trusted addresses.
func setupTrust(c *Context, remove bool) error {
	var addresses []string
	for _, raw := range c.Strs("trust") {
		address := project.TrustAddress(raw)
		if address == "" {
			return usagef("%s is not an address that repositories are cloned from", quote(raw)).
				Hint("give it as git.example.org/ann/site, or as `git clone` takes it").
				Hint("git.example.org/ann/* stands for all of one owner; a whole host cannot be trusted").
				Hint("=PROJECT behind it allows that project only, by its name in %s", brand.ProjectFile())
		}
		addresses = append(addresses, address)
	}
	dir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return err
	}
	if !project.OwnDataDir(dir) {
		return setupNoPlace(dir)
	}
	change := project.Trust
	if remove {
		change = project.Untrust
	}
	changed, err := change(dir, addresses)
	if err != nil {
		return api.Errorf(api.CodeConflict, "cannot write into the data directory %s: %v", flat(dir), err).
			Hint("make it writable, or set %s to another directory outside every repository", project.EnvDataDir)
	}
	list := project.Trusted(dir)
	if c.JSON {
		return c.PrintJSON(struct {
			Trusted []string `json:"trusted"`
			Changed bool     `json:"changed"`
			File    string   `json:"file"`
		}{append([]string{}, list...), changed, project.TrustedPath(dir)})
	}
	if len(list) == 0 {
		c.Printf("No address is trusted on this computer: each repository is asked about.\n")
		return nil
	}
	c.Printf("Repositories cloned from here may use their project, without being asked about:\n")
	var t table
	open := false
	for _, entry := range list {
		address, name, tied := strings.Cut(entry, "=")
		if !tied {
			name, open = "any project they name", true
		}
		t.add(address, name)
	}
	c.Printf("%s", loopIndent(t.String(), "  "))
	if open {
		c.Printf("Safer is one project each, since a pull request can change the name: ADDRESS=PROJECT\n")
	}
	c.Printf("Take one back: %s\n", brand.Cmd("setup", "--trust", "ADDRESS", "--remove"))
	return nil
}

func setupNoPlace(dir string) error {
	return api.Errorf(api.CodeUsage, "the data directory %s lies inside a repository, which could so bring an answer of its own along", quote(flat(dir))).
		Hint("set %s to an absolute path outside every repository", project.EnvDataDir)
}
