package scenario

// The stand-in for `gh`.
//
// A task goes home through three calls of `gh`: the built binary looks the program up on
// PATH and runs it in the repository root. No test may reach the real one, which may be
// installed and signed in on the machine that runs the tests. So this package's test
// binary is also a `gh`, as the one of internal/home/github is: before any test runs,
// TestMain puts a copy of it, under that name, into a directory of its own, and that
// directory first on the PATH of the test process, which is the PATH every process of a
// test gets. That this holds is checked and not agreed:
//
//   - TestMain looks `gh` up the way the binary does, and runs no test unless what it
//     finds is the stand-in.
//   - The stand-in writes every call down. A test sends a task through loopGh.send,
//     which fails the test unless the stand-in is what ran.
//   - A test that sends a task and has set no stand-in up (loopGhFor) gets no issue, and
//     the whole run fails at its end, also where the test took the failed send for the
//     one it wanted.
//
// The calls ask which repository it is, ask what that has, and make the issue. The stand-in
// answers for a repository that has types and a date field; loop_gh_typed_test.go is the test
// that needs those.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// What a test tells the stand-in, through the environment of the actor that sends.
const (
	loopGhState = "GH_STANDIN_STATE" // a directory: the calls of this test
	loopGhMode  = "GH_STANDIN_MODE"  // how it behaves; without it, it makes the issue
)

// loopGhOffline is the mode in which GitHub cannot be reached.
const loopGhOffline = "offline"

// loopGhBody is the file with the description of the stand-in's issue 900, which was there
// before the test.
const loopGhBody = "body-900"

// loopGhStray is the directory, beside the stand-in, of the calls no test has asked for.
const loopGhStray = "stray"

// loopGhRepository is what GitHub says about the stand-in's repository, when it is asked
// what an issue can be given there.
const loopGhRepository = `{"data":{"repository":{"nameWithOwner":"example/repo","viewerPermission":"WRITE","issues":{"nodes":[]},` +
	`"issueTypes":{"nodes":[{"name":"Task","isEnabled":true},{"name":"Idea","isEnabled":true}]},` +
	`"issueFields":{"nodes":[{"name":"Look again on","fullDatabaseId":"51875199"}]}}}}`

// loopGhCall is one run of the stand-in, as it wrote it down.
type loopGhCall struct {
	Args  []string `json:"args"`
	Dir   string   `json:"dir"`             // where it ran
	Stdin string   `json:"stdin,omitempty"` // the issue, where it does not stand in the arguments
	URL   string   `json:"url,omitempty"`   // the issue it made, if it made one
}

// loopGhMain is what TestMain does. In a process that was started as `gh` it is the
// stand-in; otherwise it runs the tests with the stand-in in place. It returns the exit
// code.
//
// The name of the file decides, and not a variable: a `gh` that was started without the
// variables must not take itself for the test binary and run every test again.
func loopGhMain(run func() int) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "the stand-in for gh:", err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	if strings.TrimSuffix(filepath.Base(self), ".exe") == "gh" {
		return loopGhStandin(filepath.Dir(self), os.Args[1:])
	}

	dir, err := loopGhInstall(self)
	if dir != "" {
		defer os.RemoveAll(dir)
	}
	if err != nil {
		return fail(err)
	}
	code := run()
	stray, err := loopGhRead(filepath.Join(dir, loopGhStray))
	if err != nil {
		return fail(err)
	}
	for _, c := range stray {
		code = fail(fmt.Errorf("a test sent a task without loopGhFor: gh %q in %s", c.Args, c.Dir))
	}
	return code
}

// loopGhInstall puts the stand-in first on PATH and returns the directory it is in.
func loopGhInstall(self string) (dir string, err error) {
	// Named like the directories the harness builds into, with the process id in the same
	// place: what a run that is killed leaves behind, the harness's next one removes.
	dir, err = os.MkdirTemp("", brand.Name+"-test-bin-"+strconv.Itoa(os.Getpid())+"-gh-")
	if err != nil {
		return "", err
	}
	if err := os.Mkdir(filepath.Join(dir, loopGhStray), 0o755); err != nil {
		return dir, err
	}
	program, err := os.ReadFile(self)
	if err != nil {
		return dir, err
	}
	gh := filepath.Join(dir, "gh")
	if runtime.GOOS == "windows" {
		gh += ".exe"
	}
	if err := os.WriteFile(gh, program, 0o755); err != nil {
		return dir, err
	}
	if err := os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		return dir, err
	}
	found, err := exec.LookPath("gh")
	if err != nil {
		return dir, err
	}
	if !loopSameFile(found, gh) {
		return dir, fmt.Errorf("gh on PATH is %s, and it has to be %s", found, gh)
	}
	return dir, nil
}

