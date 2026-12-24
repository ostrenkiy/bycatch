package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/home/hometest"
	"github.com/ostrenkiy/tq/internal/home/run"
)

// The adapter is tested against a stand-in for `gh` (the plan: "Tested against a
// stand-in gh built by the test"). The stand-in is this test binary itself: started with
// the variables below it does what `gh issue create` does, as far as the adapter can
// see, and runs no test. So the tests need neither GitHub nor a Go toolchain, and never
// reach the `gh` that may be installed on the machine. What it does for an issue with a
// type or a day is in typed_test.go.
const (
	standinState = "GH_STANDIN_STATE" // a directory: the issues the stand-in has made
	standinMode  = "GH_STANDIN_MODE"  // how it behaves
)

func TestMain(m *testing.M) {
	if state := os.Getenv(standinState); state != "" {
		os.Exit(standin(state, os.Getenv(standinMode), os.Args[1:]))
	}
	os.Exit(m.Run())
}

func standin(state, mode string, args []string) int {
	fail := func(code int, said string) int {
		fmt.Fprintln(os.Stderr, said)
		return code
	}
	if err := standinNote(state, args); err != nil {
		return fail(1, err.Error())
	}
	switch mode {
	case "offline":
		return fail(1, "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com")
	case "noauth":
		return fail(4, "To get started with GitHub CLI, please run:  gh auth login\nAlternatively, populate the GH_TOKEN environment variable with a GitHub API authentication token.")
	case "elsewhere":
		return fail(1, "none of the git remotes configured for this repository point to a known GitHub host. To tell gh about a new GitHub host, please use `gh auth login`")
	case "nolabel":
		return fail(1, "could not add label: 'triage' not found")
	case "noissues":
		return fail(1, "the 'example/repo' repository has disabled issues")
	case "invalid":
		return fail(1, "HTTP 422: Validation Failed (https://api.github.com/repos/example/repo/issues)")
	case "gone":
		return fail(1, "HTTP 410: Gone (https://api.github.com/graphql)")
	case "garbled":
		return fail(1, "HTTP 400: Problems parsing JSON (https://api.github.com/graphql)")
	case "oldserver":
		return fail(1, "GraphQL: Field 'issueTypes' doesn't exist on type 'Repository'")
	case "norepo":
		return fail(1, "failed to run git: fatal: not a git repository (or any of the parent directories): .git")
	case "other":
		return fail(1, "\nsomething nobody foresaw.\nand a second line")
	case "silent":
		return 0
	case "slow":
		time.Sleep(20 * time.Second)
		return 0
	}
	// A real gh would ask on the terminal for what is missing; the adapter has to rule
	// that out.
	if os.Getenv("GH_PROMPT_DISABLED") == "" {
		return fail(1, "the stand-in was started without GH_PROMPT_DISABLED")
	}
	if len(args) > 1 && (args[0] == "browse" || args[0] == "api") {
		return standinTyped(state, args)
	}
	if len(args) < 4 || args[0] != "issue" || args[1] != "create" {
		return fail(1, "the stand-in knows `issue create`, `browse` and `api` only, got: "+strings.Join(args, " "))
	}
	var title, body, label string
	for _, a := range args[2:] {
		switch {
		case strings.HasPrefix(a, "--title="):
			title = strings.TrimPrefix(a, "--title=")
		case strings.HasPrefix(a, "--body="):
			body = strings.TrimPrefix(a, "--body=")
		case strings.HasPrefix(a, "--label="):
			label = strings.TrimPrefix(a, "--label=")
		default:
			return fail(1, "unknown argument: "+a)
		}
	}
	if title == "" || body == "" {
		return fail(1, "title and body are required when not running interactively")
	}
	n, err := standinMake(state, title, body, label, "")
	if err != nil {
		return fail(1, err.Error())
	}
	fmt.Fprint(os.Stderr, "\nCreating issue in example/repo\n\n")
	fmt.Printf("https://github.com/example/repo/issues/%d\n", n)
	return 0
}

