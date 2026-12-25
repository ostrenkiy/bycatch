package core

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The budget of a brief (DESIGN section 5, show). MaxTokens is counted as the summed
// length of the result's text fields divided by four. Never cut: the title, done-when,
// questions with their answers, and the latest handoff note an actor wrote. Cut, in
// this order, until it fits: automatic notes; history beyond 3; lessons beyond 3; notes
// beyond the 3 newest; linked-task lists beyond 10 each; the ancestors' why; other note
// bodies (to 300 characters, marked Cut); the tail of the task's why.

func words(prefix string, n int) string {
	var b strings.Builder
	b.WriteString(prefix)
	for i := 0; b.Len() < n; i++ {
		b.WriteString(" word")
		b.WriteString(itoa(int64(i)))
	}
	return b.String()
}

// realHandoff is longer than the 300 characters other note bodies are cut to: the
// latest handoff an actor wrote must come through whole.
var realHandoff = words("HANDOFF: reproduced with -count=50; the shared clock in auth_test.go is the suspect.", 520)

// bigTask builds a task with something for every step of the cut order to remove.
func bigTask(t *testing.T) (*world, *actor, string) {
	w := newWorld(t)
	maria := w.person("maria")
	top := maria.file("Top goal", withWhy(words("TOPWHY", 600)), withDoneWhen("top criterion"))
	mid := maria.file("Sub-goal", withParent(top), withWhy(words("MIDWHY", 600)), withDoneWhen("mid criterion"))
	task := maria.file("The task", withParent(mid), withWhy(words("TASKWHY", 3000)),
		withDoneWhen("CRITERION-ONE passes 50 consecutive runs", "CRITERION-TWO root cause noted"),
		withLabels("ci"), withKeywords("flaky"))
	for i := 0; i < 12; i++ {
		maria.file("Waiter "+itoa(int64(i)), blockedBy(task))
	}

	s1, s2, s3 := w.agent("s1"), w.agent("s2"), w.agent("s3")
	s1.claim(task)
	s1.handoff(task, realHandoff) // the latest handoff an actor wrote
	s2.claim(task)
	s2.endSession() // an automatic "ended without handoff" note, newer than the real one
	s3.claim(task)
	for i := 0; i < 6; i++ {
		s3.note(task, words("PROGRESS-"+itoa(int64(i)), 700))
	}

	// Three lessons, which the ranker says match.
	var lessons []int64
	for i := 0; i < 3; i++ {
		res := ok[api.NoteResult](maria, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha,
			Body: words("LESSON-"+itoa(int64(i)), 200), Keywords: []string{"flaky"}})
		lessons = append(lessons, res.NoteID)
	}
	w.ranker.lessons = map[string][]int64{"*": lessons}

	// The first question parks s3's claim: the sixth history line, and not a bounce.
	answered := s3.ask(task, "ANSWERED-QUESTION: which clock?").Question.ID
	maria.answer(answered, words("THE-ANSWER: the wall clock,", 400))
	s3.ask(task, "OPEN-QUESTION: may the test be quarantined?")
	return w, s3, task
}

// cutSteps reports which steps of the cut order a brief shows signs of, in order.
func cutSteps(b api.Brief) [8]bool {
	var s [8]bool
	auto := false
	cut := false
	for _, n := range b.Notes {
		auto = auto || n.Auto
		cut = cut || n.Cut
	}
	s[0] = !auto
	s[1] = len(b.History) <= 3
	s[2] = len(b.Lessons) <= 3 // never more than three are loaded
	s[3] = len(b.Notes) <= 4   // the three newest, plus the protected handoff
	s[4] = len(b.Blocks) <= 10
	s[5] = b.Goals[0].Why == "" && b.Goals[1].Why == ""
	s[6] = cut
	s[7] = !strings.HasSuffix(b.Task.Why, "word"+lastWordNumber(b.Task.Why)) || strings.HasSuffix(b.Task.Why, "…")
	return s
}

