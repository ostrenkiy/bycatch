package cli

import (
	"encoding/json"
	"math/rand"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// writeRandomAnswer is what the core answers in TestWriteCommandsTakeAnything: nothing
// at all, a conflict, or a plausible result of the operation.
func writeRandomAnswer(rng *rand.Rand, op string) (any, error) {
	switch rng.Intn(4) {
	case 0:
		return map[string]any{}, nil
	case 1:
		return nil, api.Errorf(api.CodeConflict, "T-41 is held by session b7c1 (codex)").Hint("try another")
	}
	return writeFullAnswer(op, rng.Intn), nil
}

// writeFullAnswer is a plausible result of one of the ten operations, with its
// consequences filled in. pick chooses among the forms the result can take.
func writeFullAnswer(op string, pick func(n int) int) any {
	task := api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady}
	brief := &api.Brief{Task: api.TaskDetail{TaskSummary: task, Why: "First.\n\nSecond."}, Notes: []api.Note{{Kind: api.NoteProgress, Body: "a\n\nb", Actor: "ana"}}}
	q := writeRaisedQ
	switch op {
	case api.OpAdd:
		return api.AddResult{Created: &task, Split: "T-12", Raised: []api.Question{q}, Hints: []string{"a hint"}}
	case api.OpClaim:
		if pick(2) == 0 {
			return api.ClaimResult{Queue: &api.QueueCounts{}, Held: []api.TaskSummary{task}}
		}
		return api.ClaimResult{Claimed: true, Brief: brief, AlsoHeld: []api.TaskSummary{task}, Skipped: []api.Skipped{{ID: "T-1", Reason: "you released it"}}}
	case api.OpShow:
		switch pick(3) {
		case 0:
			return api.ShowResult{Brief: brief}
		case 1:
			return api.ShowResult{Question: &q}
		}
		return api.ShowResult{Lesson: &api.Lesson{ID: "L-3", Kind: api.LessonGotcha, Body: "a\n\nb"}}
	case api.OpNote:
		return api.NoteResult{NoteID: 7, Task: "T-41", Kind: api.NoteProblem, Released: true, Raised: []api.Question{q}}
	case api.OpUpdate:
		return api.UpdateResult{Task: task, Changed: []string{"priority"}, Released: true}
	case api.OpDone:
		return api.DoneResult{Task: task, Check: api.CheckSelf, NowReady: []api.TaskSummary{task}}
	case api.OpReopen:
		return api.ReopenResult{Task: task, Undid: "merge", Restored: []string{"blocks T-60"}, Reopened: []string{"T-12"}, CheckFailed: "T-12"}
	case api.OpCancel:
		return api.CancelResult{Task: task, MergedInto: "T-1", Moved: []string{"blocks T-60"}, Orphans: []string{"T-2"}, Questions: []string{"Q-7"}}
	case api.OpAsk:
		return api.AskResult{Question: q, Parked: "T-52", Released: true}
	case api.OpAnswer:
		return api.AnswerResult{Question: q, Task: &task}
	}
	return map[string]any{}
}

