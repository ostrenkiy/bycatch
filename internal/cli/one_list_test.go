package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A wish that an agent had taken for an idea went into a folder beside the tasks, and nobody looked there.
func TestAnIdeaStandsOnTheListOfTheTasks(t *testing.T) {
	x := sortCLI(t)
	x.Real = true
	x.Env["BYCATCH_SESSION"] = "first"
	writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"markdown\"\npath = \"todo/\"\nneeds = [\"done-when\"]\n[kinds.idea]\nhome = \"markdown\"\npath = \"todo/\"\n")
	sortOK(t, x, "add", "A dark theme", "--why", "x", "--kind", "idea")
	if out := sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana"); !strings.Contains(out, "sent to todo/") || strings.Contains(out, "did the person ask") {
		t.Errorf("one list, and nothing to ask: %s", out)
	}
	// Whoever keeps ideas elsewhere has said so in the rules, and there the agent hears what belongs on the list.
	for home, want := range map[string]string{
		"home = \"markdown\"\npath = \"thoughts/\"\n":   "sent to thoughts/",
		"home = \"agent\"\nplace = \"Notion, Ideas\"\n": "goes to: Notion, Ideas",
	} {
		x := sortCLI(t)
		x.Real = true
		x.Env["BYCATCH_SESSION"] = "first"
		writeIn(t, x, brand.RulesFile(), "[kinds.task]\nhome = \"markdown\"\npath = \"todo/\"\nneeds = [\"done-when\"]\n[kinds.idea]\n"+home)
		sortOK(t, x, "add", "A dark theme", "--why", "x", "--kind", "idea")
		contains(t, home, sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana"), want, "Then it is a task and belongs in todo/")
	}
}

// What the person asked for needs no second yes, unless they said that they are asked first.
func TestAWishNeedsNoSecondYes(t *testing.T) {
	for more, want := range map[string]bool{"": true, "ask_first = true\n": false} {
		r, err := rules.Parse("[kinds.task]\nhome = \"markdown\"\npath = \"todo/\"\nneeds = [\"done-when\"]\n"+more, "f")
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(toldText(r), "asking was the yes"); got != want {
			t.Errorf("%q: %v", more, got)
		}
	}
}

// The offer to clean up and the look through the old tasks put two questions about one list into one message.
func TestNoOfferToCleanUpBesideTheLook(t *testing.T) {
	x := oldTaskCLI(t, 40)
	writeIn(t, x, brand.RulesFile(), tasksInFolder+"[groom]\noffer_after = 2\n")
	hold := func() bool {
		t.Helper()
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		defer func() { x.Stdin = "" }()
		return !strings.Contains(sortOK(t, x, "hook", "session-start", "--harness", "claude-code"), "clean up\" and you suggest")
	}
	if !hold() {
		t.Error("a look is due")
	}
	oldTaskLook(t, x, "first", "walls")
	if !hold() {
		t.Error("the look was today")
	}
	x.Now = x.Now.Add(31 * 24 * time.Hour)
	if !hold() {
		t.Error("the look was a month ago, and the list is called untidied")
	}
}

func TestTheOfferNamesWhatWaits(t *testing.T) {
	var waits []loop.Entry
	for _, title := range []string{"May the old page go?", "Which colour?", "Which size?", "Which shape?"} {
		e := loop.Entry{}
		e.Title, e.Why = title, "Keep: it is asked for"
		waits = append(waits, e)
	}
	out := offerLines(waits)
	contains(t, "the offer", out, "May the old page go?", "Which colour?", "Which size?", "+1 more", "Which ones?")
	if strings.Contains(out, "Which shape?") || strings.Contains(out, "Keep:") {
		t.Errorf("three, without the advice:\n%s", out)
	}
}

// Each of nine places asked for a line of its own in the last message, and it grew by one for each.
func TestOneLineBesideTheAnswer(t *testing.T) {
	brief := leftNotice + leftDecisions("docs/decisions/") + leftOnce + leftToYou
	for _, asks := range []string{"last message", "your reply", "tell the person", "say so"} {
		if strings.Contains(brief, asks) {
			t.Errorf("the brief asks for a line of its own: %q in\n%s", asks, brief)
		}
	}
	contains(t, "the end of the brief in Claude Code", leftAnswer, "at most one line on what you closed", "a fault that hits somebody", "a question that needs them")
	contains(t, "the text about the last message", lastMessage(), leftLine)
}