// loopGhStandin answers the three calls that make an issue, as far as the binary can see, and
// writes each down. home is the
// directory the stand-in is in.
func loopGhStandin(home string, args []string) int {
	fail := func(said any) int {
		fmt.Fprintln(os.Stderr, said)
		return 1
	}
	state, mode := os.Getenv(loopGhState), os.Getenv(loopGhMode)
	if state == "" {
		state, mode = filepath.Join(home, loopGhStray), loopGhStray
	}
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}

	// Every call has a file of its own, numbered in the order they came.
	open := func(n int) (*os.File, error) {
		return os.OpenFile(filepath.Join(state, strconv.Itoa(n)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	}
	n := 1
	file, err := open(n)
	for errors.Is(err, fs.ErrExist) {
		n++
		file, err = open(n)
	}
	if err != nil {
		return fail(err)
	}
	call := loopGhCall{Args: args, Dir: dir}
	issue := "https://github.com/example/repo/issues/" + strconv.Itoa(n)
	said, answer := "", ""
	switch {
	case mode == loopGhStray:
		said = "this is the stand-in for gh, and the test that ran it has set none up"
	case mode == loopGhOffline:
		said = "error connecting to api.github.com\ncheck your internet connection or https://githubstatus.com"
	case slices.Equal(args, []string{"browse", "--no-browser"}):
		answer = "https://github.com/example/repo"
	case len(args) > 1 && args[0] == "api" && args[1] == "graphql" && strings.Contains(args[len(args)-1], "issue(number:"):
		// The one issue whose description it knows.
		body, _ := os.ReadFile(filepath.Join(state, loopGhBody))
		out, err := json.Marshal(map[string]any{"data": map[string]any{"repository": map[string]any{"nameWithOwner": "example/repo", "issue": map[string]any{
			"url": "https://github.com/example/repo/issues/900", "title": "Log in again after a day", "body": string(body), "viewerCanUpdate": true,
			"userContentEdits": map[string]any{"nodes": []any{}}}}}})
		if err != nil {
			return fail(err)
		}
		answer = string(out)
	case slices.Contains(args, "PATCH") && slices.Contains(args, "repos/example/repo/issues/900"):
		var in struct{ Body string }
		if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(state, loopGhBody), []byte(in.Body), 0o644); err != nil {
			return fail(err)
		}
		answer = "{}"
	case len(args) > 1 && args[0] == "issue" && args[1] == "list":
		answer = `[{"title":"Log in again after a day","url":"https://github.com/example/repo/issues/900"}]`
	case len(args) > 1 && args[0] == "api" && args[1] == "graphql":
		answer = loopGhRepository
	case slices.Contains(args, "repos/example/repo/issues") && args[0] == "api":
		stdin, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fail(err)
		}
		call.Stdin, call.URL = string(stdin), issue
		if answer, err = loopGhMade(issue, stdin); err != nil {
			return fail(err)
		}
	default:
		said = fmt.Sprintf("the stand-in for gh does not know this call: %q", args)
	}
	err = json.NewEncoder(file).Encode(call)
	if err := errors.Join(err, file.Close()); err != nil {
		return fail(err)
	}
	if said != "" {
		return fail(said)
	}
	fmt.Println(answer)
	return 0
}

// loopGhMade is GitHub's answer to the call that made an issue: its address, and what the
// issue has got.
func loopGhMade(url string, issue []byte) (string, error) {
	var in struct {
		Type   string `json:"type"`
		Fields []struct {
			ID    int64  `json:"field_id"`
			Value string `json:"value"`
		} `json:"issue_field_values"`
	}
	if err := json.Unmarshal(issue, &in); err != nil {
		return "", err
	}
	fields := []map[string]any{}
	for _, f := range in.Fields {
		fields = append(fields, map[string]any{"issue_field_id": f.ID, "value": f.Value})
	}
	out, err := json.Marshal(map[string]any{"html_url": url, "type": map[string]any{"name": in.Type}, "labels": []any{}, "issue_field_values": fields})
	return string(out), err
}

// loopGhRead returns the calls in a directory of the stand-in's, in their order.
func loopGhRead(state string) ([]loopGhCall, error) {
	var calls []loopGhCall
	for n := 1; ; n++ {
		data, err := os.ReadFile(filepath.Join(state, strconv.Itoa(n)))
		if errors.Is(err, fs.ErrNotExist) {
			return calls, nil
		}
		if err != nil {
			return nil, err
		}
		var c loopGhCall
		if err := json.Unmarshal(data, &c); err != nil {
			return nil, fmt.Errorf("call %d is not as the stand-in writes it: %v: %q", n, err, data)
		}
		calls = append(calls, c)
	}
}

// loopGh is the `gh` of one test: its issues and its calls are no other test's.
type loopGh struct {
	t     *testing.T
	state string
}

// loopGhFor gives a test its stand-in, for the actors that will send a task. An actor's
// variable loopGhMode says how it behaves.
func loopGhFor(t *testing.T, actors ...*bintest.Actor) *loopGh {
	t.Helper()
	g := &loopGh{t: t, state: t.TempDir()}
	for _, a := range actors {
		a.Env(loopGhState, g.state)
	}
	return g
}

// calls returns every call so far, those that failed included.
func (g *loopGh) calls() []loopGhCall {
	g.t.Helper()
	calls, err := loopGhRead(g.state)
	if err != nil {
		g.t.Fatal(err)
	}
	return calls
}

// send runs a command line that sends one task and returns its result. It fails the test
// unless that ran the stand-in, for the three calls or up to the one that failed: whatever else the send did, it did not go to a
// `gh` this test does not know of.
func (g *loopGh) send(a *bintest.Actor, args ...string) bintest.Result {
	g.t.Helper()
	before := len(g.calls())
	r := a.Run(args...)
	if ran := len(g.calls()) - before; ran != 3 && (r.Code == 0 || ran < 1 || ran > 3) {
		g.t.Fatalf("%q ran the stand-in for gh %d times, want 3\n%s", args, ran, convDump(r))
	}
	return r
}

// made returns the calls that made an issue, and the title and the body of each.
func (g *loopGh) made() (calls []loopGhCall, texts [][2]string) {
	g.t.Helper()
	for _, c := range g.calls() {
		if c.URL == "" {
			continue
		}
		var issue struct{ Title, Body string }
		if err := json.Unmarshal([]byte(c.Stdin), &issue); err != nil {
			g.t.Fatalf("the issue is no JSON: %v: %q", err, c.Stdin)
		}
		calls, texts = append(calls, c), append(texts, [2]string{issue.Title, issue.Body})
	}
	return calls, texts
}

// loopSameFile says whether two paths lead to one file or directory, however each is spelt.
func loopSameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}
