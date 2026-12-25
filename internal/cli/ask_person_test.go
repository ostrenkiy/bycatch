package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// What the reply put to the person already is not asked about a second time.
func TestStopLeavesOutWhatTheReplySays(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Which region for the backups?", "--why", "the rule on data", "--kind", "question")
	sortOK(t, x, "add", "May the old page go?", "--why", "nobody opens it", "--kind", "question")
	q := toldStop(t, x, map[string]any{"last_assistant_message": "1. which  region for the backups? I'd take Frankfurt. (B-12)"})
	if !strings.HasPrefix(q, brand.Title+`: "May the old page go?" waits for a person.`) {
		t.Errorf("one of two was said: %q", q)
	}
	sortOK(t, x, "add", "Which colour?", "--why", "two are left", "--kind", "question")
	if q := toldStop(t, x, map[string]any{"last_assistant_message": "The colour is open (B-3)."}); q != "" {
		t.Errorf("all was said: %q", q)
	}
}

func TestHasWord(t *testing.T) {
	for text, want := range map[string]bool{"b-1": true, "(b-1)": true, "b-12, b-1.": true, "b-12": false, "web-1": false, "": false} {
		if hasWord(text, "b-1") != want {
			t.Errorf("%q: %v", text, !want)
		}
	}
}

func TestNotSaidNeedsTheWholeId(t *testing.T) {
	e := []loop.Entry{{Item: buffer.Item{Ref: "B-1", Title: "One thing"}}}
	if len(notSaid(e, "see B-11")) != 1 || len(notSaid(e, "see B-1")) != 0 || len(notSaid(e, "One thing?")) != 0 {
		t.Error("an item is taken for said, or not")
	}
}

func TestPrimeMineIsAboutTheCallersSession(t *testing.T) {
	x := sortCLI(t)
	if out := sortOK(t, x, "prime", "--mine"); !strings.HasPrefix(out, "this session left nothing") {
		t.Errorf("an empty buffer: %q", out)
	}
	sortOK(t, x, "add", "Mine", "--why", "x")
	mine := sortOK(t, x, "prime", "--mine")
	contains(t, "prime --mine", mine, `B-1  "Mine"`)
	if strings.Contains(mine, "How to put notes") {
		t.Errorf("nothing here is for a person:\n%s", mine)
	}
	var ask loop.Ask
	oneJSON(t, sortOK(t, x, "prime", "--mine", "--json"), &ask)
	if len(ask.Sort) != 1 {
		t.Errorf("%+v", ask)
	}
	sortFails(t, x, 2, "--told goes with --mine", "prime", "--told")
	sortFails(t, x, 2, "--mine and --overview", "prime", "--mine", "--overview")
}

// A session offers once a day to go through what waits, and not in the cloud, where nothing
// remembers that it did.
func TestStartOffersToGoThroughWhatWaits(t *testing.T) {
	x := sortCLI(t)
	const offer = "Offer the person once"
	start := func() string {
		t.Helper()
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		defer func() { x.Stdin = "" }()
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	sortOK(t, x, "add", "Fix the login test", "--why", "x")
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("nothing waits for a person:\n%s", out)
	}
	sortOK(t, x, "add", "Which colour?", "--why", "x", "--kind", "question")
	x.Env[envCloud] = "true"
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("in the cloud:\n%s", out)
	}
	delete(x.Env, envCloud)
	contains(t, "the first start", start(), offer, "what waits for them (1 note)", brand.Cmd("prime", "--overview"))
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("a second time:\n%s", out)
	}
	x.Now = testNow.Add(offerAgain)
	contains(t, "the next day", start(), offer)
	x.Now = time.Time{}
}