func lastWordNumber(s string) string {
	i := strings.LastIndex(s, "word")
	if i < 0 {
		return ""
	}
	return strings.TrimSuffix(s[i+4:], "…")
}

func TestBriefBudgetCutOrder(t *testing.T) {
	if raceEnabled {
		t.Skip("builds some two thousand briefs on one goroutine")
	}
	w, a, task := bigTask(t)
	show := func(maxTokens, notes int) api.Brief {
		return *ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: task, MaxTokens: maxTokens, Notes: notes}).Brief
	}
	full := show(1_000_000, 0)
	fullSize := briefSize(&full)
	if full.Omitted != nil {
		t.Fatalf("with an unlimited budget something was omitted: %+v", full.Omitted)
	}
	if len(full.Notes) != 8 || len(full.History) < 6 || len(full.Blocks) != 12 || len(full.Lessons) != 3 ||
		len(full.Goals) != 2 || len(full.Questions) != 2 {
		t.Fatalf("the fixture is not what the test assumes: %d notes, %d history, %d blocks, %d lessons, %d goals, %d questions",
			len(full.Notes), len(full.History), len(full.Blocks), len(full.Lessons), len(full.Goals), len(full.Questions))
	}
	_ = w

	// Walk the budget down from "everything fits" to nothing. At each budget, note how
	// many steps of the order were applied and what size the brief has.
	sizeAfter := map[int]int{0: fullSize} // steps applied -> size of the brief (constant per step, except the last)
	prev := 0
	// The step is two tokens: the smallest thing a step removes here is the 21 bytes of
	// the automatic note, and the walk must land inside every such window.
	for tokens := fullSize/4 + 50; tokens >= 0; tokens -= 2 {
		if tokens == 0 {
			tokens = 1 // 0 means the default budget
		}
		b := show(tokens, 0)
		steps := cutSteps(b)
		applied := 0
		for i, on := range steps {
			if i == 2 {
				continue // "lessons beyond 3" never has anything to cut
			}
			if on {
				applied = i + 1
			}
		}
		// The steps taken are a prefix of the order: nothing later is cut while
		// something earlier is still whole.
		for i := 0; i < applied; i++ {
			if i != 2 && !steps[i] {
				t.Fatalf("budget %d: step %d was applied but step %d was not: %v", tokens, applied, i+1, steps)
			}
		}
		if applied < prev {
			t.Fatalf("budget %d: fewer steps (%d) than at a larger budget (%d)", tokens, applied, prev)
		}
		prev = applied
		size := briefSize(&b)
		// The last step cuts the why to fit exactly, down to the head it always keeps.
		if applied == 8 && len(b.Task.Why) > keepWhy+len(cutMark) && size > tokens*4 {
			t.Errorf("budget %d: %d bytes of text although the why (%d bytes) could be cut further", tokens, size, len(b.Task.Why))
		}
		if applied < 8 {
			if size > tokens*4 {
				t.Errorf("budget %d: the brief has %d bytes of text and steps remain", tokens, size)
			}
			if s, seen := sizeAfter[applied]; seen && s != size {
				t.Errorf("budget %d: size %d after %d steps, but %d at another budget", tokens, size, applied, s)
			}
			sizeAfter[applied] = size
		}
		// No step is taken that was not needed: the brief as it was one step earlier
		// did not fit.
		if applied > 0 {
			before := applied - 1
			if before == 3 {
				before = 2 // step 3 changes nothing, so step 2's size is the one before step 4
			}
			if s, seen := sizeAfter[before]; seen && s <= tokens*4 {
				t.Errorf("budget %d: step %d was applied although the brief fit after step %d (%d bytes)", tokens, applied, before, s)
			}
		}

		// Never cut, at any budget.
		if b.Task.Title != "The task" || len(b.Task.DoneWhen) != 2 ||
			b.Task.DoneWhen[0].Text != "CRITERION-ONE passes 50 consecutive runs" || b.Task.DoneWhen[1].Text != "CRITERION-TWO root cause noted" {
			t.Fatalf("budget %d: title or done-when was cut: %q %v", tokens, b.Task.Title, b.Task.DoneWhen)
		}
		if len(b.Questions) != 2 || b.Questions[0].Text != "OPEN-QUESTION: may the test be quarantined?" ||
			b.Questions[1].Answer != full.Questions[1].Answer {
			t.Fatalf("budget %d: a question or its answer was cut: %+v", tokens, b.Questions)
		}
		kept := false
		for _, n := range b.Notes {
			kept = kept || (n.Body == realHandoff && !n.Cut && n.Kind == api.NoteHandoff && !n.Auto)
		}
		if !kept {
			t.Fatalf("budget %d: the latest handoff an actor wrote is gone or cut: %+v", tokens, b.Notes)
		}
		if len(b.Goals) != 2 || b.Goals[0].Title != "Sub-goal" || len(b.Goals[0].DoneWhen) != 1 {
			t.Fatalf("budget %d: the ancestors lost more than their why: %+v", tokens, b.Goals)
		}
		if !strings.HasPrefix(b.Task.Why, "TASKWHY") || len(b.Task.Why) < keepWhy {
			t.Fatalf("budget %d: the head of the why is gone: %q", tokens, b.Task.Why)
		}

		// Omitted counts what went.
		om := api.Omitted{}
		if b.Omitted != nil {
			om = *b.Omitted
		}
		if want := len(full.Notes) - len(b.Notes); om.Notes != want {
			t.Errorf("budget %d: omitted.notes = %d, want %d", tokens, om.Notes, want)
		}
		if want := len(full.History) - len(b.History); om.History != want {
			t.Errorf("budget %d: omitted.history = %d, want %d", tokens, om.History, want)
		}
		if want := len(full.Blocks) - len(b.Blocks); om.Links != want {
			t.Errorf("budget %d: omitted.links = %d, want %d", tokens, om.Links, want)
		}
		if want := steps[5] || b.Task.Why != full.Task.Why; om.WhyCut != want {
			t.Errorf("budget %d: omitted.why_cut = %v, want %v", tokens, om.WhyCut, want)
		}
		if (b.Omitted == nil) != (om == api.Omitted{}) {
			t.Errorf("budget %d: omitted is %+v", tokens, b.Omitted)
		}
		if tokens == 1 {
			break
		}
	}
	// Every step was exercised.
	for _, k := range []int{0, 1, 2, 4, 5, 6, 7} {
		if _, seen := sizeAfter[k]; !seen {
			t.Errorf("no budget stopped after exactly %d steps; the fixture does not exercise the order", k)
		}
	}
	if prev != 8 {
		t.Errorf("the smallest budget applied %d steps, want all 8", prev)
	}

	// What each step leaves, at the smallest budget: three notes plus the handoff, with
	// the other bodies cut to 300 characters and marked.
	small := show(1, 0)
	if len(small.Notes) != 4 || len(small.History) != 3 || len(small.Blocks) != 10 {
		t.Errorf("smallest brief: %d notes, %d history lines, %d blocked tasks", len(small.Notes), len(small.History), len(small.Blocks))
	}
	for _, n := range small.Notes {
		if n.Body == realHandoff {
			continue
		}
		if !n.Cut || len([]rune(n.Body)) != 300 || !strings.HasSuffix(n.Body, "…") {
			t.Errorf("a note body after the cut: cut=%v, %d characters", n.Cut, len([]rune(n.Body)))
		}
	}
	// A brief still over budget after the last step is returned as it is.
	if briefSize(&small) <= 4 {
		t.Errorf("the smallest brief fits in one token: the test checks nothing")
	}

	// --notes all exempts notes from the cut.
	all := show(1, -1)
	if len(all.Notes) != len(full.Notes) {
		t.Errorf("--notes all: %d notes, want all %d", len(all.Notes), len(full.Notes))
	}
	for i, n := range all.Notes {
		if n.Cut || n.Body != full.Notes[i].Body {
			t.Errorf("--notes all: note %d was cut", i)
		}
	}
	if all.Omitted == nil || all.Omitted.Notes != 0 || len(all.History) != 3 {
		t.Errorf("--notes all: omitted %+v, history %d; the rest is still cut", all.Omitted, len(all.History))
	}

	// --notes N lists the N newest and still keeps the handoff.
	two := show(1_000_000, 2)
	if len(two.Notes) != 3 || two.Notes[2].Body != realHandoff || two.Omitted == nil || two.Omitted.Notes != 5 {
		t.Errorf("--notes 2: %d notes, omitted %+v", len(two.Notes), two.Omitted)
	}

	// The default budget is 1500 tokens.
	def := *ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: task}).Brief
	if got := briefSize(&def); got > defaultBriefTokens*4 {
		t.Errorf("default budget: %d bytes of text, want at most %d", got, defaultBriefTokens*4)
	}
	if got := briefSize(&def); got < defaultBriefTokens*4-800 {
		t.Errorf("default budget: only %d bytes of text were kept of %d allowed", got, defaultBriefTokens*4)
	}
	fails(a, api.OpShow, api.ShowArgs{ID: task, MaxTokens: -1}, api.CodeUsage)
	fails(a, api.OpShow, api.ShowArgs{ID: task, Notes: -2}, api.CodeUsage)
}