// Whatever a caller types and whatever the core answers, these commands keep the
// promises of DESIGN section 7 ("Output"): they do not crash; a usage error says what
// to do next, in hints that never join alternatives with |; with --json, stdout is one
// JSON document and stderr is silent; text carries no blank space at a line's end; and
// an answer that says nothing is a failure, not a success with holes in it.
//
// The command lines are random but the same on every run: the seed is fixed.
func TestWriteCommandsTakeAnything(t *testing.T) {
	rng := rand.New(rand.NewSource(20261211))
	values := []string{"T-41", "t41", "41", "Q-7", "L-3", "none", "all", "", " ", "-", "--", "x", "some text", "- a bullet", "--new",
		"0", "1", "3", "4", "-1", "8h", "3d", "soon", "gotcha", "how-to", "ana", "T-41,T-42", "1,2", "two\nlines"}
	cmds := []string{"add", "claim", "show", "note", "update", "done", "reopen", "cancel", "ask", "answer"}
	flags := map[string][]string{}
	for _, name := range cmds {
		flagSet(registry[name]).VisitAll(func(f *pflag.Flag) {
			if f.Name != flagHelp {
				flags[name] = append(flags[name], f.Name)
			}
		})
	}

	seen := map[int]int{}
	for i := 0; i < 6000; i++ {
		name := cmds[rng.Intn(len(cmds))]
		args := []string{name}
		for n := rng.Intn(6); n > 0; n-- {
			switch rng.Intn(3) {
			case 0:
				args = append(args, values[rng.Intn(len(values))])
			case 1:
				args = append(args, "--"+flags[name][rng.Intn(len(flags[name]))])
			default:
				// --json stays a bare switch, so that it is plain which form the output has.
				if f := flags[name][rng.Intn(len(flags[name]))]; f != flagJSON {
					args = append(args, "--"+f+"="+values[rng.Intn(len(values))])
				}
			}
		}
		x := newTestCLI(t)
		x.Stdin = "text on stdin\n"
		x.Fake.Answer = func(op string, _ json.RawMessage) (any, error) { return writeRandomAnswer(rng, op) }
		r := x.run(args...)
		seen[r.Code]++

		fail := func(format string, a ...any) {
			t.Helper()
			t.Errorf("%q (exit %d): "+format+"\nstdout: %s\nstderr: %s", append(append([]any{args, r.Code}, a...), r.Stdout, r.Stderr)...)
		}
		if strings.Contains(r.Stdout+r.Stderr, "failed unexpectedly") {
			fail("the command crashed")
		}
		// As the framework decides it: what follows a bare -- is text, not flags.
		if wantsJSON(args) {
			var doc map[string]json.RawMessage
			if json.Unmarshal([]byte(r.Stdout), &doc) != nil || strings.Count(r.Stdout, "\n") != 1 || r.Stderr != "" {
				fail("--json did not print one document and nothing else")
			}
			if e := doc["error"]; r.Code != api.ExitOK && (e == nil || !strings.Contains(string(e), `"hints":["`)) {
				fail("a failure without an error document that carries a hint")
			}
			continue
		}
		switch r.Code {
		case api.ExitOK:
			if r.Stdout == "" || r.Stderr != "" {
				fail("a success prints its result on stdout and nothing on stderr")
			}
			for _, line := range strings.Split(r.Stdout, "\n") {
				if strings.TrimRight(line, " \t") != line {
					fail("line %q ends in blank space", line)
				}
			}
		case api.ExitUsage:
			// The core never answers with a usage error here, so this one was found
			// before anything was sent.
			if len(x.Fake.Calls) != 0 {
				fail("a usage error after the operation ran")
			}
			fallthrough
		default:
			// The message may quote an argument of several lines; the hints are the
			// lines after it, down to the last.
			lines := strings.Split(strings.TrimSuffix(r.Stderr, "\n"), "\n")
			if r.Stdout != "" || !strings.HasPrefix(lines[0], "error: ") || !strings.HasPrefix(lines[len(lines)-1], "  try: ") {
				fail("a failure prints error: and at least one try: line on stderr, nothing on stdout")
			}
			for _, line := range lines {
				if strings.HasPrefix(line, "  try: ") && strings.Contains(line, " | ") {
					fail("a hint joins alternatives with |")
				}
			}
			if r.Code == api.ExitFailure && !strings.Contains(lines[0], "answered without saying what it did") {
				fail("the only plain failure here is an answer that says nothing")
			}
		}
	}
	for _, code := range []int{api.ExitOK, api.ExitFailure, api.ExitUsage, api.ExitConflict} {
		if seen[code] == 0 {
			t.Errorf("no command line ended with exit %d: the random lines do not reach that path (%v)", code, seen)
		}
	}
	if len(seen) != 4 {
		t.Errorf("exit codes seen: %v, want only 0, 1, 2 and 6", seen)
	}
}
