package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Each text that has an agent ask the person, in an ordinary chat and in a thread of a project. The thread gets the
// same text and some lines more; without the sign, or with another value of it, nothing changes.
func TestAThreadOfAProjectAsksThroughItsReport(t *testing.T) {
	texts := func(sign string) map[string]string {
		x := askCLI(t)
		if sign != "none" {
			x.Env[envThread] = sign
		}
		out := map[string]string{}
		sortOK(t, x, "add", "Fix the export", "--why", "it loses a row", "--kind", "task", "--done-when", "it runs")
		out["prepared"] = sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana")
		out["list"] = sortOK(t, x, "sort")
		x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
		out["start"] = sortOK(t, x, "hook", "session-start", "--harness", "claude-code")
		x.Stdin = ""
		out["mine"] = sortOK(t, x, "prime", "--mine")
		return out
	}
	alone, thread := texts("none"), texts("1")
	for _, other := range []string{"", "0", "true"} {
		for name, text := range texts(other) {
			if text != alone[name] {
				t.Errorf("%s with the sign %q:\n%s\nwithout it:\n%s", name, other, text, alone[name])
			}
		}
	}
	for name, text := range alone {
		if strings.Contains(text, "coordinator") || strings.Contains(text, "thread of a project") {
			t.Errorf("%s: an ordinary chat hears of threads:\n%s", name, text)
		}
		if !strings.Contains(thread[name], "coordinator gave you the work") && !strings.Contains(thread[name], "Did its coordinator give you the work") {
			t.Errorf("%s: a thread hears nothing:\n%s", name, thread[name])
		}
		for _, line := range strings.Split(text, "\n") {
			if !strings.Contains(thread[name], line) {
				t.Errorf("%s: the thread lacks %q", name, line)
			}
		}
	}
}

// Seen on 2026-12-29: a thread had named the note in a message that went out through a tool. The hook said that
// it had not, and an agent that obeys sends the person the same message again.
func TestTheEndOfAThreadDoesNotJudgeAReplyItCannotSee(t *testing.T) {
	for _, thread := range []bool{true, false} {
		x := askCLI(t)
		sortOK(t, x, "add", "Fix the export", "--why", "it loses a row", "--kind", "task", "--done-when", "it runs")
		sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana")
		x.Env[project.EnvSession] = testSession
		sortOK(t, x, "sort", "--done", "B-1", "--proof", "fixed in 3e9716e")
		if thread {
			x.Env[envThread] = "1"
		}
		said := toldStop(t, x, map[string]any{"session_id": testSession, "transcript_path": ""})
		if asked := strings.Contains(said, "not named in the reply"); asked == thread {
			t.Errorf("thread %v: %q", thread, said)
		}
	}
}