// The same cut applies to the brief a claim returns.
func TestClaimBriefHonoursBudget(t *testing.T) {
	w, _, task := bigTask(t)
	maria := w.person("maria")
	for _, q := range w.rows(`SELECT 'Q-' || id FROM question WHERE status = 'open'`) {
		maria.answer(q, "Yes.")
	}
	res := ok[api.ClaimResult](w.agent("fresh"), api.OpClaim, api.ClaimArgs{Task: task, MaxTokens: 1200})
	if got := briefSize(res.Brief); got > 1200*4 {
		t.Errorf("claim with a 1200-token budget returned %d bytes of text", got)
	}
	if res.Brief.Omitted == nil || res.Brief.Omitted.Notes == 0 {
		t.Errorf("omitted: %+v", res.Brief.Omitted)
	}
	// The repeat of the claim returns the same brief under the same budget.
	again := ok[api.ClaimResult](w.agent("fresh"), api.OpClaim, api.ClaimArgs{Task: task, MaxTokens: 1200})
	if !again.Already || briefSize(again.Brief) != briefSize(res.Brief) {
		t.Errorf("repeated claim: already %v, %d bytes against %d", again.Already, briefSize(again.Brief), briefSize(res.Brief))
	}
}

// The loading caps: a task with more linked tasks or history than a brief would ever
// show does not load them all, and counts what it left out.
func TestBriefLoadingCaps(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	goal := a.file("goal")
	for i := 0; i < maxLinkedLoaded+7; i++ {
		a.file("child "+itoa(int64(i)), withParent(goal))
	}
	b := *ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: goal, MaxTokens: 1_000_000}).Brief
	if len(b.Children) != maxLinkedLoaded || b.Omitted == nil || b.Omitted.Links != 7 {
		t.Errorf("%d children listed, omitted %+v; want %d and 7 left out", len(b.Children), b.Omitted, maxLinkedLoaded)
	}

	task := a.file("busy task")
	// One session that keeps coming back: each release is forgiven by its next claim,
	// so the retry cap stays out of the way.
	for i := 0; i < maxHistoryLoaded; i++ {
		a.claim(task)
		a.endSession()
	}
	total := w.count(`SELECT count(*) FROM event WHERE task_id = ? AND op IN ('claim','release')`, num(task))
	b = *ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: task, MaxTokens: 1_000_000}).Brief
	if len(b.History) != maxHistoryLoaded || b.Omitted == nil || b.Omitted.History != total-maxHistoryLoaded {
		t.Errorf("%d history lines, omitted %+v; want %d and %d left out", len(b.History), b.Omitted, maxHistoryLoaded, total-maxHistoryLoaded)
	}
}
