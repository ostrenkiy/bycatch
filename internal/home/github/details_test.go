package github

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
)

// A detail under an issue (issue 40). GitHub keeps every version of a description, newest
// first, and the field `diff` of each holds its whole text: read on 2026-12-24 from the issues
// of this repository, where two edits ten seconds apart are two versions. The stand-in does the
// same. That a write is not refused when somebody else wrote in between is how GitHub's
// documentation has it: the call takes a description and no condition.

// standinNoGraphQL makes the stand-in refuse GraphQL for a detail, in the words of the proxy of
// Claude's cloud sessions (typed_test.go). `gh issue list` asks with GraphQL too.
const standinNoGraphQL = "GH_STANDIN_NO_GRAPHQL"

// versions are the descriptions of one issue of the stand-in's, oldest first. Between is what
// other people write in the moments between a read of the adapter and its next write, and After
// what they write right after it, one for each write.
type versions struct {
	Bodies  []string
	Between []string
	After   []string
	Locked  bool // the person may not change it
	Silent  bool // GitHub does not show its versions
}

func (w *world) version(n int, change func(*versions)) versions {
	w.t.Helper()
	v, err := standinVersions(w.state, strconv.Itoa(n), func(v *versions) { change(v) })
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func standinVersions(state, number string, change func(*versions)) (v versions, err error) {
	name := filepath.Join(state, "versions-"+number)
	for begin := time.Now(); ; time.Sleep(2 * time.Millisecond) {
		if err = os.Mkdir(name+".lock", 0o755); err == nil {
			break
		}
		if time.Since(begin) > 20*time.Second {
			return v, err
		}
	}
	defer os.Remove(name + ".lock")
	data, err := os.ReadFile(name)
	if err != nil {
		return v, fmt.Errorf("Could not resolve to an Issue with the number of %s.", number)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, err
	}
	if change != nil {
		change(&v)
		if data, err = json.Marshal(v); err == nil {
			err = os.WriteFile(name, data, 0o644)
		}
	}
	return v, err
}

// standinDetails is the stand-in for the calls that add a detail and list the issues.
func standinDetails(state string, args []string) (out string, code int, ok bool) {
	joined := strings.Join(args, " ")
	number := func(after string) string {
		_, rest, _ := strings.Cut(joined, after)
		n, _, _ := strings.Cut(rest, " ")
		return n
	}
	type object = map[string]any
	answer := func(v any) (string, int, bool) {
		data, err := json.Marshal(v)
		if err != nil {
			return err.Error(), 1, true
		}
		return string(data), 0, true
	}
	if os.Getenv(standinNoGraphQL) != "" && (args[0] == "issue" || strings.HasPrefix(joined, "api graphql ")) {
		return "GitHub GraphQL is not available from Claude Code sessions; use the REST API (HTTP 403)", 1, true
	}
	switch {
	case strings.HasPrefix(joined, "issue list --state=open "):
		all, err := standinIssues(state)
		if err != nil {
			return err.Error(), 1, true
		}
		list := []object{}
		for i, is := range all {
			list = append(list, object{"title": is.title, "url": fmt.Sprintf("https://github.com/example/repo/issues/%d", i+1)})
		}
		return answer(list)
	case strings.HasPrefix(joined, "api graphql ") && strings.Contains(joined, "issue(number: $number)"):
		n := number("number=")
		v, err := standinVersions(state, n, nil)
		if err != nil {
			return err.Error(), 1, true
		}
		edits := []object{}
		for i := len(v.Bodies) - 1; i >= 0 && len(v.Bodies) > 1 && !v.Silent; i-- {
			edits = append(edits, object{"diff": v.Bodies[i]})
		}
		return answer(object{"data": object{"repository": object{"nameWithOwner": "example/repo", "issue": object{
			"url": "https://github.com/example/repo/issues/" + n, "title": "Log in again after a day", "body": v.Bodies[len(v.Bodies)-1],
			"viewerCanUpdate": !v.Locked, "userContentEdits": object{"nodes": edits},
		}}}})
	case strings.Contains(joined, "--method PATCH repos/example/repo/issues/"):
		data, err := io.ReadAll(os.Stdin)
		var in map[string]string
		if err == nil {
			err = json.Unmarshal(data, &in)
		}
		if err != nil || len(in) != 1 {
			return fmt.Sprint("Problems parsing JSON (HTTP 400) ", err), 1, true
		}
		_, err = standinVersions(state, number("/issues/"), func(v *versions) {
			if len(v.Between) > 0 {
				v.Bodies, v.Between = append(v.Bodies, v.Between[0]), v.Between[1:]
			}
			v.Bodies = append(v.Bodies, in["body"])
			if len(v.After) > 0 {
				v.Bodies, v.After = append(v.Bodies, v.After[0]), v.After[1:]
			}
		})
		if err != nil {
			return err.Error(), 1, true
		}
		return answer(object{})
	}
	return "", 0, false
}

// issueWith puts an issue into the stand-in and returns the home.
func issueWith(t *testing.T, body string) (*world, *Home) {
	t.Helper()
	w := newTypedWorld(t, "ok")
	w.home.Type, w.home.LookAgain = "", 0
	data, _ := json.Marshal(versions{Bodies: []string{body}})
	if err := os.WriteFile(filepath.Join(w.state, "versions-12"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return w, w.home
}

func (w *world) body() string {
	w.t.Helper()
	b := w.version(12, func(*versions) {}).Bodies
	return b[len(b)-1]
}

func detail(text string) home.Detail { return home.Detail{Text: text, Date: hometest.Day} }

const said = "It ends after 30 minutes.\r\n\r\nOwner: ana · sorted 2026-12-20 · kind: task\r\n"

func TestADetailIsALineAtTheEndOfTheDescription(t *testing.T) {
	w, h := issueWith(t, said)
	for _, under := range []string{"12", "#12", "https://github.com/example/repo/issues/12", "https://github.com/Example/Repo/issues/12#issuecomment-1"} {
		if !h.Holds(under) {
			t.Fatalf("%q is no issue", under)
		}
		added, err := h.AddDetail(t.Context(), under, detail("The error says token. The help says code."))
		if err != nil {
			t.Fatal(err)
		}
		if added.Pointer != "https://github.com/example/repo/issues/12#details" || added.Under != "Log in again after a day" || added.Trace != "" {
			t.Errorf("%+v", added)
		}
	}
	want := said + "\r\n## Details\r\n\r\n- 2026-12-22 · The error says token. The help says code.\r\n"
	if got := w.body(); got != want {
		t.Errorf("the description:\n%q\nwant\n%q", got, want)
	}
	if n := len(w.version(12, func(*versions) {}).Bodies); n != 2 {
		t.Errorf("the same detail four times made %d versions, want one new one", n-1)
	}
	if _, err := h.AddDetail(t.Context(), "12", detail("Second.")); err != nil {
		t.Fatal(err)
	}
	if got := w.body(); got != want+"- 2026-12-22 · Second.\r\n" {
		t.Errorf("the description after a second detail:\n%q", got)
	}
}

func TestADetailLosesNobodysChange(t *testing.T) {
	const line = "- 2026-12-22 · Mine.\n"
	for name, c := range map[string]struct {
		set  func(*versions)
		want string
	}{
		"a person rewrote it in between":    {func(v *versions) { v.Between = []string{"Rewritten.\n"} }, "Rewritten.\n\n## Details\n\n" + line},
		"another session added a detail":    {func(v *versions) { v.Between = []string{"Old.\n\n## Details\n\n- 2026-12-21 · Theirs.\n"} }, "Old.\n\n## Details\n\n" + line + "- 2026-12-21 · Theirs.\n"},
		"somebody wrote over it afterwards": {func(v *versions) { v.After = []string{"Old, and edited.\n"} }, "Old, and edited.\n\n## Details\n\n" + line},
		"twice in a row":                    {func(v *versions) { v.Between = []string{"Rewritten.\n", "Again.\n"} }, "Again.\n\n## Details\n\n" + line},
		"GitHub does not show the versions": {func(v *versions) { v.Silent = true }, "Old.\n\n## Details\n\n" + line},
	} {
		t.Run(name, func(t *testing.T) {
			w, h := issueWith(t, "Old.\n")
			w.version(12, c.set)
			if _, err := h.AddDetail(t.Context(), "12", detail("Mine.")); err != nil {
				t.Fatal(err)
			}
			if got := w.body(); got != c.want {
				t.Errorf("the description:\n%s\nwant:\n%s\nall versions: %q", got, c.want, w.version(12, func(*versions) {}).Bodies)
			}
		})
	}

	// A person's change that was written over while somebody else wrote as well cannot be put
	// back by a program. It says so.
	w, h := issueWith(t, "Old.\n")
	w.version(12, func(v *versions) { v.Between, v.After = []string{"Rewritten.\n"}, []string{"Something else.\n"} })
	_, err := h.AddDetail(t.Context(), "12", detail("Mine."))
	if !home.IsUnreachable(err) || !strings.Contains(hints(err), "a change of somebody else is missing") {
		t.Errorf("three writers at once: %v\n%s", err, hints(err))
	}
}

// The requirement of issue 40: "two sessions must not overwrite each other's line."
func TestDetailsOfManySessionsAllArrive(t *testing.T) {
	w, h := issueWith(t, "Old.\n")
	const sessions = 6
	var wg sync.WaitGroup
	for i := range sessions {
		wg.Go(func() {
			if _, err := h.AddDetail(t.Context(), "12", detail(fmt.Sprintf("Number %d.", i))); err != nil {
				t.Errorf("session %d: %v\n%s", i, err, hints(err))
			}
		})
	}
	wg.Wait()
	got := w.body()
	for i := range sessions {
		if n := strings.Count(got, fmt.Sprintf("Number %d.", i)); n != 1 {
			t.Errorf("detail %d stands there %d times", i, n)
		}
	}
	if !strings.HasPrefix(got, "Old.\n") || strings.Count(got, "## Details") != 1 {
		t.Errorf("the description:\n%s", got)
	}
}

func TestADetailThatIsRefusedChangesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		under, body, says string
		set               func(*versions)
	}{
		"another repository":   {"https://github.com/else/where/issues/12", "Old.", "another repository", nil},
		"another server":       {"https://codeberg.org/example/repo/issues/12", "Old.", "another repository", nil},
		"no such issue":        {"13", "Old.", "has no issue 13", nil},
		"no right to change":   {"12", "Old.", "may not change", func(v *versions) { v.Locked = true }},
		"a sign that gh hides": {"12", "Colour \x1b[31m red.", "does not show as it is", nil},
	} {
		t.Run(name, func(t *testing.T) {
			w, h := issueWith(t, c.body)
			if c.set != nil {
				w.version(12, c.set)
			}
			_, err := h.AddDetail(t.Context(), c.under, detail("Mine."))
			if !home.IsRefused(err) || !strings.Contains(err.Error(), c.says) || hints(err) == "" {
				t.Errorf("%v\n%s", err, hints(err))
			}
			if w.body() != c.body || slices.ContainsFunc(w.calls(), func(a []string) bool { return slices.Contains(a, "PATCH") }) {
				t.Errorf("something was written: %q", w.body())
			}
		})
	}
	_, h := issueWith(t, "Old.")
	for _, under := range []string{"", "ENG-12", "https://linear.app/acme/issue/ENG-12", "https://gitlab.com/a/b/-/issues/12", "docs/a.md", "https://github.com/example/repo/pull/12"} {
		if h.Holds(under) {
			t.Errorf("%q is taken for an issue", under)
		}
	}
}

// A cloud session of Claude lets no GraphQL through. Nothing is written then, and nothing is looked
// through, and both say so.
func TestADetailWhereGraphQLIsRefused(t *testing.T) {
	w, h := issueWith(t, "Old.")
	t.Setenv(standinNoGraphQL, "1")
	_, err := h.AddDetail(t.Context(), "12", detail("Mine."))
	if !home.IsRefused(err) || !strings.Contains(err.Error(), "GraphQL is refused here") || !strings.Contains(hints(err), "--placed ADDRESS --detail") {
		t.Errorf("%v\n%s", err, hints(err))
	}
	if w.body() != "Old." {
		t.Errorf("something was written: %q", w.body())
	}
	if got, err := h.Entries(t.Context()); err == nil || len(got) != 0 {
		t.Errorf("the issues: %v, %v", got, err)
	}
}

func TestOpenIssuesAreEntries(t *testing.T) {
	_, h := issueWith(t, "Old.")
	if _, err := h.Send(t.Context(), task()); err != nil {
		t.Fatal(err)
	}
	got, err := h.Entries(t.Context())
	if err != nil || len(got) != 1 || got[0] != (home.Entry{Title: task().Title, Pointer: "https://github.com/example/repo/issues/1"}) {
		t.Errorf("%+v, %v", got, err)
	}
}
