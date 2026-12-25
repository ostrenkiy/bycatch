package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// From the security review of the merged product.

// A repository that is not attached can take an inbox that does not exist on this
// machine yet: the first session opened in it creates the inbox and attaches itself.
// The project file of a public repository names its inbox for anyone to copy, so a
// hostile repository opened before the real one (on a new machine, or right after the
// project adopted the tool) owns the name. The real repository is then refused, in
// words that give away nothing of the other repository, and its hint sends a person to
// init. init is where the person sees whose the inbox is: it names the repositories
// on the record and attaches nothing until it is run with --join. Before, init attached
// at once, and from then on every session of the hostile repository read and wrote the
// inbox the real one uses.
func TestReviewSecInitNamesTheOwnersBeforeItJoins(t *testing.T) {
	b := newAttachBed(t)
	owner := filepath.Join(b.theirs, ".git")
	// The hostile repository's session starts first: its hook creates the inbox, and
	// its session plants a note in it.
	if r := b.hook(hookStart, b.theirs); r.Code != api.ExitOK || strings.Contains(r.Stdout, "unavailable") {
		t.Fatalf("session-start in the first repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.in(b.theirs, "add", "Planted before the owner came", "--why", "x"); r.Code != api.ExitOK {
		t.Fatalf("add in the first repository: exit %d\n%s", r.Code, r.Stderr)
	}
	r := b.in(b.mine, "prime")
	if r.Code != api.ExitRefused || !strings.Contains(r.Stderr, "`"+brand.Cmd("init")+"` in "+b.mine) {
		t.Fatalf("prime in the real repository: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}

	// The hint, followed: the person is shown whose inbox it is, and nothing is joined.
	asked := b.in(b.mine, "init")
	if asked.Code != api.ExitRefused || !strings.Contains(asked.Stderr, owner) || !strings.Contains(asked.Stderr, "`"+brand.Cmd("init", "--join")+"`") {
		t.Errorf("init in the real repository: exit %d, want %d and the repository the inbox belongs to (%s):\n%s", asked.Code, api.ExitRefused, owner, asked.Stderr)
	}
	if strings.Contains(asked.Stdout+asked.Stderr, "Planted") {
		t.Errorf("init shows what the inbox holds before it was joined:\n%s%s", asked.Stdout, asked.Stderr)
	}
	if got := b.record(t); got != owner+"\n" {
		t.Errorf("init without --join changed the record: %q", got)
	}
	if r := b.in(b.mine, "prime"); r.Code != api.ExitRefused {
		t.Errorf("prime after init without --join: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}

	// The other way out, as the second hint has it: a name of its own.
	if err := os.WriteFile(filepath.Join(b.mine, brand.ProjectFile()), []byte("project = \"myshop-41c0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := b.in(b.mine, "init"); r.Code != api.ExitOK {
		t.Fatalf("init under a name of its own: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	if r := b.in(b.mine, "prime"); r.Code != api.ExitOK || strings.Contains(r.Stdout, "Planted") {
		t.Errorf("prime under a name of its own: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
}

// The test clock is a seam of the test harness, and the production binary honours it.
// The variable names any file. When the file holds anything but a number, the error
// names the file and does not repeat what is in it: a credentials file named there is
// not printed into the terminal or the agent's context.
func TestReviewSecTestClockRepeatsAnyFile(t *testing.T) {
	x := newTestCLI(t)
	secret := filepath.Join(x.Dir, "credentials")
	if err := os.WriteFile(secret, []byte("[default]\naws_secret_access_key = wJalrXUtnFEMI\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	x.Env[project.EnvClockFile] = secret
	var stdout, stderr lockedBuffer
	app := x.app([]string{"prime"}, &stdout, &stderr)
	app.Clock = nil // as in the binary: the clock comes from the environment
	code := app.Run(context.Background())
	out := stdout.String() + stderr.String()
	if strings.Contains(out, "wJalrXUtnFEMI") || strings.Contains(out, "aws_secret") || strings.Contains(out, "[default]") {
		t.Errorf("the content of the file the test clock names is printed:\n%s", out)
	}
	if code != api.ExitUsage || !strings.Contains(out, "the test clock cannot be read") || !strings.Contains(out, secret) || !strings.Contains(out, project.EnvClockFile) {
		t.Errorf("exit %d, want %d and an error that names the file and the variable:\n%s", code, api.ExitUsage, out)
	}
}
