package cli

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// signInAt is the page where people sign in to the service that everybody shares. While it is empty
// there is none yet, and the setup does not ask about an account. `setup --login ADDRESS` works with
// any server that has accounts.
//
// The service is online since 26 December 2026. This stays empty until a copy of it was restored once and the
// owner wants to invite people: with the address in it, everybody who sets up the next release is asked.
var signInAt = ""

// setupAskAccount asks whether this computer shares an inbox with others, and returns where to sign in
// or nothing. Enter keeps everything on this computer.
func setupAskAccount(c *Context, place setup.Computer) (string, error) {
	if _, set := c.Env[project.EnvServer]; signInAt == "" || set || setupHasServer(c, place.DataDir) {
		return "", nil
	}
	fmt.Fprintf(c.Stderr, "\nDo you use more than one computer, or Claude or Codex in the cloud?\n"+
		"Sign in, and they share one inbox. Your notes then lie on a server (%s),\n"+
		"each with its reason, the branch, the commit and the names of its files. The words of your chat stay here.\n"+
		"For now it takes people who were invited.\n"+
		"Type \"yes\" to sign in in your browser, or press Enter to keep them on this computer.\n", flat(signInAt))
	in := c.lines()
	for try := 0; try < initTries; try++ {
		fmt.Fprint(c.Stderr, "> ")
		line, err := in.next()
		if err == errNoAnswer {
			return "", nil
		} else if err != nil {
			return "", err
		}
		switch strings.ToLower(strings.TrimRight(line, ".! ")) {
		case "y", "yes":
			return signInAt, nil
		case "", "n", "no", "later":
			return "", nil
		}
		fmt.Fprint(c.Stderr, "Type \"yes\", or press Enter.\n")
	}
	return "", nil
}

// setupAccount signs in, and says what came of it.
func setupAccount(c *Context, place setup.Computer, address string) (said string, err error) {
	l, left, err := loginConnect(c, place.DataDir, address, "")
	if err != nil {
		e := api.AsError(err)
		out := api.Errorf(e.Code, "the computer is set up, but it is not signed in: %s", strings.TrimSpace(readPlain(e.Message)))
		for _, hint := range e.Hints {
			out = out.Hint("%s", readPlain(hint))
		}
		return "", out.Hint("sign in later: `%s`", project.LoginCommand(address))
	}
	said = fmt.Sprintf("Signed in at %s. This computer is called %q there.", flat(l.People), flat(l.Name))
	said += "\n" + whatGoes
	if hasLocalNotes(place.DataDir) {
		said += "\nNotes that were here before stay here until `" + brand.Cmd("move") + "` sends them."
	}
	if left != "" {
		said += fmt.Sprintf("\nThe key it had before could not be taken back: remove %q on your account page.", flat(left))
	}
	return said, nil
}
