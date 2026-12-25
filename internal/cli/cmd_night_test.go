package cli

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Issue 137 from the first yes to the morning.
func TestNightFromEndToEnd(t *testing.T) {
	x := sortCLI(t)
	has := func(out string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("%q is missing:\n%s", want, out)
			}
		}
		if strings.Contains(out, "{") {
			t.Errorf("a placeholder is left:\n%s", out)
		}
	}
	has(sortOK(t, x, "night"), "nothing to look at", "off in this project")
	has(sortOK(t, x, "night", "--next"), "nothing to do: the night shift is switched off", "Stop here")

	sortOK(t, x, "add", "Fix the flaky login test", "--why", "It failed 3 of 20 runs", "--done-when", "50 runs pass")
	sortOK(t, x, "add", "Show the date in the header", "--why", "Ana missed it")
	sortOK(t, x, "add", "Rename the menu", "--why", "It is called two things")
	sortFails(t, x, api.ExitRefused, "only a person", "night", "B-1")
	has(sortOK(t, x, "night", "B-1", "--owner", "ana"), "B-1 is for the night shift", "off here", "night --on")
	if out := sortOK(t, x, "sort"); strings.Contains(out, "night shift") {
		t.Errorf("while it is off nothing is said:\n%s", out)
	}

	on := sortOK(t, x, "night", "--on", "--items", "2")
	has(on, "2 items and 60 minutes", "Run `"+brand.Cmd("night", "--next")+"` and do what it prints.", "never to merge", "cannot stop it\nfrom more")
	fitsOneScreen(t, "night --on", on)
	r := x.run("night", "B-1", "B-2", "--owner", "ana")
	if r.Code != api.ExitUsage || !strings.Contains(r.Stdout, "+ B-1") || !strings.Contains(r.Stdout, "- B-2 does not say when it is done") ||
		!strings.Contains(r.Stdout, "ask the person and don't make one up") || !strings.Contains(r.Stdout, "cannot see whether one is scheduled") {
		t.Errorf("two at once: exit %d\n%s%s", r.Code, r.Stdout, r.Stderr)
	}
	has(sortOK(t, x, "night", "B-2", "--owner", "ana", "--done-when", "the header has it"), "+ B-2")
	has(sortOK(t, x, "sort"), "for the night shift, so leave it")
	has(sortOK(t, x, "night"), "for the next night: B-1", "B-2")

	guide := sortOK(t, x, "night", "--next")
	has(guide, "item 1 of at most 2", "B-1 \"Fix the flaky login test\"", "50 runs pass", "ana let you do this one", "night/b-1", "Never merge", "--draft ADDRESS-OR-BRANCH B-1", "give no permission for more")
	if n := strings.Count(guide, "\n"); n > 40 {
		t.Errorf("the guide has %d lines", n)
	}
	for _, line := range strings.Split(guide, "\n") {
		if utf8.RuneCountInString(line) > 110 {
			t.Errorf("too wide: %s", line)
		}
	}
	has(sortOK(t, x, "night", "--draft", "https://example.com/pull/1", "B-1", "--says", "The test waits for the page now, and 50 runs pass."), "its draft waits", "night --next")
	has(sortOK(t, x, "night", "--next"), "item 2 of at most 2", "B-2")
	has(sortOK(t, x, "night", "--failed", "The header is drawn by another program.", "B-2"), "no draft")
	has(sortOK(t, x, "night", "--next"), "that is the limit", "end it with the message")

	x.Now = x.Now.Add(8 * time.Hour)
	const message = "**Night shift: 1 draft to look at, 1 not done**\n\n" +
		"1. Fix the flaky login test (B-1): https://example.com/pull/1. The test waits for the page now, and 50 runs pass.\n\n" +
		"Not done:\n" +
		"2. Show the date in the header (B-2): The header is drawn by another program.\n\n" +
		"Nothing was merged. Tell me what becomes of each, such as \"merge 1\" or \"try 2 again\".\n"
	morning := sortOK(t, x, "night")
	if !strings.HasPrefix(morning, message) {
		t.Errorf("the message:\n%s\nwant\n%s", morning, message)
	}
	has(morning, "for you, not for the person", "sort --done ID", "--done-when TEXT")
	has(sortOK(t, x, "sort", "--show", "B-1"), "draft for a person to look at: https://example.com/pull/1. The test")
	has(sortOK(t, x, "sort", "--show", "B-2"), "not done: The header is drawn")
	has(sortOK(t, x, "sort"), "draft of the night shift: https://example.com/pull/1\n")
	has(sortOK(t, x, "prime", "--overview"), "waits for a person: 2", "night shift", "unsorted leftovers: 1")
	has(sortOK(t, x, "prime"), "night shift: 1 draft to look at, 1 not done. Show the person the message that")

	// Whoever settles the items ends the message.
	sortOK(t, x, "sort", "--done", "B-1")
	has(sortOK(t, x, "night", "B-2", "--owner", "ana", "--done-when", "the other program has the date"), "+ B-2", "done when  the other program has the date")
	has(sortOK(t, x, "night"), "nothing to look at", "for the next night: B-2")
	has(sortOK(t, x, "night", "B-2", "--not"), "is not the night shift's")
	// What was set stays when the schedule is asked for again.
	has(sortOK(t, x, "night", "--on", "--items", "1", "--minutes", "30"), "1 item and 30 minutes")
	has(sortOK(t, x, "night", "--on"), "1 item and 30 minutes")
	sortOK(t, x, "night", "B-2", "--owner", "ana")
	has(sortOK(t, x, "night", "B-3", "--owner", "ana", "--done-when", "it has one name"), "2 are let now, and a night does at most 1")
	has(sortOK(t, x, "night", "--off"), "the night shift is off", "Take the scheduled run out")

	// A person at a terminal gets no words for an agent.
	x.Env[project.EnvActor], x.Env[project.EnvActorKind] = "ana", api.KindPerson
	has(sortOK(t, x, "night", "B-3", "--done-when", "it has one name"), "+ B-3")
	if out := sortOK(t, x, "night"); strings.Contains(out, "for you, not") {
		t.Errorf("%s", out)
	}
}

func TestNightRefuses(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "One", "--why", "x", "--done-when", "y")
	for _, args := range [][]string{
		{"--on", "--off"}, {"--on", "--items", "4"}, {"--on", "--items", "0"}, {"--on", "--minutes", "5"}, {"--items", "2"}, {"--on", "B-1"},
		{"--draft", "x"}, {"--failed", "x", "B-1", "B-2"}, {"--not"}, {"--next", "--owner", "ana"}, {"--failed", "x", "B-1", "--says", "y"}, {"B-1", "B-2", "--owner", "ana", "--done-when", "y"}, {"nonsense"},
	} {
		sortFails(t, x, api.ExitUsage, "", append([]string{"night"}, args...)...)
	}
	sortFails(t, x, api.ExitConflict, "no night shift has taken", "night", "--draft", "night/b-1", "B-1")
}
