package cli

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:     "move",
		Summary:  "take the notes of one inbox to another, such as your account",
		Help:     moveHelp,
		Unlisted: true,
		Flags: func(f *pflag.FlagSet) {
			f.String("from", placeHere, "")
			f.String("to", placeAccount, "")
			f.Bool("yes", false, "")
		},
		Run: runMove,
	})
}

const (
	placeHere    = "here"
	placeAccount = "account"
	placeServer  = "server"
)

const moveHelp = `usage: {cmd} move [PROJECT ...] [--from PLACE] [--to PLACE] [--yes]

Takes notes from one place to another as they are: with their numbers, their
answers and where they went. Without --yes it only counts them, so that a
person can say yes first.

  --from PLACE   where the notes are (default: here)
  --to PLACE     where they go (default: account)
  --yes          move them

PLACE is one of these:
  here      the inboxes on this computer
  account   where "{cmd} login" connected this computer
  server    the server in {env:SERVER}
  a folder  an unpacked download of your account, or a data directory

Without PROJECT it takes every project that this computer or the folder has.
Nothing is deleted: the notes stay where they were as well. Run it again
at any time, and only what is new goes over. A note whose number is taken gets
another one and says which it had. The words of a chat that a note has here
do not go to an account or a server.
`

// place is somewhere that has inboxes, one for each project.
type place struct {
	key   string // tells it from another place
	name  string // as it is said to a person
	names func() ([]string, error)
	open  func(project string) (buffer.Buffer, error)
	// server says that it is on a server, where words of a chat don't go.
	server bool
}

type (
	moveResult struct {
		From     string      `json:"from"`
		To       string      `json:"to"`
		Moved    bool        `json:"moved"` // false: they were only counted
		Projects []moveCount `json:"projects"`
	}
	moveCount struct {
		Project  string     `json:"project"`
		Notes    int        `json:"notes"`
		Unsorted int        `json:"unsorted"`
		New      *int       `json:"new,omitempty"` // how many were not there yet; only once they are moved
		Error    *api.Error `json:"error,omitempty"`
	}
)

func runMove(c *Context) error {
	var names []string
	for c.Args().More() {
		names = append(names, c.Args().take())
	}
	if err := c.Err(); err != nil {
		return err
	}
	for _, name := range names {
		if !project.ValidName(name) {
			return usagef("%q cannot name a project", name)
		}
	}
	from, err := movePlace(c, "from", c.Str("from"))
	if err != nil {
		return err
	}
	to, err := movePlace(c, "to", c.Str("to"))
	if err != nil {
		return err
	}
	if from.key == to.key {
		return usagef("the notes would go from %s to the same place", from.name)
	}
	if len(names) == 0 {
		if names, err = from.names(); err != nil {
			return err
		}
	}

	res := moveResult{From: from.name, To: to.name, Moved: c.Bool("yes"), Projects: []moveCount{}}
	var failed error
	for _, name := range names {
		n, err := moveOne(c, from, to, name)
		if err != nil {
			// The others go on: a repeat brings what is missing.
			e := api.AsError(err)
			n.Error, failed = e, e
		}
		if n.Notes > 0 || err != nil {
			res.Projects = append(res.Projects, n)
		}
	}
	if c.JSON {
		if err := c.PrintJSON(res); err != nil {
			return err
		}
		return failed
	}
	moveSay(c, res, len(names))
	return failed
}

func moveOne(c *Context, from, to place, name string) (moveCount, error) {
	n := moveCount{Project: name}
	src, err := from.open(name)
	if err != nil {
		return n, err
	}
	defer src.Close()
	all, err := buffer.All(c.Context(), src)
	if err != nil {
		return n, err
	}
	n.Notes = len(all)
	for _, w := range all {
		if w.Item.Open() {
			n.Unsorted++
		}
	}
	if !c.Bool("yes") || len(all) == 0 {
		return n, nil
	}
	if to.server {
		for i := range all {
			all[i].Item.Origin.Lines = ""
			if all[i].Copy != nil {
				all[i].Copy.Item.Origin.Lines = ""
			}
		}
	}
	dst, err := to.open(name)
	if err != nil {
		return n, err
	}
	defer dst.Close()
	fresh, err := buffer.PutAll(c.Context(), all, dst)
	n.New = &fresh
	return n, err
}

