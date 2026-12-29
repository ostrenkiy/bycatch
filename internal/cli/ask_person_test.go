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

// A session offers to go through what waits, once until something new waits or a month is over, and not in the cloud, where nothing
// remembers that it did.
func TestStartOffersToGoThroughWhatWaits(t *testing.T) {
	x := sortCLI(t)
	const offer = "Name this to the person once"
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
	contains(t, "the first start", start(), offer, "\"Which colour?\" · x", "never only the number of notes", brand.Cmd("prime", "--overview"))
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("a second time:\n%s", out)
	}
	x.Now = testNow.Add(offerRest)
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("nothing new waits:\n%s", out)
	}
	sortOK(t, x, "add", "Which size?", "--why", "x", "--kind", "question")
	contains(t, "something new waits", start(), offer, "\"Which size?\" · x", "\"Which colour?\" · x")
	x.Now = testNow.Add(offerRest + time.Hour)
	sortOK(t, x, "add", "Which shape?", "--why", "x", "--kind", "question")
	if out := start(); strings.Contains(out, offer) {
		t.Errorf("new, and the last offer was an hour ago:\n%s", out)
	}
	x.Now = testNow.Add(offerRest + offerAgain)
	contains(t, "a month later", start(), offer)
	x.Now = time.Time{}
}

// "Later" says that nobody is reminded of the note for a month, and the offer is a reminder too.
func TestLaterBringsNoOffer(t *testing.T) {
	x := sortCLI(t)
	start := func(at time.Time) string {
		t.Helper()
		x.Now, x.Stdin = at, leftHookInput(t, x, map[string]any{"source": "startup"})
		defer func() { x.Stdin = "" }()
		return sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
	}
	const offer = "Name this to the person once"
	sortOK(t, x, "add", "Which colour?", "--why", "x", "--kind", "question")
	sortOK(t, x, "sort", "B-1", "--later")
	if out := start(testNow.Add(24 * time.Hour)); strings.Contains(out, offer) {
		t.Errorf("the person said later:\n%s", out)
	}
	sortOK(t, x, "add", "Which size?", "--why", "x", "--kind", "question")
	contains(t, "another one waits", start(testNow.Add(24*time.Hour)), offer, "\"Which size?\" · x")
	contains(t, "the month is over", start(testNow.Add(32*24*time.Hour)), offer, "\"Which colour?\" · x")
}

// Agents reword titles and leave ids out. The mark above the list says that the person has it, and
// then the question about what was only told would bring the same list a second time.
func TestStopIsSettledByAReplyWithTheList(t *testing.T) {
	x := sortCLI(t)
	list := map[string]any{"last_assistant_message": strings.Repeat("What I did. ", 30) + "\n**" + waitMark + " 1 waits for you**\n1. **Frankfurt or Paris?**"}
	if q := toldStop(t, x, list); q != "" {
		t.Errorf("the person would read the same list twice: %q", q)
	}
	if q := toldStop(t, x, toldLong); !strings.HasPrefix(q, toldStart) {
		t.Errorf("a list of others' notes settles nothing, the look back only waits: %q", q)
	}
	sortOK(t, x, "add", "Which region for the backups?", "--why", "the rule on data", "--kind", "question")
	list["stop_hook_active"] = true
	if q := toldStop(t, x, list); q != "" {
		t.Errorf("asked while it goes on: %q", q)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("brought up again in the next turn: %q", q)
	}

	x = sortCLI(t)
	sortOK(t, x, "add", "Which region for the backups?", "--why", "the rule on data", "--kind", "question")
	sortOK(t, x, "add", "Fix the login test", "--why", "x")
	list["stop_hook_active"] = false
	q := toldStop(t, x, list)
	if !strings.HasPrefix(q, brand.Title+`: "Fix the login test" has no home yet.`) || strings.Contains(q, "--told") {
		t.Errorf("only what is unsorted is left to ask: %q", q)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("the question came later: %q", q)
	}
}

func TestResumingSpendsNoOffer(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Which colour?", "--why", "x", "--kind", "question")
	for _, s := range []struct {
		source string
		offer  bool
	}{{"resume", false}, {"compact", false}, {"startup", true}} {
		x.Stdin = leftHookInput(t, x, map[string]any{"source": s.source})
		if out := sortOK(t, x, "hook", "session-start", "--harness", "claude-code"); strings.Contains(out, "Name this to the person once") != s.offer {
			t.Errorf("%s:\n%s", s.source, out)
		}
	}
}

func TestReworded(t *testing.T) {
	reply := "an order of exactly 50 euros pays shipping. the customer's name goes into the confirmation email unescaped. stock is never checked."
	for title, want := range map[string]bool{
		"escape the customer name in the confirmation email": true,
		"ship orders of exactly 50 euros free":               true,
		"check stock at checkout":                            true,
		"keep order numbers across restarts":                 false,
		"stock":                                              false,
		"a b c":                                              false,
	} {
		if reworded(reply, title) != want {
			t.Errorf("%q: %v", title, !want)
		}
	}
}

// Without the mark too: a session that noted something for the person has looked back.
func TestStopAsksNotWhatWasToldAfterANoteForThePerson(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Escape the customer name in the confirmation email", "--why", "x", "--kind", "question")
	said := map[string]any{"last_assistant_message": strings.Repeat("What it does. ", 30) + "- **Email:** the customer's name goes in unescaped. Yes or no?"}
	if q := toldStop(t, x, said); q != "" {
		t.Errorf("asked although the person has it: %q", q)
	}
	if q := toldStop(t, x, toldLong); q != "" {
		t.Errorf("asked in the next turn: %q", q)
	}
}

// The example puts a note to the person with "I'd drop it", and a "yes" to that must not file the
// note (issue 244). So wherever an agent reads how to pass a word on, both commands are there, each
// with what it does.
func TestAYesToDroppingDrops(t *testing.T) {
	files, drops := brand.Cmd("sort", "ID", "ID", "--yes", "--by", "NAME"), brand.Cmd("sort", "ID", "ID", "--no", "--by", "NAME")
	contains(t, "how to put notes", askPerson(true, false), "I'd drop it", "on the list: "+files, "drop it: "+drops+`, also when they said "yes" to your advice to drop it`)
	contains(t, "what ends the list", askPerson(true, true), "Ask nothing below it")
	contains(t, "the pair of commands", sayYes("ID"), "--yes --by NAME", "files", "--no drops")

	x := sortCLI(t)
	sortOK(t, x, "add", "Rename the cache", "--why", "Leave out: a matter of taste", "--kind", "task")
	sortOK(t, x, "add", "Limit the sign-ins", "--why", "Keep: anybody can guess", "--kind", "task")
	const is = `their "yes" to that is --no`
	contains(t, "a note to drop", sortOK(t, x, "sort", "--ask", "B-1", "--owner", "ana", "--done-when", "it has a new name"), is)
	if out := sortOK(t, x, "sort", "--ask", "B-2", "--owner", "ana", "--done-when", "ten tries a minute"); strings.Contains(out, is) {
		t.Errorf("a note to keep:\n%s", out)
	}
	if r := x.run("sort", "B-1", "--yes"); !strings.Contains(r.Stderr, "also when they said yes to dropping it") {
		t.Errorf("the refusal: %q", r.Stderr)
	}
}
