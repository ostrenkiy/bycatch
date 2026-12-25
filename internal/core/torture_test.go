package core

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// Whatever arguments an operation is given, it answers with a result or with an error
// of a class a caller can act on: never with an internal error, a panic or a broken
// store. One argument in three is wrong on purpose: ids of every kind and of nothing,
// empty and enormous texts, numbers out of range.
func TestOperationsSurviveAnyArguments(t *testing.T) {
	// wantKinds is how many kinds of event the barrage must leave behind to count as
	// having got past validation; a short run reaches fewer of the rare ones.
	calls, wantKinds := 3000, 18
	if testing.Short() || raceEnabled {
		calls, wantKinds = 600, 14
	}
	w := newWorld(t)
	r := rand.New(rand.NewPCG(11, 13))
	actors := []*actor{w.agent("s1"), w.agent("s2"), w.codex("s3"), w.person("maria")}
	maria := actors[3]
	// A little real content, so that some of the ids below exist.
	for i := 0; i < 6; i++ {
		maria.file("seed task " + itoa(int64(i)))
	}
	ok[api.NoteResult](maria, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "a lesson"})
	maria.ask("T-2", "a question")
	w.ranker.strong("dup", "T-1", "T-3", "T-999")

	junkIDs := []string{"", "T-999", "T-0", "T--1", "Q-1", "q2", "Q-99", "L-1", "L-7", "L-99", "none", "x",
		"T-99999999999999999999", " T-1 ", "T-1\n", "-1", "1e3", "T-1; DROP TABLE task"}
	junkTexts := []string{"", " ", "dup", "two\nlines", strings.Repeat("long ", 2000), "quote ' \" ` $(x) %s %d", "ünïcödé ✓", "\x00nul", "--flag"}
	junkNums := []int{-1, 4, 99, 1 << 30}
	// Two times in three an argument is a sensible one, so that operations get past
	// validation and meet each other's effects; the third time it is junk.
	sensible := func() bool { return r.IntN(3) != 0 }
	id := func() string {
		if sensible() {
			return ref(int64(1 + r.IntN(w.count(`SELECT count(*) FROM task`))))
		}
		return junkIDs[r.IntN(len(junkIDs))]
	}
	text := func() string {
		if sensible() {
			return "text " + itoa(int64(r.IntN(1_000_000)))
		}
		return junkTexts[r.IntN(len(junkTexts))]
	}
	num := func() int {
		if sensible() {
			return r.IntN(4)
		}
		return junkNums[r.IntN(len(junkNums))]
	}
	// An optional argument is mostly left out.
	opt := func(f func() string) string {
		if r.IntN(4) != 0 {
			return ""
		}
		return f()
	}
	some := func(f func() string) []string {
		var out []string
		for n := r.IntN(8) - 5; n > 0; n-- {
			out = append(out, f())
		}
		return out
	}
	maybe := func(s string) *string {
		if r.IntN(4) != 0 {
			return nil
		}
		return &s
	}
	maybeInt := func(n int) *int {
		if r.IntN(3) != 0 {
			return nil
		}
		return &n
	}
	flip := func() bool { return r.IntN(2) == 0 }

	for i := 0; i < calls; i++ {
		a := actors[r.IntN(len(actors))]
		switch r.IntN(13) {
		case 0:
			try[api.AddResult](a, api.OpAdd, api.AddArgs{Title: text(), Why: text(), DoneWhen: some(text), Priority: maybeInt(num()),
				Parent: opt(id), Blocks: some(id), BlockedBy: some(id), Related: some(id), Labels: some(text), Paths: some(text),
				Keywords: some(text), For: opt(text), While: opt(id), New: flip(), DupOf: opt(id)})
		case 1:
			next := flip()
			args := api.ClaimArgs{Next: next, SelfCheck: flip(), MaxTokens: num() * 100, TTLSeconds: int64(num() * 3600)}
			if !next || r.IntN(10) == 0 {
				args.Task = id()
			}
			if r.IntN(10) == 0 {
				args.Labels = []string{text()}
			}
			try[api.ClaimResult](a, api.OpClaim, args)
		case 2:
			try[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: id(), MaxTokens: num() * 200, Notes: num() - 1})
		case 3:
			kind := []string{"", "progress", "handoff", "decision", "problem", "lesson", "lesson", "x"}[r.IntN(8)]
			args := api.NoteArgs{Task: opt(id), Kind: kind, Body: text()}
			if kind == "lesson" || r.IntN(10) == 0 {
				args.LessonKind = []string{"decision", "gotcha", "howto", "x"}[r.IntN(4)]
				args.Keywords, args.Labels, args.Paths = some(text), some(text), some(text)
				if r.IntN(3) == 0 {
					args.Supersedes = "L-" + itoa(int64(1+r.IntN(1+w.count(`SELECT count(*) FROM note`))))
				}
			}
			try[api.NoteResult](a, api.OpNote, args)
		case 4:
			var drops []int
			for n := r.IntN(3); n > 0; n-- {
				drops = append(drops, num())
			}
			try[api.UpdateResult](a, api.OpUpdate, api.UpdateArgs{Task: id(), Title: maybe(text()), Why: maybe(text()), Priority: maybeInt(num()),
				Parent: maybe(id()), AddDoneWhen: some(text), DropDoneWhen: drops, AddBlocks: some(id), DropBlocks: some(id),
				AddBlockedBy: some(id), DropBlockedBy: some(id), AddRelated: some(id), DropRelated: some(id), AddLabels: some(text),
				DropLabels: some(text), AddPaths: some(text), DropPaths: some(text), AddKeywords: some(text), DropKeywords: some(text),
				Release: r.IntN(5) == 0})
		case 5:
			try[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: id(), Outcome: text(), Evidence: text(), SelfCheck: flip()})
		case 6:
			try[api.ReopenResult](a, api.OpReopen, api.ReopenArgs{Task: id(), Because: text()})
		case 7:
			args := api.CancelArgs{Task: id(), Reason: opt(text), DupOf: opt(id), For: opt(text)}
			if r.IntN(6) == 0 {
				args.Confirmed = "Q-" + itoa(int64(1+r.IntN(1+w.count(`SELECT count(*) FROM question`))))
			}
			try[api.CancelResult](a, api.OpCancel, args)
		case 8:
			try[api.AskResult](a, api.OpAsk, api.AskArgs{Task: opt(id), Text: text(), Kind: []string{"", "question", "problem", "approval", "x"}[r.IntN(5)], General: r.IntN(6) == 0})
		case 9:
			q := "Q-" + itoa(int64(1+r.IntN(1+w.count(`SELECT count(*) FROM question`))))
			if !sensible() {
				q = id()
			}
			try[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: q, Text: text(), For: opt(text), Withdraw: r.IntN(4) == 0})
		case 10:
			try[api.ReadyResult](a, api.OpReady, api.ReadyArgs{Limit: num(), Labels: some(text)})
		case 11:
			try[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{Reason: text()})
		case 12:
			w.advance(time.Duration(r.IntN(6)) * time.Hour)
		}
		if t.Failed() {
			t.Fatalf("stopped after call %d", i)
		}
	}
	// Enough of it got through to mean something.
	t.Logf("events by op: %v", w.rows(`SELECT op || ' ' || count(*) FROM event GROUP BY op ORDER BY op`))
	if kinds := w.count(`SELECT count(DISTINCT op) FROM event`); kinds < wantKinds {
		t.Errorf("only %d kinds of event were logged; the barrage does not get past validation often enough", kinds)
	}
	checkAgainstViews(t, w, "after the barrage")
	checkInvariants(t, w)
	if got := w.one(`PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity check: %s", got)
	}
	if got := w.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
		t.Errorf("foreign key violations: %v", got)
	}
}