// standinMake keeps an issue under the next number and returns the number. typed is what
// only an issue with a type or a day has.
func standinMake(state, title, body, label, typed string) (int, error) {
	cwd, _ := os.Getwd()
	for n := 1; ; n++ {
		f, err := os.OpenFile(filepath.Join(state, strconv.Itoa(n)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		fmt.Fprintf(f, "%s\n-----\n%s\n-----\n%s\n-----\n%s\n-----\n%s\n", title, body, label, cwd, typed)
		return n, f.Close()
	}
}

// standinNote writes down that the stand-in was called, and with what.
func standinNote(state string, args []string) error {
	line, err := json.Marshal(args)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(state, "calls"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}

// world is one repository with a stand-in gh that keeps its issues in a directory.
type world struct {
	t     *testing.T
	state string
	home  *Home
}

func newWorld(t *testing.T, mode string) *world {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, state: t.TempDir(), home: &Home{Dir: t.TempDir(), Run: run.For(self), bin: self}}
	t.Setenv(standinState, w.state)
	t.Setenv(standinMode, mode)
	return w
}

// issue is one issue the stand-in made.
type issue struct{ title, body, label, cwd, typed string }

func (w *world) issues() []issue {
	w.t.Helper()
	all, err := standinIssues(w.state)
	if err != nil {
		w.t.Fatal(err)
	}
	return all
}

func standinIssues(state string) ([]issue, error) {
	var out []issue
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(state, strconv.Itoa(n)))
		if err != nil {
			return out, nil
		}
		parts := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n-----\n")
		if len(parts) != 5 {
			return nil, fmt.Errorf("issue %d is not as the stand-in writes it: %q", n, data)
		}
		out = append(out, issue{parts[0], parts[1], parts[2], parts[3], parts[4]})
	}
}

// calls returns every run of the stand-in so far, as the arguments it got.
func (w *world) calls() [][]string {
	w.t.Helper()
	data, err := os.ReadFile(filepath.Join(w.state, "calls"))
	if err != nil && !os.IsNotExist(err) {
		w.t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var args []string
		if line == "" {
			continue
		}
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, args)
	}
	return out
}

var issueNumber = regexp.MustCompile(`^https://github\.com/example/repo/issues/(\d+)$`)

func (w *world) at(p home.Pointer) issue {
	w.t.Helper()
	m := issueNumber.FindStringSubmatch(string(p))
	if m == nil {
		w.t.Fatalf("the pointer %q is not the address of an issue", p)
	}
	n, _ := strconv.Atoi(m[1])
	all := w.issues()
	if n < 1 || n > len(all) {
		w.t.Fatalf("the pointer %q leads to no issue; there are %d", p, len(all))
	}
	return all[n-1]
}

func task() home.Item {
	return home.Item{
		Kind: "task", Title: "Fix the flaky login test", Why: "It fails about one run in ten.\nSeen on CI since Monday.",
		Owner: "ana", Date: hometest.Day, DoneWhen: "50 runs pass", NeedsDoneWhen: true,
	}
}

var ctx = context.Background()

// "Done when" 4 of the handoff: "both the GitHub Issues adapter and the Markdown adapter
// pass it."
func TestHoldsToTheContract(t *testing.T) {
	worlds := map[home.Home]*world{}
	make := func(mode string) func(t *testing.T) home.Home {
		return func(t *testing.T) home.Home {
			w := newWorld(t, mode)
			worlds[w.home] = w
			return w.home
		}
	}
	hometest.Run(t, hometest.Subject{
		Together: Adapter.Together,
		New:      make("ok"),
		Item:     task,
		Read: func(t *testing.T, h home.Home, p home.Pointer) string {
			is := worlds[h].at(p)
			return is.title + "\n" + is.body
		},
		Entries:     func(t *testing.T, h home.Home) int { return len(worlds[h].issues()) },
		Unreachable: make("offline"),
	})
}

func TestTheIssue(t *testing.T) {
	w := newWorld(t, "ok")
	w.home.Label = "triage"
	it := task()
	it.Title = "-race flag breaks the build"
	p, err := w.home.Send(ctx, it)
	if err != nil {
		t.Fatal(err)
	}
	if p != "https://github.com/example/repo/issues/1" {
		t.Errorf("pointer %q", p)
	}
	got := w.at(p)
	if got.title != "-race flag breaks the build" || got.label != "triage" {
		t.Errorf("the issue: %+v", got)
	}
	want := "It fails about one run in ten.\nSeen on CI since Monday.\n\n**Done when**\n\n50 runs pass\n\nOwner: ana · sorted 2026-12-22 · kind: task\n"
	if got.body != want {
		t.Errorf("the body:\n%q\nwant\n%q", got.body, want)
	}
	// gh ran in the repository, which is how it knows where the issue goes.
	a, _ := filepath.EvalSymlinks(got.cwd)
	b, _ := filepath.EvalSymlinks(w.home.Dir)
	if a == "" || !sameDir(a, b) {
		t.Errorf("gh ran in %s, want the repository %s", got.cwd, w.home.Dir)
	}

	// Without a label none is passed, and an item that needs no done-when has no such part.
	w.home.Label = ""
	plain := task()
	plain.DoneWhen, plain.NeedsDoneWhen = "", false
	p, err = w.home.Send(ctx, plain)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.at(p); got.label != "" || strings.Contains(got.body, "Done when") {
		t.Errorf("the second issue: %+v", got)
	}
}

