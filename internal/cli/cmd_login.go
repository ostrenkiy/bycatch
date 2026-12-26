package cli

import (
	"net/url"
	"strings"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/home/run"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:     "login",
		Summary:  "connect this computer to your account on a server",
		Help:     loginHelp,
		Unlisted: true,
		Flags: func(f *pflag.FlagSet) {
			f.String("name", "", "")
			f.Bool("no-browser", false, "")
		},
		Run: runLogin,
	})
	register(&Command{
		Name:     "logout",
		Summary:  "disconnect this computer from its server",
		Help:     logoutHelp,
		Unlisted: true,
		Run:      runLogout,
	})
}

const loginHelp = `usage: {cmd} login [ADDRESS] [--name NAME] [--no-browser]

Connects this computer to your account on a server, so that all your computers
have the same inboxes. ADDRESS is the page where you see your account. Your
browser opens there and asks for your yes; no key is shown or copied.
Without ADDRESS it says where this computer is connected.

  --name NAME    what your account page calls this computer (default: its name)
  --no-browser   print the page instead of opening it; open it on this computer

It waits up to 10 minutes for the yes, so an agent runs it in the background.
A computer has one connection: another login takes the place of the first.
Notes that are here already stay here until "{cmd} move" sends them.

{env:SERVER}, where it is set, comes before the connection; set to
nothing, it switches the connection off. For a session in a cloud, make a key
on your account page. "{cmd} logout" disconnects.
`

const logoutHelp = `usage: {cmd} logout

Disconnects this computer: the server takes its key back, and the key is
removed here. Notes on the server stay there. From then on this computer uses
its own inboxes again.
`

// loginResult is what login says with --json. It never has the key.
type loginResult struct {
	Connected bool   `json:"connected"`
	Server    string `json:"server,omitempty"`
	Account   string `json:"account,omitempty"`
	Name      string `json:"name,omitempty"`
	KeyLeft   string `json:"key_left,omitempty"` // the name of a key that the server could not take back
}

func resultOf(l *project.Login) loginResult {
	if l == nil {
		return loginResult{}
	}
	return loginResult{Connected: true, Server: l.Server, Account: l.People, Name: l.Name}
}

// whatGoes says what a server gets of a note, before the first one goes there.
const whatGoes = "A note goes there with its reason, the branch, the commit and the names of its files. The words of your chat stay here."

func runLogin(c *Context) error {
	address := ""
	if c.Args().More() {
		address = c.Args().take()
	}
	name := c.Str("name")
	if err := c.Err(); err != nil {
		return err
	}
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return err
	}
	was, wasErr := project.ReadLogin(dataDir)
	if address == "" {
		return loginState(c, was, wasErr)
	}
	l, left, err := loginConnect(c, dataDir, address, name)
	if err != nil {
		return err
	}
	if c.JSON {
		res := resultOf(l)
		res.KeyLeft = left
		return c.PrintJSON(res)
	}
	c.Printf("This computer is connected to %s as %q.\n", flat(l.People), flat(l.Name))
	c.Printf("%s\n", whatGoes)
	c.Printf("Each repository is asked about once on this computer before it uses your account. Your agent asks you, or run `%s` in it. `%s` lists all that wait, for one answer.\n", project.LetInCommand(), brand.Cmd("setup", "--projects"))
	if hasLocalNotes(dataDir) {
		c.Printf("Notes that were on this computer before are still here. `%s` counts them, and sends them to your account when you say so.\n", brand.Cmd("move"))
	}
	if left != "" {
		c.Printf("The key it had before could not be taken back: remove %q at %s.\n", flat(left), flat(was.People))
	}
	loginOverruled(c)
	if _, set := c.Env[project.EnvServer]; set {
		return nil // the list would be about another server
	}
	return setupAskWaiting(c, "")
}