func moveSay(c *Context, res moveResult, looked int) {
	notes, unsorted, fresh, failed := 0, 0, 0, 0
	for _, n := range res.Projects {
		notes, unsorted = notes+n.Notes, unsorted+n.Unsorted
		if n.New != nil {
			fresh += *n.New
		}
		if n.Error != nil {
			failed++
		}
	}
	switch {
	case looked == 0:
		c.Printf("No project is known for %s. Name the projects: `%s`\n", res.From, brand.Cmd("move", "PROJECT"))
		return
	case len(res.Projects) == 0:
		c.Printf("There are no notes in %s.\n", res.From)
		return
	case !res.Moved:
		c.Printf("%s in %s, %d unsorted. They would go to %s. Nothing is moved yet.\n", plural(notes, "note", "notes"), res.From, unsorted, res.To)
	case failed == 0:
		c.Printf("%s are in %s now, %d of them new there. They are still in %s as well.\n", plural(notes, "note", "notes"), res.To, fresh, res.From)
	default:
		c.Printf("Not everything went to %s. What is missing goes over when you run this again.\n", res.To)
	}
	const most = 12 // the whole fits on a screen
	for i, n := range res.Projects {
		if i == most {
			c.Printf("  and %d more projects\n", len(res.Projects)-most)
			break
		}
		if n.Error != nil {
			c.Printf("  %s  not moved: %s\n", flat(n.Project), flat(n.Error.Message))
			continue
		}
		c.Printf("  %s  %s, %d unsorted\n", flat(n.Project), plural(n.Notes, "note", "notes"), n.Unsorted)
	}
	if !res.Moved {
		c.Printf("After a person's yes, the same command with --yes moves them.\n")
	}
}

// movePlace finds a place by what was typed.
func movePlace(c *Context, flag, typed string) (place, error) {
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return place{}, err
	}
	switch typed {
	case placeHere:
		return folder(dataDir, "the inboxes of this computer"), nil
	case placeAccount:
		l, err := project.ReadLogin(dataDir)
		if err != nil {
			return place{}, err
		}
		if l == nil {
			return place{}, usagef("this computer is not connected to an account").
				Hint("connect it first: `%s`", project.LoginCommand("ADDRESS"))
		}
		return c.serverPlace(dataDir, "your account at "+host(l.People), l.Server, l.Key, l.People)
	case placeServer:
		server := c.Env.Get(project.EnvServer)
		if server == "" {
			return place{}, usagef("%s names no server", project.EnvServer).
				Hint("set it and %s as the sessions on this computer have them", project.EnvToken)
		}
		if server, err = project.CleanServerURL(server, project.EnvServer); err != nil {
			return place{}, err
		}
		return c.serverPlace(dataDir, "the server "+host(server), server, c.Env.Get(project.EnvToken), "")
	}
	dir := c.Path(typed)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return place{}, usagef("--%s is %q, and there is no such folder", flag, typed).
			Hint("say %s, %s, %s or a folder that is there", placeHere, placeAccount, placeServer)
	}
	// The download of an account has the inboxes one folder further down.
	if below := filepath.Join(dir, "projects"); !hasInbox(dir, "projects") {
		if info, err := os.Stat(below); err == nil && info.IsDir() {
			dir = below
		}
	}
	return folder(dir, "the folder "+typed), nil
}

func host(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

func folder(dir, name string) place {
	return place{key: dir, name: name,
		names: func() ([]string, error) { return inboxesIn(dir) },
		open: func(name string) (buffer.Buffer, error) {
			return buffer.Open(buffer.Path(project.StoreDir(dir, name))), nil
		}}
}

// serverPlace is a server with the projects that this computer has a folder for: a server does not
// say which it has. Notes that still wait here for this server go in before anything is read.
func (c *Context) serverPlace(dataDir, name, server, key, people string) (place, error) {
	// Every inbox of a person goes through here at once, so nothing asks whether one
	// repository may use one of them: the person who types this may.
	meta, err := project.Identity(c.Env, "move", c.app.host())
	if err != nil {
		return place{}, err
	}
	return place{key: server, name: name, server: true,
		names: func() ([]string, error) { return projectsIn(dataDir, func(string) bool { return true }) },
		open: func(name string) (buffer.Buffer, error) {
			cl, err := client.New(client.Config{Project: name, Meta: meta, Server: server, Token: key, People: people})
			if err != nil {
				return nil, err
			}
			return inbox.Shared(cl, inbox.Dir(project.StoreDir(dataDir, name), server)), nil
		}}, nil
}

func inboxesIn(dir string) ([]string, error) {
	return projectsIn(dir, func(name string) bool { return hasInbox(dir, name) })
}

func hasInbox(dir, name string) bool {
	_, err := os.Stat(buffer.Path(project.StoreDir(dir, name)))
	return err == nil
}

func projectsIn(dir string, has func(string) bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, api.Errorf(api.CodeUnavailable, "%s cannot be read", dir)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && project.ValidName(e.Name()) && has(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, nil
}
