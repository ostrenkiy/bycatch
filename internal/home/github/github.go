// Package github is the home that is the repository's GitHub Issues. Send makes one
// issue with the GitHub command-line program, run in the repository, and returns the
// address of the issue.
//
// An issue is made with `gh issue create`. That cannot give it a day, and finds out too
// late that a type is not there: when the issue has been made. So an issue that is to have
// a type or a day is made with `gh api` (typed.go).
//
// Going through `gh` keeps credentials out of this program: `gh` uses the sign-in the
// person already has, which also decides what can be reached, and it takes the
// repository from the directory it runs in, so no other repository is ever named.
//
// This is the one package of the binary that starts a process. Nothing that ships
// calls a model or the network by itself; what `gh` does is `gh`'s.
package github

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
)

// DefaultTimeout is how long a send waits for `gh` (Home.Timeout).
const DefaultTimeout = 30 * time.Second

// Home is the issues of the repository in Dir.
type Home struct {
	// Dir is the repository: `gh` is run there and works out which repository on
	// GitHub it belongs to.
	Dir string

	// Label is put on every new issue when it is set, for issues that wait for triage.
	// The label has to exist in the repository.
	Label string

	// Type is the type of every new issue when it is set, such as "Task". The repository
	// has to have it.
	Type string

	// LookAgain is after how many days somebody looks at the issue again. When it is set,
	// the date field DayField of a new issue holds that day, counted from the item's date.
	LookAgain int

	// bin is the program to run; empty means `gh`, looked up on PATH. Only this
	// package's tests set it, to a stand-in: nothing outside can choose what is run.
	bin string

	// Timeout is how long gh may take to make an issue, and once more how long for the
	// questions before it, where there are any; zero means DefaultTimeout.
	Timeout time.Duration
}

// Installed reports whether the GitHub command-line program is on PATH. It is looked for and
// not started, so whether somebody is signed in is not known.
func Installed() bool {
	_, err := exec.LookPath("gh")
	return err == nil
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
	bin := h.bin
	if bin == "" {
		bin = "gh"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", home.Unreached("the GitHub command-line program (%s) is not installed, or not on PATH", bin).
			Hint("install it from https://cli.github.com, sign in with `gh auth login`, then send the item again")
	}

	gh := program{path: path, dir: h.Dir, timeout: h.Timeout}
	if gh.timeout <= 0 {
		gh.timeout = DefaultTimeout
	}
	if h.Type != "" || h.LookAgain > 0 {
		return h.createTyped(ctx, gh, it)
	}
	return h.create(ctx, gh, it)
}

// lookFirst is the hint of a send that failed although the issue may be there.
const lookFirst = "look at the repository's issues before sending again: the issue may have been made"

// create makes an issue with `gh issue create`.
func (h *Home) create(ctx context.Context, gh program, it home.Item) (home.Pointer, error) {
	ctx, cancel := context.WithTimeout(ctx, gh.timeout)
	defer cancel()
	// The values go in as --name=value, so that a title that starts with a dash is a
	// title; nothing is passed through a shell.
	args := []string{"issue", "create", "--title=" + oneLine(it.Title), "--body=" + body(it)}
	if h.Label != "" {
		args = append(args, "--label="+h.Label)
	}
	out := gh.run(ctx, "", args...)
	switch {
	case out.cut != nil:
		return "", out.cut.Hint(lookFirst)
	case out.failed != nil:
		return "", failure(out.failed, out.stderr, h.Label)
	}
	if url := issueURL(out.stdout); url != "" {
		return home.Pointer(url), nil
	}
	return "", noAddress().Hint(lookFirst)
}

func noAddress() *home.Error {
	return home.Unreached("gh ended without the address of the issue it made")
}

// program is `gh`, ready to be run in the repository.
type program struct {
	path    string
	dir     string
	timeout time.Duration // for one call that makes something, or for the questions before it
}

// output is what came of one run of `gh`.
type output struct {
	stdout, stderr string
	failed         error       // set when gh ended by itself, and not well
	cut            *home.Error // set when gh was stopped from here: what it did is not known
}

// run runs `gh` once.
func (p program) run(ctx context.Context, stdin string, args ...string) output {
	cmd := exec.CommandContext(ctx, p.path, args...)
	cmd.Dir = p.dir
	// No terminal to ask on and no colours in what comes back, also where they are forced.
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "CLICOLOR=0", "CLICOLOR_FORCE=0", "GH_NO_UPDATE_NOTIFIER=1")
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	out := output{stdout: stdout.String(), stderr: stderr.String()}
	switch {
	case err == nil:
		// Done is done, also when the time ran out in the same moment.
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		out.cut = home.Unreached("gh did not answer within %s", p.timeout)
	case ctx.Err() != nil:
		out.cut = home.Unreached("the send was called off while gh was running")
	default:
		out.failed = err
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
	return b.String()
}

var address = regexp.MustCompile(`^https?://\S+$`)

// issueURL finds the address `gh issue create` prints when it has made the issue: the
// last line of its output that is an address.
func issueURL(out string) string {
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); address.MatchString(l) {
			return l
		}
	}
	return ""
}

// failure reads what a failed `gh` said and says which of the two it was: GitHub
// refused the issue, or it could not be reached. What cannot be told is taken for the
// second: nothing then says that the item is at fault, and the item stays where it is
// either way.
func failure(runErr error, stderr, label string) *home.Error {
	said := firstLine(stderr)
	low := strings.ToLower(stderr)
	exit := -1
	var ee *exec.ExitError
	if errors.As(runErr, &ee) {
		exit = ee.ExitCode()
	} else {
		return home.Unreached("gh could not be started: %v", runErr)
	}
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
	case strings.Contains(low, "label") && strings.Contains(low, "not found"):
		return with(home.Refuse("the repository has no label %q", label)).
			Hint("make the label in the repository, or take `label` out of the rules file")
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
	return with(home.Unreached("gh could not make the issue (exit %d)", exit))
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
