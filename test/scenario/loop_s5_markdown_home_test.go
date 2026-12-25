package scenario

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// Scenario 5 of the loop, "Markdown home":
//
//	A decision is appended to the decisions file with its owner, reason and date. A
//	fact sent without a target doc is refused.
func TestLoopS5MarkdownHome(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	first := loopNote(t, a, "Keep the v1 importer until March", "--kind", "decision")
	second := loopNote(t, a, "Ship the importer as a plugin")
	fact := loopNote(t, a, "The token is cached at start-up")

	// The first decision makes the file, the second is added at its end.
	entry := func(title string) string {
		return "- **" + loopDay(w) + " · " + title + "**\n  " + loopWhy + "\n  Owner: ana\n"
	}
	decisions := filepath.Join(a.Dir, "docs", "decisions.md")
	var res loop.Result
	a.JSON(&res, "sort", first, "--send", "--owner", "ana").OK()
	want := "# Decisions\n\n" + entry("Keep the v1 importer until March")
	if got, err := os.ReadFile(decisions); err != nil || string(got) != want {
		t.Errorf("the decisions file (%v):\n%s\nwant:\n%s", err, got, want)
	}
	if res.Item.Pointer != "docs/decisions.md:3" || res.Item.Outcome != buffer.Sent {
		t.Errorf("the buffer keeps %+v of the decision", res.Item)
	}
	a.Run("sort", second, "--send", "--kind", "decision", "--owner", "ana").OK()
	want += entry("Ship the importer as a plugin")
	if got, err := os.ReadFile(decisions); err != nil || string(got) != want {
		t.Errorf("the decisions file after the second decision (%v):\n%s\nwant:\n%s", err, got, want)
	}

	// The fact is refused without a doc, and stays in the buffer.
	a.Run("sort", fact, "--send", "--kind", "fact", "--owner", "ana").Exit(api.ExitConflict)
	if s := loopState(t, a); len(s.Unsorted) != 1 || s.Unsorted[0].Ref != fact || s.Unsorted[0].Title != "The token is cached at start-up" {
		t.Errorf("the buffer after the refusal: %+v", s.Unsorted)
	}
	// With a doc it goes there, in the line endings the doc has.
	doc := filepath.Join(a.Dir, "AUTH.md")
	if err := os.WriteFile(doc, []byte("# Auth\r\n\r\n## Tokens\r\n\r\nIssued by the gateway.\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.Run("sort", fact, "--send", "--to", "AUTH.md#Tokens").OK()
	want = "# Auth\r\n\r\n## Tokens\r\n\r\nIssued by the gateway.\r\n\r\n- **" + loopDay(w) + " · The token is cached at start-up**\r\n  " + loopWhy + "\r\n  Owner: ana\r\n"
	if got, err := os.ReadFile(doc); err != nil || string(got) != want {
		t.Errorf("the doc after the fact was added (%v):\n%q\nwant\n%q", err, got, want)
	}
}
