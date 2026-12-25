// Package github is the home that is the repository's GitHub Issues. Send makes one
// issue with the GitHub command-line program, run in the repository, and returns the
// address of the issue.
//
// Every issue is made with `gh api`, after the repository was asked what it has (typed.go).
// `gh issue create` cannot give an issue a day, finds out too late that a type is not there,
// asks nothing that would show an issue whose answer was lost, and does not work in the
// cloud sessions of Claude, which let nobody use GraphQL.
//
// Going through `gh` keeps credentials out of this program: `gh` uses the sign-in the
// person already has, which also decides what can be reached, and it takes the
// repository from the directory it runs in, so no other repository is ever named.
//
// The package starts nothing by itself: it is handed a runner that runs `gh` (package run).
package github

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// DefaultTimeout is how long a send waits for `gh` (Home.Timeout).
const DefaultTimeout = 30 * time.Second

// Home is the issues of the repository in Dir.
type Home struct {
	// Dir is the repository: `gh` is run there and works out which repository on
	// GitHub it belongs to.
	Dir string

	// OwnOnly refuses a repository that the person may not change (home.Place.OwnOnly).
	OwnOnly bool

	// Label is put on every new issue when it is set, for issues that wait for triage.
	// The label has to exist in the repository.
	Label string

	// Type is the type of every new issue when it is set, such as "Task". The repository
	// has to have it.
	Type string

	// LookAgain is after how many days somebody looks at the issue again. When it is set,
	// the date field DayField of a new issue holds that day, counted from the item's date.
	LookAgain int

	// WaitsLabel is the label of issues that a person has to decide about, when it is set.
	WaitsLabel string

	// Run starts `gh`.
	Run home.Runner

	// bin is the program to run; empty means `gh`, looked up on PATH. Only this
	// package's tests set it, to a stand-in: nothing outside can choose what is run.
	bin string

	// Timeout is how long gh may take to make an issue, and once more how long for the
	// questions before it, where there are any; zero means DefaultTimeout.
	Timeout time.Duration
}

// Safety implements home.Home: an issue is on GitHub, whatever happens here.
func (h *Home) Safety() home.Safety { return home.OnArrival }

// Send implements home.Home.
func (h *Home) Send(ctx context.Context, it home.Item) (home.Pointer, error) {
	if err := home.Check(it); err != nil {
		return "", err
	}
	if err := home.Reachable(ctx); err != nil {
		return "", err
	}
	gh, err := h.program()
	if err != nil {
		return "", err
	}
	return h.create(ctx, gh, it)
}

func noAddress() *home.Error {
	return home.Unreached("gh ended without the address of the issue it made")
}

// program is `gh`, ready to be run in the repository.
type program struct {
	runner  home.Runner
	name    string
	dir     string
	timeout time.Duration // for one call that makes something, or for the questions before it
}

// output is what came of one run of `gh`.
type output struct {
	stdout, stderr string
	exit           int         // how gh ended by itself; 0 when it went well
	unrun          error       // set when gh could not be run
	cut            *home.Error // set when gh was stopped from here: what it did is not known
}

// failed says that gh ended by itself, and not well, or did not run.
func (o output) failed() bool { return o.unrun != nil || o.exit != 0 }

// run runs `gh` once.
func (p program) run(ctx context.Context, stdin string, args ...string) output {
	ran, err := p.runner.Run(ctx, home.Call{
		Program: p.name, Args: args, Dir: p.dir, Stdin: stdin,
		// No terminal to ask on and no colours in what comes back, also where they are forced.
		Env: []string{"GH_PROMPT_DISABLED=1", "NO_COLOR=1", "CLICOLOR=0", "CLICOLOR_FORCE=0", "GH_NO_UPDATE_NOTIFIER=1"},
	})
	out := output{stdout: ran.Stdout, stderr: ran.Stderr}
	switch {
	case err == nil && ran.Exit == 0:
		// Done is done, also when the time ran out in the same moment.
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		out.cut = home.Unreached("gh did not answer within %s", p.timeout)
	case ctx.Err() != nil:
		out.cut = home.Unreached("the send was called off while gh was running")
	default:
		out.exit, out.unrun = ran.Exit, err
	}
	return out
}

// body is the text of the issue: the reason, how to tell that it is done, and a last
// line with the owner and the day.
func body(it home.Item) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(it.Why) + "\n")
	if done := strings.TrimSpace(it.DoneWhen); done != "" {
		b.WriteString("\n**Done when**\n\n" + done + "\n")
	}
	b.WriteString("\nOwner: " + oneLine(it.Owner) + " · sorted " + it.Day() + " · kind: " + oneLine(it.Kind) + "\n")
	if it.PartOf != "" {
		// After the line with the owner, so that a repeated send still finds the issue (apart).
		b.WriteString("\nPart of " + oneLine(it.PartOf) + "\n")
	}
	if it.Noticed != "" {
		b.WriteString("\n" + oneLine(it.Noticed) + "\n")
	}
	return b.String()
}

var address = regexp.MustCompile(`^https?://\S+$`)

// failure reads what a failed `gh` said and says which of the two it was: GitHub
// refused the issue, or it could not be reached. What cannot be told is taken for the
// second: nothing then says that the item is at fault, and the item stays where it is
// either way.
func failure(out output, stderr string) *home.Error {
	if out.unrun != nil {
		return home.Unreached("gh could not be started: %v", out.unrun)
	}
	exit := out.exit
	said := firstLine(stderr)
	low := strings.ToLower(stderr)
	with := func(e *home.Error) *home.Error {
		if said != "" {
			e.Message += ": " + said
		}
		return e
	}
	switch {
	case contains(low, "none of the git remotes"):
		// gh adds here how to sign in to another server, which is no way on for a
		// repository that is on GitLab: so its own words are left out.
		return home.Unreached("none of the Git remotes of this repository is on a GitHub server that gh knows").
			Hint("for a repository on another host, choose another home: change `home` of the kind in the rules file").
			Hint("for a GitHub server of a company, a person signs in with `gh auth login --hostname HOST`")
	case contains(low, "issues are disabled", "has disabled issues", "disabled issues"):
		return with(home.Refuse("the repository does not take issues"))
	case contains(low, "http 422", "validation failed", "unprocessable"):
		return with(home.Refuse("GitHub did not take the issue"))
	case exit == 4 || contains(low, "gh auth login", "not logged in", "authentication", "bad credentials", "http 401"):
		return with(home.Unreached("gh is not signed in to GitHub")).
			Hint("a person signs in with `gh auth login`; then send the item again")
	case contains(low, "not a git repository", "no git remotes", "no known github host", "unable to determine"):
		return with(home.Unreached("gh finds no GitHub repository for this directory")).
			Hint("the repository needs a remote on GitHub; `gh repo view` shows what gh sees")
	}
	return with(home.Unreached("gh failed (exit %d)", exit))
}

func contains(s string, any ...string) bool {
	for _, a := range any {
		if strings.Contains(s, a) {
			return true
		}
	}
	return false
}

// firstLine is the first line of what a program said that says something, on one line
// and not longer than a message bears.
func firstLine(s string) string {
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = oneLine(l); l != "" {
			if r := []rune(l); len(r) > 300 {
				l = string(r[:300]) + "…"
			}
			return strings.TrimRight(l, ".")
		}
	}
	return ""
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
