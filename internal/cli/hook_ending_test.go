package cli

import (
	"strings"
	"testing"
	"time"
)

// Made-up messages in the form of those that agents ended on, and of right ones that look like them.
func TestEndingEarly(t *testing.T) {
	long := strings.Repeat("The shop opens at nine and closes at six. ", 12)
	for text, want := range map[string]bool{
		"The opening hours are changed and the tests pass. I'm now writing up the result.":             true,
		"I'm writing up the table now. One thing to know: two rows had no price, so I left them out.":  true,
		"Writing up the result now: the shop page is done, and all 12 tests pass.":                     true,
		"The new hours are in, and I’m just writing it up.":                                            true,
		"The price is saved; the answer is coming now.":                                                true,
		"I moved the start to nine, and I'm now doing a last check of old tasks before I report back.": true,
		"The page is written. I'm wrapping up with a short summary for you.":                           true,
		"The change is in; now a last check on the documents.":                                         true,
		"": false,
		"The shop closes at six now. I changed `hours.json` and haven't committed it.":          false,
		"I'm writing up the result now.\n\nThe shop closes at six now.":                         false,
		"I'm writing up the result now. " + long:                                                false,
		long + "I'm now writing up the result.":                                                 false,
		"The report now lists each choir, and the summary follows the order of the dates.":      false,
		"Now the letter says what to bring. I wrote up the reason in `docs/decisions/`.":        false,
		"Before I report a price as wrong, the program asks. That is new, and the tests pass.":  false,
		"The next step is writing up the rules for the shop, which is task 12. The tests pass.": false,
	} {
		if got := endingEarly(text); got != want {
			t.Errorf("%v for %q", got, text)
		}
	}
}

// claudeStop is the end of a turn in Claude Code: what the hook says, or "".
func claudeStop(t *testing.T, x *testCLI, fields map[string]any) string {
	t.Helper()
	all := map[string]any{"hook_event_name": "Stop", "stop_hook_active": false}
	for k, v := range fields {
		all[k] = v
	}
	x.Stdin = leftHookInput(t, x, all)
	out := sortOK(t, x, "hook", "stop", "--harness", "claude-code")
	if out == "" {
		return ""
	}
	var doc struct {
		Output struct {
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	oneJSON(t, out, &doc)
	return doc.Output.Context
}

func TestAnAnnouncedAnswerIsAskedFor(t *testing.T) {
	x := sortCLI(t)
	defer func(d time.Duration) { hookOnceFor = d }(hookOnceFor)
	hookOnceFor = 0
	early := map[string]any{"session_id": "s-1", "last_assistant_message": "The hours are changed. I'm now writing up the result."}
	const ask = "the answer that you announced is missing"
	if q := claudeStop(t, x, early); !strings.Contains(q, ask) {
		t.Fatalf("not asked: %q", q)
	}
	// It goes on at the hook's word and ends in the same way: once is enough.
	again := map[string]any{"stop_hook_active": true}
	for k, v := range early {
		again[k] = v
	}
	if q := claudeStop(t, x, again); q != "" {
		t.Errorf("asked twice in a turn: %q", q)
	}
	// The next turn is another one.
	if q := claudeStop(t, x, early); !strings.Contains(q, ask) {
		t.Errorf("the next turn: %q", q)
	}
	// A turn that went on for the notes can lose its answer too.
	again["session_id"] = "s-2"
	if q := claudeStop(t, x, again); !strings.Contains(q, ask) {
		t.Errorf("after another question: %q", q)
	}
	if q := claudeStop(t, x, map[string]any{"session_id": "s-3", "last_assistant_message": "The shop closes at six now."}); q != "" {
		t.Errorf("a right short answer: %q", q)
	}
	if q := toldStop(t, x, map[string]any{"session_id": "s-5", "last_assistant_message": early["last_assistant_message"]}); strings.Contains(q, ask) {
		t.Errorf("Codex, where it has not been tried: %q", q)
	}

	// With a note that has no home yet the answer is asked for last.
	x.Env["BYCATCH_SESSION"] = "s-4"
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	early["session_id"] = "s-4"
	if q := claudeStop(t, x, early); !strings.Contains(q, "has no home yet") || strings.Index(q, ask) < strings.Index(q, "has no home yet") {
		t.Errorf("with a note: %q", q)
	}
}