func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// Scenario 4: "GitHub cannot be reached. The send fails with a clear message". And the
// contract: an error says whether the home refused the item or could not be reached.
func TestWhatAFailedGhMeans(t *testing.T) {
	for mode, want := range map[string]struct {
		cause home.Cause
		says  string
		hint  string
	}{
		"offline": {home.Unreachable, "gh could not make the issue (exit 1): error connecting to api.github.com", ""},
		"noauth":  {home.Unreachable, "gh is not signed in to GitHub: To get started with GitHub CLI, please run: gh auth login", "gh auth login"},
		"norepo":  {home.Unreachable, "gh finds no GitHub repository for this directory: failed to run git: fatal: not a git repository", "gh repo view"},
		// A repository on GitLab, say: signing in is no way on, though gh speaks of it.
		"elsewhere": {home.Unreachable, "none of the Git remotes of this repository is on a GitHub server that gh knows", "choose another home"},
		"other":     {home.Unreachable, "gh could not make the issue (exit 1): something nobody foresaw", ""},
		"silent":    {home.Unreachable, "gh ended without the address of the issue it made", "look at the repository's issues"},
		"nolabel":   {home.Refused, `the repository has no label "triage": could not add label: 'triage' not found`, "make the label"},
		"noissues":  {home.Refused, "the repository does not take issues: the 'example/repo' repository has disabled issues", ""},
		"invalid":   {home.Refused, "GitHub did not take the issue: HTTP 422: Validation Failed", ""},
		// What the calls for a type or a day tell apart is not told apart here.
		"gone":      {home.Unreachable, "gh could not make the issue (exit 1): HTTP 410: Gone", ""},
		"garbled":   {home.Unreachable, "gh could not make the issue (exit 1): HTTP 400: Problems parsing JSON", ""},
		"oldserver": {home.Unreachable, "gh could not make the issue (exit 1): GraphQL: Field 'issueTypes' doesn't exist", ""},
	} {
		w := newWorld(t, mode)
		w.home.Label = "triage"
		p, err := w.home.Send(ctx, task())
		e := home.AsError(err)
		if err == nil || p != "" {
			t.Errorf("%s: the send returned %q, %v", mode, p, err)
			continue
		}
		if e.Cause != want.cause || !strings.HasPrefix(e.Message, want.says) {
			t.Errorf("%s: %s: %q\nwant %s: %q…", mode, e.Cause, e.Message, want.cause, want.says)
		}
		if strings.ContainsAny(e.Message, "\r\n") {
			t.Errorf("%s: the message runs over several lines: %q", mode, e.Message)
		}
		if want.hint != "" && !strings.Contains(strings.Join(e.Hints, "\n"), want.hint) {
			t.Errorf("%s: no hint says %q: %q", mode, want.hint, e.Hints)
		}
		if n := len(w.issues()); n != 0 {
			t.Errorf("%s: %d issues were made", mode, n)
		}
	}
}

func TestGhThatIsNotInstalled(t *testing.T) {
	// A PATH with nothing on it: whatever gh the machine has is out of reach of the test.
	t.Setenv("PATH", t.TempDir())
	_, err := (&Home{Dir: t.TempDir()}).Send(ctx, task())
	e := home.AsError(err)
	if !home.IsUnreachable(err) || !strings.Contains(e.Message, "(gh) is not installed, or not on PATH") || len(e.Hints) == 0 {
		t.Errorf("without gh: %+v", e)
	}
	// The shape of the item is still checked first.
	it := task()
	it.Owner = ""
	if _, err := (&Home{Dir: t.TempDir()}).Send(ctx, it); !home.IsRefused(err) {
		t.Errorf("an item without an owner, without gh: %v", err)
	}
}

func TestGhThatDoesNotAnswer(t *testing.T) {
	w := newWorld(t, "slow")
	w.home.Timeout = 300 * time.Millisecond
	begin := time.Now()
	_, err := w.home.Send(ctx, task())
	if !home.IsUnreachable(err) || !strings.Contains(err.Error(), "gh did not answer within 300ms") {
		t.Errorf("a gh that hangs: %v", err)
	}
	if took := time.Since(begin); took > 10*time.Second {
		t.Errorf("the send took %v with a timeout of 300ms", took)
	}
}

func TestIssueURL(t *testing.T) {
	for out, want := range map[string]string{
		"https://github.com/o/r/issues/7\n":                                "https://github.com/o/r/issues/7",
		"Creating issue in o/r\r\n\r\nhttps://github.com/o/r/issues/7\r\n": "https://github.com/o/r/issues/7",
		"warning: something\nhttps://ghe.example.test/o/r/issues/12":       "https://ghe.example.test/o/r/issues/12",
		"":                           "",
		"created issue 7":            "",
		"see https://example.test x": "",
	} {
		if got := issueURL(out); got != want {
			t.Errorf("issueURL(%q) = %q, want %q", out, got, want)
		}
	}
}