// loginConnect asks for the yes in the browser and keeps the connection in place of the one before.
// left names a key that the server could not take back.
func loginConnect(c *Context, dataDir, address, name string) (l *project.Login, left string, err error) {
	was, _ := project.ReadLogin(dataDir) // one that cannot be read is replaced
	if !project.OwnDataDir(dataDir) {
		// Before anybody is asked for a yes that cannot be kept.
		return nil, "", api.Errorf(api.CodeRefused, "the data directory lies inside a repository, where a key must not be kept").
			Hint("set %s to an absolute path outside every repository", project.EnvDataDir)
	}
	if name == "" {
		name = strings.TrimSuffix(c.app.host().Name, ".local")
	}
	if name == "" {
		name = "computer"
	}
	if !strings.Contains(address, "://") {
		scheme := "https://"
		if u, err := url.Parse("http://" + address); err == nil && project.LoopbackHost(u.Hostname()) {
			scheme = "http://" // a server on this computer has no https of its own
		}
		address = scheme + address
	}
	l, err = client.Connect(c.Context(), address, cut60(name), func(page string) { loginShow(c, page) })
	if err != nil {
		return nil, "", err
	}
	if err := project.WriteLogin(dataDir, *l); err != nil {
		// A key that nobody has is taken back, or it stays in the person's list.
		client.Disconnect(c.Context(), l)
		return nil, "", err
	}
	if was != nil {
		if err := client.Disconnect(c.Context(), was); err != nil {
			left = was.Name
		}
	}
	return l, left, nil
}

// cut60 holds a name to what the server takes.
func cut60(s string) string {
	if r := []rune(s); len(r) > 60 {
		return string(r[:60])
	}
	return s
}

// loginShow goes to stderr, where it is seen at once and with --json as well.
func loginShow(c *Context, page string) {
	opened := false
	if !(c.Cmd.Name == "login" && c.Bool("no-browser")) && c.Env.Get("SSH_CONNECTION") == "" {
		browse := c.app.Browse
		if browse == nil {
			browse = run.Browse
		}
		opened = browse(page)
	}
	if opened {
		c.Stderr.Write([]byte("Your browser asks for your yes. If it did not open, open this page on this computer:\n"))
	} else {
		c.Stderr.Write([]byte("Open this page in a browser on this computer and say yes there:\n"))
	}
	c.Stderr.Write([]byte("  " + page + "\n"))
}

func loginState(c *Context, l *project.Login, err error) error {
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(resultOf(l))
	}
	if l == nil {
		c.Printf("This computer is not connected to an account.\n`%s` connects it. ADDRESS is the page where you see your account.\n", project.LoginCommand("ADDRESS"))
	} else {
		c.Printf("This computer is connected to %s as %q.\n", flat(l.People), flat(l.Name))
	}
	loginOverruled(c)
	return nil
}

// loginOverruled says that this shell does not use the connection.
func loginOverruled(c *Context) {
	if server, set := c.Env[project.EnvServer]; !set {
		return
	} else if server == "" {
		c.Printf("%s is set to nothing here, so this session uses the inboxes of this computer.\n", project.EnvServer)
	} else {
		c.Printf("%s is set here and comes first: take it out of your settings to use the account.\n", project.EnvServer)
	}
}

func hasLocalNotes(dataDir string) bool {
	names, _ := inboxesIn(dataDir)
	return len(names) > 0
}

func runLogout(c *Context) error {
	if err := c.Err(); err != nil {
		return err
	}
	dataDir, err := project.DataDir(c.Env, c.Dir)
	if err != nil {
		return err
	}
	l, readErr := project.ReadLogin(dataDir)
	if err := project.RemoveLogin(dataDir); err != nil {
		return err
	}
	var endErr error
	if l != nil {
		endErr = client.Disconnect(c.Context(), l)
	}
	if c.JSON {
		res := loginResult{}
		if endErr != nil {
			res.KeyLeft = l.Name
		}
		return c.PrintJSON(res)
	}
	switch {
	case readErr != nil:
		c.Printf("The connection could not be read and was removed. Take the key of this computer back on your account page.\n")
	case l == nil:
		c.Printf("This computer was not connected.\n")
	case endErr != nil:
		c.Printf("The key was removed from this computer, but the server could not be asked to take it back:\n%s\nRemove %q at %s.\n", flat(api.AsError(endErr).Message), flat(l.Name), flat(l.People))
	default:
		c.Printf("This computer is disconnected from %s, and its key was taken back.\n", flat(l.People))
	}
	loginOverruled(c)
	return nil
}
