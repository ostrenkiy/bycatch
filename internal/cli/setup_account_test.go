package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// The whole way in one run: where tasks go, the sign-in, and which repositories use the account.
func TestSetupSignsIn(t *testing.T) {
	p := newPeople(t)
	signInAt = p.URL
	t.Cleanup(func() { signInAt = "" })
	d := newDesk(t, "app", "blog")
	delete(d.Env, project.EnvServer)
	delete(d.Env, project.EnvToken)
	d.Browse = yes(t)

	d.Stdin = "\n\n" // no account
	if r := d.run("setup"); r.Code != 0 || !strings.Contains(r.Stderr, "more than one computer") || !strings.Contains(r.Stderr, "invited") || strings.Contains(r.Stdout, "Signed in") || len(p.keys) != 0 {
		t.Errorf("%+v", r)
	}
	d.Stdin = "\nperhaps\nyes\nyes\n"
	r := d.run("setup")
	if r.Code != 0 || !strings.Contains(r.Stdout, "Signed in at "+p.URL) || !strings.Contains(r.Stdout, "2 repositories use their inbox now") {
		t.Errorf("%+v", r)
	}
	if strings.Contains(r.Stdout+r.Stderr, "bycatch_k") {
		t.Errorf("the key was shown: %+v", r)
	}
	d.Stdin = "\n" // it is signed in, so nobody asks again
	if r := d.run("setup"); r.Code != 0 || strings.Contains(r.Stderr, "more than one computer") {
		t.Errorf("%+v", r)
	}
}

// While the service has no address nobody is asked, and a server of one's own is named by hand.
func TestSetupWithAnAccountElsewhere(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.OnPath, x.Stdin = true, "\n"
	if r := x.run("setup"); r.Code != 0 || strings.Contains(r.Stderr, "more than one computer") {
		t.Errorf("%+v", r)
	}
	p := newPeople(t)
	x.Browse = yes(t)
	x.Interactive, x.Host.Terminal = false, false
	if r := x.run("setup", "--login", p.URL, "--json"); r.Code != 0 || !strings.Contains(r.Stdout, `"account"`) {
		t.Errorf("%+v", r)
	}
	if r := x.run("setup", "--here", "--login", p.URL); r.Code == 0 {
		t.Errorf("%+v", r)
	}
	x.Env[project.EnvServer] = "https://inbox.example"
	if r := x.run("setup", "--login", p.URL); r.Code == 0 || !strings.Contains(r.Stderr, "comes before an account") {
		t.Errorf("%+v", r)
	}
}

// A sign-in that fails leaves the computer set up, and says how to go on.
func TestSetupWhenTheSignInFails(t *testing.T) {
	x, home := newSetupCLI(t)
	x.OnPath = true
	x.Interactive, x.Host.Terminal = false, false
	p := newPeople(t)
	address := p.URL
	p.Close()
	r := x.run("setup", "--login", address)
	if r.Code == 0 || !strings.Contains(r.Stdout, "This computer is set up.") || !strings.Contains(r.Stderr, "not signed in") || !strings.Contains(r.Stderr, "bycatch login "+address) {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Error(err)
	}
}
