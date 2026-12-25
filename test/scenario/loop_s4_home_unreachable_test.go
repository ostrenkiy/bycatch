package scenario

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Scenario 4 of the loop, "Home unreachable":
//
//	GitHub cannot be reached. The send fails with a clear message, the item stays in
//	the buffer marked as failed to send, and nothing is lost.
func TestLoopS4HomeUnreachable(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	b := w.ClaudeCode("sess-b")
	loopOn(t, a, "")
	loopOn(t, b, "")
	gh := loopGhFor(t, a, b)
	id := loopNote(t, a, "Fix the flaky login test")

	// A clear message: which home, why, what became of the item, and what to do next.
	a.Env(loopGhMode, loopGhOffline)
	r := gh.send(a, "sort", id, "--send", "--kind", "task", "--owner", "ana", "--done-when", "50 runs pass").Exit(api.ExitFailure)
	want := "error: the home of a task could not be reached: gh failed (exit 1): error connecting to api.github.com; " +
		id + " stays in the buffer, marked as failed to send\n"
	if r.Stdout != "" || !strings.HasPrefix(r.Stderr, want) || !strings.Contains(r.Stderr, brand.Cmd("sort", id, "--send")) {
		t.Errorf("the failed send:\n%s\nwant it to say:\n%s", convDump(r), want)
	}
	// For a program: the class that is safe to retry. The hint is a whole command line,
	// and convCheckHints runs it: a third send that fails.
	e := gh.send(a, "sort", id, "--send", "--json").Exit(api.ExitFailure).Err()
	if e == nil || e.Code != api.CodeUnavailable {
		t.Fatalf("the failed send, with --json: %+v", e)
	}
	convCheckHints(t, convBy(a, "sort", id, "--send"), e)
	if n := len(gh.calls()); n != 3 {
		t.Errorf("gh was called %d times by the send, its repeat and the hint, want 3", n)
	}

	// Marked, and nothing lost: neither what was noted nor what the send was told.
	s := loopState(t, a)
	if len(s.Unsorted) != 1 {
		t.Fatalf("the buffer after the failed sends: %+v", s)
	}
	got := s.Unsorted[0].Item
	if !strings.Contains(got.Failure, "error connecting to api.github.com") || !got.FailedAt.Equal(w.Now()) {
		t.Errorf("the item is not marked as failed to send: %+v", got)
	}
	got.Failure, got.FailedAt = "", time.Time{}
	if (got != buffer.Item{
		ID: got.ID, Ref: id, Title: "Fix the flaky login test", Why: loopWhy, Kind: "task", Owner: "ana", DoneWhen: "50 runs pass",
		Actor: "claude-code", Session: "sess-a", NotedAt: got.NotedAt, Key: got.Key,
	}) || !got.NotedAt.Equal(w.Now()) {
		t.Errorf("the item after the failed sends: %+v", got)
	}

	// The next session reads of it in its brief, and sends it with nothing said again.
	w.Advance(2 * time.Hour)
	line := "  " + id + "  2h  task  \"Fix the flaky login test\"  send failed\n"
	if brief := loopStart(t, b, "sess-b", "startup"); !strings.Contains(brief, line) {
		t.Errorf("the next brief does not say that the send failed:\n%s\nwant the line\n%s", brief, line)
	}
	gh.send(b, "sort", id, "--send").OK()
	body := loopWhy + "\n\n**Done when**\n\n50 runs pass\n\nOwner: ana · sorted " + loopDay(w) + " · kind: task\n"
	if _, texts := gh.made(); len(texts) != 1 || texts[0] != [2]string{"Fix the flaky login test", body} {
		t.Errorf("the issues that were made: %q\nwant one, with the body %q", texts, body)
	}
	if s := loopState(t, b); len(s.Unsorted) != 0 {
		t.Errorf("the buffer after the send that worked: %+v", s.Unsorted)
	}
}
