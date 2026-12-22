// Package github is the home that is the repository's GitHub Issues. Send makes one
// issue with the GitHub command-line program, `gh issue create`, run in the repository,
// and returns the address of the issue.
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

// DefaultTimeout is how long a send waits for `gh`.
const DefaultTimeout = 30 * time.Second

// Home is the issues of the repository in Dir.
type Home struct {
	// Dir is the repository: `gh` is run there and works out which repository on
	// GitHub it belongs to.
	Dir string

	// Label is put on every new issue when it is set, for issues that wait for triage.
	// The label has to exist in the repository.
	Label string

	// bin is the program to run; empty means `gh`, looked up on PATH. Only this
	// package's tests set it, to a stand-in: nothing outside can choose what is run.
	bin string

	// Timeout is how long a send may take; zero means DefaultTimeout.
	Timeout time.Duration
}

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

	timeout := h.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// The values go in as --name=value, so that a title that starts with a dash is a
	// title; nothing is passed through a shell.
	args := []string{"issue", "create", "--title=" + oneLine(it.Title), "--body=" + body(it)}
	if h.Label != "" {
		args = append(args, "--label="+h.Label)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = h.Dir
	// No terminal to ask on and no colours in what comes back.
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "CLICOLOR=0", "GH_NO_UPDATE_NOTIFIER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = 2 * time.Second

	runErr := cmd.Run()
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", home.Unreached("gh did not answer within %s", timeout).
				Hint("look at the repository's issues before sending again: the issue may have been made")
		}
		return "", home.Unreached("the send was called off while gh was running").
			Hint("look at the repository's issues before sending again: the issue may have been made")
	}
	if runErr != nil {
		return "", failure(runErr, stderr.String(), h.Label)
	}
	if url := issueURL(stdout.String()); url != "" {
		return home.Pointer(url), nil
	}
	return "", home.Unreached("gh ended without the address of the issue it made").
		Hint("look at the repository's issues before sending again: the issue may have been made")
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
	case contains(low, "not a git repository", "no git remotes", "none of the git remotes", "no known github host", "unable to determine"):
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
