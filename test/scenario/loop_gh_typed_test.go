package scenario

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

// Issue 29, through the built binary: a repository whose rules file sends ideas to GitHub
// Issues and gives them a type and a day. What each of the calls says and how it can fail is
// tested beside the adapter; here the keys of the file reach it.
//
//	With `type = "Idea"` in the rules file, a sent idea is an issue of that type. A type that
//	the repository does not have is refused before an issue is made. Sending again never makes
//	a second one.
func TestLoopAnIdeaGetsItsTypeAndItsDay(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	gh := loopGhFor(t, a)
	ideas := func(keys string) {
		t.Helper()
		const file = "home = \"markdown\"\npath = \"docs/ideas.md\"\n"
		text := strings.Replace(rulestest.Chosen(), file, "home = \"github-issues\"\n"+keys, 1)
		if text == rulestest.Chosen() {
			t.Fatal("the preset no longer sends an idea to docs/ideas.md")
		}
		if err := os.WriteFile(rules.Path(a.Dir), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	made := func() []loopGhCall {
		var issues []loopGhCall
		for _, c := range gh.calls() {
			if c.URL != "" {
				issues = append(issues, c)
			}
		}
		return issues
	}

	// A slip in the type: nothing is made, and the idea stays.
	ideas("type = \"Idee\"\nlook_again = \"30d\"\n")
	id := loopNote(t, a, "Show the buffer in the status line", "--kind", "idea")
	r := a.Run("sort", id, "--send", "--owner", "ana").Exit(api.ExitConflict)
	if !strings.Contains(r.Stderr, "did not take "+id+`: the repository has no issue type "Idee"; it stays in the buffer`) || !strings.Contains(r.Stderr, "its issue types are Task, Idea") {
		t.Errorf("a type the repository does not have:\n%s", convDump(r))
	}
	if s := loopState(t, a); len(made()) != 0 || len(s.Unsorted) != 1 || s.Unsorted[0].Ref != id {
		t.Errorf("after the refusal there are the issues %+v, and the buffer holds %+v", made(), s.Unsorted)
	}

	// The slip is corrected, and the same send makes the one issue.
	ideas("type = \"Idea\"\nlook_again = \"30d\"\n")
	sent := a.Run("sort", id, "--send").OK()
	issues := made()
	if len(issues) != 1 || !strings.HasPrefix(sent.Stdout, "+ "+id+" sent to "+issues[0].URL+"\n") {
		t.Fatalf("the issues %+v were made, and --send prints\n%s", issues, sent.Stdout)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(issues[0].Stdin), &got); err != nil {
		t.Fatalf("the issue is no JSON: %v\n%s", err, issues[0].Stdin)
	}
	fields, _ := json.Marshal(got["issue_field_values"])
	day := w.Now().In(time.Local).AddDate(0, 0, 30).Format(time.DateOnly)
	if got["type"] != "Idea" || string(fields) != `[{"field_id":51875199,"value":"`+day+`"}]` {
		t.Errorf("the issue has the type %v and the fields %s, want Idea and %s", got["type"], fields, day)
	}
	if want := loopWhy + "\n\nOwner: ana · sorted " + loopDay(w) + " · kind: idea\n"; got["title"] != "Show the buffer in the status line" || got["body"] != want {
		t.Errorf("the issue says %q, %q", got["title"], got["body"])
	}
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Errorf("the buffer after the send: %+v", s.Unsorted)
	}
}
