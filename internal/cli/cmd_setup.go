package cli

import (
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:     "setup",
		Unlisted: true,
		Summary:  "say on this computer which repositories may use their inbox",
		Help:     setupHelp,
		Flags: func(f *pflag.FlagSet) {
			f.Bool("here", false, "")
			f.StringArray("trust", nil, "")
			f.Bool("remove", false, "")
		},
		Run: runSetup,
	})
}

const setupHelp = `usage: {cmd} setup --here | --trust ADDRESS... [--remove]

Says on this computer which repositories may use the project they name. The
name is in a file that everybody can read, so a repository that somebody else
wrote can carry it too. Where {env:SERVER} is set, each one is therefore asked
about once. Its worktrees come with it; another clone is asked about again.

  --here           the repository you are in may use its project from now on,
                   and notes that waited for this go in. No file is changed
  --trust ADDRESS  for a new machine in a cloud, where nobody can be asked: what
                   is cloned from there may. HOST/ann/site, or HOST/ann/* for
                   all of one owner; repeatable. The remote named origin counts
  --remove         take that back. What the project holds stays

No harness is set up to run this without asking. {cmd} init in a repository
says yes to it as well.
example: {cmd} setup --trust git.example.org/ann/site
`

func runSetup(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	here, trust, remove := c.Bool("here"), c.Has("trust"), c.Bool("remove")
	if here == trust {
		return usagef("say which repositories are meant: the one you are in, or those of an address").
			Hint("%s", project.LetInCommand()).
			Hint("%s, for a machine in a cloud", brand.Cmd("setup", "--trust", "ADDRESS")).
			Hint("%s sets a repository up", brand.Cmd("init"))
	}
	switch {
	case trust:
		return setupTrust(c, remove)
	case remove:
		return setupLeave(c)
	}
	return setupHere(c)
}

// setupTrust changes the list of trusted addresses.
func setupTrust(c *Context, remove bool) error {
	var addresses []string
	for _, raw := range c.Strs("trust") {
		address := project.TrustAddress(raw)
		if address == "" {
			return usagef("%s is not an address that repositories are cloned from", quote(raw)).
				Hint("give it as git.example.org/ann/site, or as `git clone` takes it").
				Hint("git.example.org/ann/* stands for all of one owner; a whole host cannot be trusted")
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
	c.Printf("Repositories cloned from here may use the project they name, without being asked about:\n")
	for _, address := range list {
		c.Printf("  %s\n", address)
	}
	c.Printf("Take one back: %s\n", brand.Cmd("setup", "--trust", "ADDRESS", "--remove"))
	return nil
}

func setupNoPlace(dir string) error {
	return api.Errorf(api.CodeUsage, "the data directory %s lies inside a repository, which could so bring an answer of its own along", quote(flat(dir))).
		Hint("set %s to an absolute path outside every repository", project.EnvDataDir)
}

// setupProject is the project of the repository a person is in, and that repository.
func setupProject(c *Context) (cfg *project.Config, root string, err error) {
	if cfg, err = c.Config(); err != nil {
		return nil, "", err
	}
	if !project.OwnDataDir(cfg.DataDir) {
		return nil, "", setupNoPlace(cfg.DataDir)
	}
	if root, err = cfg.Repository(); err != nil {
		return nil, "", err
	}
	if root == "" {
		return nil, "", api.Errorf(api.CodeNotFound, "%s is not in a Git repository, and it is a repository that is let in", flat(c.Dir)).
			Hint("run it in the repository that is to use %s", cfg.Project)
	}
	return cfg, root, nil
}

// setupHereResult is what setup --here --json prints.
type setupHereResult struct {
	Project    string   `json:"project"`
	Repository string   `json:"repository"`
	LetIn      bool     `json:"let_in"`             // it was not in before
	Others     []string `json:"others,omitempty"`   // the other repositories here that are in
	Released   int      `json:"released,omitempty"` // notes that waited and are in now
}

// setupHere is a person's yes that the repository they are in may use the project it names.
func setupHere(c *Context) error {
	cfg, root, err := setupProject(c)
	if err != nil {
		return err
	}
	before, err := project.Attached(cfg.DataDir, cfg.Project)
	if err != nil {
		return err
	}
	res := setupHereResult{Project: cfg.Project, Repository: project.Place(root)}
	for _, other := range before {
		if !project.OnRecord([]string{root}, other) {
			res.Others = append(res.Others, project.Place(other))
		}
	}
	if res.LetIn, err = cfg.LetIn(); err != nil {
		return err
	}
	if res.Released, err = setupRelease(c, cfg); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	may := "may use"
	if !res.LetIn {
		may = "already may use"
	}
	c.Printf("This repository %s the project %s on this computer: %s\n", may, cfg.Project, flat(res.Repository))
	if len(res.Others) > 0 {
		c.Printf("So may %s.\n", initOwners(res.Others))
	}
	if res.Released > 0 {
		c.Printf("%s in the inbox now.\n", plural(res.Released, "note that waited is", "notes that waited are"))
	}
	c.Printf("Take it back: %s\n", brand.Cmd("setup", "--here", "--remove"))
	return nil
}

// setupRelease puts the notes into the inbox that waited for the repository to be let in.
func setupRelease(c *Context, cfg *project.Config) (int, error) {
	waits, err := heldDir(cfg)
	if err != nil || waits == "" || inbox.HeldNotes(waits) == 0 {
		return 0, err
	}
	l, err := c.LoopAt(cfg)
	if err != nil || l == nil {
		return 0, err
	}
	n, err := inbox.Release(c.Context(), waits, l.Buffer)
	if err != nil {
		e := api.AsError(err)
		return n, api.Errorf(e.Code, "the repository is let in, but %s could not go into the inbox yet: %s",
			plural(inbox.HeldNotes(waits), "note that waited", "notes that waited"), strings.TrimSpace(readPlain(e.Message))).
			Hint("nothing is lost: run `%s` again later", project.LetInCommand())
	}
	return n, nil
}

// setupLeave takes back the yes for one repository.
func setupLeave(c *Context) error {
	cfg, root, err := setupProject(c)
	if err != nil {
		return err
	}
	gone, err := project.Detach(cfg.DataDir, cfg.Project, root)
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(struct {
			Project    string `json:"project"`
			Repository string `json:"repository"`
			Removed    bool   `json:"removed"`
		}{cfg.Project, project.Place(root), gone})
	}
	if !gone {
		c.Printf("This repository was not let into the project %s on this computer, so nothing had to change.\n", cfg.Project)
		return nil
	}
	c.Printf("This repository may no longer use the project %s on this computer. What it holds stays.\n", cfg.Project)
	return nil
}
