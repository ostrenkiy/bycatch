package scenario

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Scenario 4 of the loop, "Home unreachable":
//
//	GitHub cannot be reached. The item stays in the buffer with all that was said about
//	it, and nothing is lost.
//
// The agent makes the issue (issue 208), so it is the agent that does not get through, and Bycatch
// hears nothing more. A send that Bycatch makes itself fails in the second half; the mark that one leaves
// where a home gives no answer is tested in internal/loop, with a tracker that is made up.
func TestLoopS4HomeUnreachable(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	b := w.ClaudeCode("sess-b")
	loopOn(t, a, "")
	loopOn(t, b, "")
	id := loopNote(t, a, "Fix the flaky login test")
	out := a.Run("sort", id, "--send", "--kind", "task", "--owner", "ana", "--done-when", "50 runs pass").OK().Stdout
	if !strings.Contains(out, "Until then "+id+" stays in the buffer.") || !strings.Contains(out, "If a call fails") {
		t.Errorf("the send does not say what holds when the call fails:\n%s", out)
	}
	w.Advance(2 * time.Hour)
	if brief := loopStart(t, b, "sess-b", "startup"); !strings.Contains(brief, "  "+id+"  2h  task  \"Fix the flaky login test\"") {
		t.Errorf("the next brief does not list it:\n%s", brief)
	}
	// The send is repeated with nothing said again. (Another session can, once the 15 minutes are over
	// that keep two from filing the same item.)
	if again := a.Run("sort", id, "--send").OK().Stdout; !strings.Contains(again, "50 runs pass\n") || !strings.Contains(again, "ana\n") {
		t.Errorf("the second send:\n%s", again)
	}
	a.Run("sort", id, "--placed", loopIssue).OK()
	if s := loopState(t, a); len(s.Unsorted) != 0 {
		t.Errorf("the buffer after the issue was made: %+v", s.Unsorted)
	}

	// A file that cannot be written: the send fails with a clear message, and the item stays as it was.
	doc := filepath.Join(a.Dir, "docs", "decisions.md")
	if err := os.MkdirAll(doc, 0o755); err != nil {
		t.Fatal(err)
	}
	id = loopNote(t, a, "Keep v1 until March", "--kind", "decision")
	r := a.Run("sort", id, "--send", "--owner", "ana")
	if r.Code == api.ExitOK || r.Stdout != "" || !strings.HasPrefix(r.Stderr, "error: ") || !strings.Contains(r.Stderr, "it stays in the buffer") {
		t.Errorf("the failed send:\n%s", convDump(r))
	}
	s := loopState(t, a)
	if len(s.Unsorted) != 1 {
		t.Fatalf("the buffer after the failed send: %+v", s)
	}
	got := s.Unsorted[0].Item
	got.Failure, got.FailedAt = "", time.Time{}
	if (got != buffer.Item{
		ID: got.ID, Ref: id, Title: "Keep v1 until March", Why: loopWhy, Kind: "decision", Owner: "ana",
		Actor: "claude-code", Session: "sess-a", NotedAt: got.NotedAt, Key: got.Key,
	}) || !got.NotedAt.Equal(w.Now()) {
		t.Errorf("the item after the failed send: %+v", got)
	}
	if err := os.Remove(doc); err != nil {
		t.Fatal(err)
	}
	a.Run("sort", id, "--send").OK()
	if text, err := os.ReadFile(doc); err != nil || !strings.Contains(string(text), "Keep v1 until March") {
		t.Errorf("the send that worked (%v):\n%s", err, text)
	}
}
