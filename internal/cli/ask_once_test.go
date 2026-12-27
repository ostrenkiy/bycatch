package cli

import (
	"strings"
	"testing"
)

// A question that waits is not put to a person in chat after chat, and one that they hand back is decided.
func TestAQuestionIsAskedOnce(t *testing.T) {
	x := sortCLI(t)
	sortOK(t, x, "add", "Fix the flaky login test", "--why", "it fails about one run in ten")
	if got := sortOK(t, x, "prime"); strings.Contains(got, leftOnce) {
		t.Errorf("nothing waits, and the brief speaks of it:\n%s", got)
	}
	sortOK(t, x, "add", "Keep the v1 API, or may it break?", "--why", "two customers use it", "--kind", "question")
	x.Stdin = leftHookInput(t, x, map[string]any{"source": "startup"})
	if got := sortOK(t, x, "hook", "session-start", "--harness", "claude-code"); !strings.Contains(got, leftOnce+leftToYou) {
		t.Errorf("the brief lets a session ask again:\n%s", got)
	}
	sortOK(t, x, "sort", "B-2", "--answer", "do as you think best", "--owner", "Ada")
	if got := sortOK(t, x, "prime", "--mine"); !strings.Contains(got, leftToYou) {
		t.Errorf("nothing says what to do with a question that was handed back:\n%s", got)
	}
}
