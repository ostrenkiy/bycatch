package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// briefDesign is the brief of the transcript in DESIGN section 7 ("Text shapes"): T-41,
// claimed by the calling session, with a goal, a handoff from the session before, a
// lesson and two notes left out by the budget.
func briefDesign() *api.Brief {
	return &api.Brief{
		Task: api.TaskDetail{
			TaskSummary: api.TaskSummary{
				ID: "T-41", Title: "Fix flaky login test", Status: api.StatusActive, State: api.StateActive,
				Priority: 1, EffectivePriority: 1, Parent: "T-12",
				Claim:     &api.Claim{Session: testSession, Actor: testActor, ClaimedAt: testNow, ExpiresAt: testNow.Add(8 * time.Hour), Yours: true},
				CreatedAt: writeAgo(3 * 24 * time.Hour),
			},
			Why:       "Fails about 1 run in 10 on CI; blocks merges.",
			DoneWhen:  []api.Criterion{{N: 1, Text: "passes 50 consecutive local runs"}, {N: 2, Text: "root cause noted"}},
			Origin:    api.Origin{Kind: api.KindAgent, Actor: "claude-code", Session: "a3f2"},
			UpdatedAt: writeAgo(3 * 24 * time.Hour),
		},
		Goals: []api.GoalRef{{ID: "T-12", Title: "Stabilise CI", Status: api.StatusOpen, DoneWhen: []api.Criterion{{N: 1, Text: "main is green 20 runs in a row"}}}},
		Notes: []api.Note{
			{ID: 8, Task: "T-41", Kind: api.NoteHandoff, Body: "Reproduced with -count=50; suspect shared clock in auth_test.go.", Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1", CreatedAt: writeAgo(2 * time.Hour)},
			{ID: 7, Task: "T-41", Kind: api.NoteProgress, Body: "bisected to commit 4e1f", Actor: "claude-code", ActorKind: api.KindAgent, Session: "a3f2", CreatedAt: writeAgo(5 * time.Hour)},
		},
		Lessons: []api.Lesson{{ID: "L-3", Kind: api.LessonGotcha, Body: "tests share a package-level clock; reset it in TestMain", Actor: "codex", CreatedAt: writeAgo(9 * 24 * time.Hour)}},
		History: []api.Event{
			{ID: 31, At: writeAgo(2 * time.Hour), Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1", Op: "release", Task: "T-41", Summary: "released by b7c1 with a handoff"},
			{ID: 22, At: writeAgo(5 * time.Hour), Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1", Op: "claim", Task: "T-41", Summary: "claimed by b7c1"},
		},
		Omitted: &api.Omitted{Notes: 2},
	}
}

// briefDesignText is that brief as text. It is the transcript of DESIGN section 7 line
// for line, plus the line that says who filed the task.
const briefDesignText = `T-41  p1  "Fix flaky login test"   active, yours
goal     T-12 "Stabilise CI" — done when: main is green 20 runs in a row
why      Fails about 1 run in 10 on CI; blocks merges.
done when
  1. passes 50 consecutive local runs
  2. root cause noted
handoff  b7c1, 2h ago: Reproduced with -count=50; suspect shared clock in auth_test.go.
notes    progress a3f2 5h ago: bisected to commit 4e1f
lessons  L-3 gotcha: tests share a package-level clock; reset it in TestMain
history  released by b7c1 with a handoff 2h ago · claimed by b7c1 5h ago
filed    3d ago by claude-code, session a3f2
omitted  2 notes · see: {cmd} show T-41 --notes all
`

func TestBriefDesignShape(t *testing.T) {
	writeSame(t, "the brief of DESIGN section 7", briefText(testNow, briefDesign(), 0), briefDesignText)
}

// Every part of a Brief has a place in the text: nothing the core sends is dropped.
func TestBriefEverySection(t *testing.T) {
	closed, answered := writeAgo(26*time.Hour), writeAgo(24*time.Hour)
	b := &api.Brief{
		Task: api.TaskDetail{
			TaskSummary: api.TaskSummary{
				ID: "T-41", Title: "Fix flaky login test", Status: api.StatusActive, State: api.StateActive,
				Priority: 3, EffectivePriority: 0, Parent: "T-12", Labels: []string{"ci", "flaky"},
				Claim:     &api.Claim{Session: "b7c1", Actor: "codex", ClaimedAt: writeAgo(40 * time.Minute), ExpiresAt: testNow.Add(8 * time.Hour)},
				CreatedAt: writeAgo(72 * time.Hour),
			},
			Why:       "Fails about 1 run in 10 on CI; blocks merges.\nSeen since the clock refactor.",
			DoneWhen:  []api.Criterion{{N: 1, Text: "passes 50 consecutive local runs"}, {N: 3, Text: "root cause noted\nin the task"}},
			Paths:     []string{"internal/auth/login_test.go", "internal/clock"},
			Keywords:  []string{"flake", "intermittent"},
			Aliases:   []string{"Login test fails randomly"},
			Origin:    api.Origin{Kind: api.KindAgent, Actor: "claude-code", For: "ana", Session: "a3f2", Task: "T-9"},
			Bounces:   2,
			UpdatedAt: writeAgo(40 * time.Minute),
		},
		Goals: []api.GoalRef{
			{ID: "T-12", Title: "Stabilise CI", Status: api.StatusOpen, Why: "CI flakes cost\nan hour a day", DoneWhen: []api.Criterion{{N: 1, Text: "main is green 20 runs in a row"}}},
			{ID: "T-3", Title: "Ship v1", Status: api.StatusCanceled, DoneWhen: []api.Criterion{{N: 1, Text: "tagged"}, {N: 2, Text: "announced"}}},
		},
		BlockedBy: []api.TaskSummary{{ID: "T-52", Title: "Bump parser dependency", Status: api.StatusOpen, State: api.StateReady, Priority: 3, EffectivePriority: 0}},
		Blocks:    []api.TaskSummary{{ID: "T-60", Title: "Ship the release", Status: api.StatusOpen, State: api.StateBlocked}},
		Children: []api.TaskSummary{
			{ID: "T-70", Title: "Pin the clock", Status: api.StatusDone, State: api.StateDone, Priority: 2, EffectivePriority: 2, Outcome: "clock pinned in auth tests", ClosedAt: &closed},
			{ID: "T-71", Title: "Reset state in TestMain", Status: api.StatusActive, State: api.StateActive, Priority: 2, EffectivePriority: 2,
				Claim: &api.Claim{Session: "0b5c6f0e-7d1a-4c3b-9a2e-5f6d7c8b9a01", Actor: "claude-code", ExpiresAt: testNow.Add(time.Hour)}},
			{ID: "T-72", Title: "Write it up", Status: api.StatusActive, State: api.StateActive, Priority: 2, EffectivePriority: 2,
				Claim: &api.Claim{Session: testSession, Actor: testActor, ExpiresAt: testNow.Add(time.Hour), Yours: true}},
		},
		Related: []api.TaskSummary{{ID: "T-87", Title: "Login test fails randomly on Windows", Status: api.StatusCanceled, State: api.StateCanceled, Priority: 2, EffectivePriority: 2}},
		Questions: []api.Question{
			{ID: "Q-7", Task: "T-41", Kind: api.QuestionKindQuestion, Text: "Keep the v1 API,\nor may it break?", Status: api.QuestionOpen, Open: true,
				Source: api.QuestionSourceAsked, Blocks: 4, AskedBy: "claude-code", AskedKind: api.KindAgent, AskedSession: "a3f2", AskedAt: writeAgo(48 * time.Hour)},
			{ID: "Q-5", Task: "T-41", Kind: api.QuestionKindApproval, Text: "May the retry wrapper go?", Status: api.QuestionAnswered, Answer: "Yes, remove it.\nKeep the metric.",
				Source: api.QuestionSourceAsked, AskedBy: "codex", AskedKind: api.KindAgent, AskedSession: "b7c1", AskedAt: writeAgo(72 * time.Hour),
				AnsweredBy: "claude-code", AnsweredFor: "ana", AnsweredAt: &answered},
			{ID: "Q-4", Task: "T-41", Kind: api.QuestionKindProblem, Text: "CI token expired", Status: api.QuestionWithdrawn, Answer: "it was rotated in the meantime",
				Source: api.QuestionSourceAsked, AskedBy: "codex", AskedKind: api.KindAgent, AskedSession: "b7c1", AskedAt: writeAgo(96 * time.Hour),
				AnsweredBy: "codex", AnsweredAt: &answered},
		},
		Notes: []api.Note{
			{ID: 9, Kind: api.NoteHandoff, Body: "ended without handoff", Auto: true, Actor: brand.SystemActor(), ActorKind: api.KindAgent, Session: "c9d0", CreatedAt: writeAgo(time.Hour)},
			{ID: 8, Kind: api.NoteHandoff, Body: "Reproduced with -count=50.\n- suspect the shared clock\n- next: reset it in TestMain\n", Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1", CreatedAt: writeAgo(2 * time.Hour)},
			{ID: 7, Kind: api.NoteProgress, Body: "bisected to commit 4e1f\nit is the clock refactor", Actor: "claude-code", ActorKind: api.KindAgent, Session: "a3f2", CreatedAt: writeAgo(5 * time.Hour)},
			{ID: 6, Kind: api.NoteDecision, Body: "keep the retry wrapper for now", Cut: true, Actor: "ana", ActorKind: api.KindPerson, CreatedAt: writeAgo(6 * time.Hour)},
			{ID: 5, Kind: api.NoteHandoff, Body: "an older handoff", Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1", CreatedAt: writeAgo(30 * time.Hour)},
		},
		Lessons: []api.Lesson{
			{ID: "L-3", Kind: api.LessonGotcha, Body: "tests share a package-level clock; reset it in TestMain"},
			{ID: "L-8", Kind: api.LessonHowTo, Body: "run the auth tests with\n-count=50 to see the flake"},
		},
		History: []api.Event{
			{ID: 30, At: writeAgo(40 * time.Minute), Op: "claim", Summary: "claimed by b7c1"},
			{ID: 20, At: writeAgo(2 * time.Hour), Op: "release", Summary: "released by b7c1 with a handoff"},
			{ID: 10, At: writeAgo(5 * time.Hour), Op: "expire"},
		},
		Omitted: &api.Omitted{Notes: 2, Lessons: 1, History: 4, Links: 3, WhyCut: true},
	}
	want := `T-41  p3→p0  "Fix flaky login test"   active, held by b7c1 (codex) until 22:10 UTC · bounced 2 times
goal     T-12 "Stabilise CI" — done when: main is green 20 runs in a row
           why: CI flakes cost an hour a day
         T-3 "Ship v1" (canceled) — done when: 1. tagged; 2. announced
why      Fails about 1 run in 10 on CI; blocks merges.
         Seen since the clock refactor.
done when
  1. passes 50 consecutive local runs
  3. root cause noted
     in the task
paths    internal/auth/login_test.go, internal/clock
blocked by
  T-52  p3→p0  "Bump parser dependency"  ready
blocks
  T-60  p0  "Ship the release"  blocked
children
  T-70  p2  "Pin the clock"            done: clock pinned in auth tests
  T-71  p2  "Reset state in TestMain"  active, held by 0b5c6f0e (claude-code)
  T-72  p2  "Write it up"              active, yours
related
  T-87  p2  "Login test fails randomly on Windows"  canceled
questions
  Q-7 "Keep the v1 API, or may it break?"  open · asked 2d ago by a3f2 · blocks 4
  Q-5 approval "May the retry wrapper go?"  answered 1d ago by claude-code for ana
      answer: Yes, remove it.
              Keep the metric.
  Q-4 problem "CI token expired"  withdrawn 1d ago by codex
      reason: it was rotated in the meantime
handoff  b7c1, 2h ago: Reproduced with -count=50.
         - suspect the shared clock
         - next: reset it in TestMain
notes    handoff {cmd} 1h ago: ended without handoff
         progress a3f2 5h ago: bisected to commit 4e1f
           it is the clock refactor
         decision ana 6h ago: keep the retry wrapper for now [cut]
         handoff b7c1 1d ago: an older handoff
lessons  L-3 gotcha: tests share a package-level clock; reset it in TestMain
         L-8 howto: run the auth tests with -count=50 to see the flake
history  claimed by b7c1 40m ago · released by b7c1 with a handoff 2h ago · expire 5h ago
filed    3d ago by claude-code for ana, session a3f2, while on T-9 · updated 40m ago
labels   ci, flaky
keywords flake, intermittent
aliases  "Login test fails randomly"
omitted  2 notes · 1 note shortened · 1 lesson · 4 history lines · 3 linked tasks · why shortened · see: {cmd} show T-41 --notes all --max-tokens 6000
`
	writeSame(t, "a brief with every section", briefText(testNow, b, 0), want)
}

// The task line of a brief: the state, who holds the task, how long ago it closed.
func TestBriefTaskLine(t *testing.T) {
	closed := writeAgo(3 * 24 * time.Hour)
	base := api.TaskSummary{ID: "T-41", Title: "Fix flaky login test", Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2}
	with := func(change func(*api.TaskDetail)) api.TaskDetail {
		t := api.TaskDetail{TaskSummary: base}
		change(&t)
		return t
	}
	tests := []struct {
		name string
		task api.TaskDetail
		want string
	}{
		{"ready", with(func(t *api.TaskDetail) {}), `T-41  p2  "Fix flaky login test"   ready`},
		{"a state the core derives", with(func(t *api.TaskDetail) { t.State = api.StateNoCriteria }), `T-41  p2  "Fix flaky login test"   no-criteria`},
		{"held by the caller: no expiry, every command renews it", with(func(t *api.TaskDetail) {
			t.Status, t.State = api.StatusActive, api.StateActive
			t.Claim = &api.Claim{Session: testSession, Actor: testActor, ExpiresAt: testNow.Add(time.Hour), Yours: true}
		}), `T-41  p2  "Fix flaky login test"   active, yours`},
		{"held by another session, expiring tomorrow", with(func(t *api.TaskDetail) {
			t.Status, t.State = api.StatusActive, api.StateActive
			t.Claim = &api.Claim{Session: "b7c1", Actor: "codex", ExpiresAt: testNow.Add(20 * time.Hour)}
		}), `T-41  p2  "Fix flaky login test"   active, held by b7c1 (codex) until Jan 6 10:10 UTC`},
		{"done, with who closed it", with(func(t *api.TaskDetail) {
			t.Status, t.State, t.ClosedAt, t.ClosedBy = api.StatusDone, api.StateDone, &closed, "0b5c6f0e-7d1a-4c3b-9a2e-5f6d7c8b9a01"
		}), `T-41  p2  "Fix flaky login test"   done 3d ago by 0b5c6f0e`},
		{"canceled", with(func(t *api.TaskDetail) {
			t.Status, t.State, t.ClosedAt = api.StatusCanceled, api.StateCanceled, &closed
		}), `T-41  p2  "Fix flaky login test"   canceled 3d ago`},
		{"an inherited priority and one bounce", with(func(t *api.TaskDetail) {
			t.Priority, t.EffectivePriority, t.Bounces = 3, 1, 1
		}), `T-41  p3→p1  "Fix flaky login test"   ready · bounced 1 time`},
		{"no state at all: the status stands in", with(func(t *api.TaskDetail) { t.State = "" }), `T-41  p2  "Fix flaky login test"   open`},
	}
	for _, tt := range tests {
		if got := briefHead(testNow, tt.task); got != tt.want {
			t.Errorf("%s:\n got  %s\n want %s", tt.name, got, tt.want)
		}
	}
}

// A brief never cuts the title, the done-when, questions with their answers or the
// latest handoff (DESIGN section 5, show): the text prints them whole, whatever their
// length, while titles of other tasks are cut to 80 characters as in every list.
func TestBriefPrintsTheUncuttableWhole(t *testing.T) {
	long := func(word string) string { return strings.TrimSpace(strings.Repeat(word+" ", 40)) } // far over 80 characters
	answered := writeAgo(time.Hour)
	b := &api.Brief{
		Task: api.TaskDetail{
			TaskSummary: api.TaskSummary{ID: "T-1", Title: long("title"), Status: api.StatusOpen, State: api.StateReady, Priority: 2, EffectivePriority: 2},
			DoneWhen:    []api.Criterion{{N: 1, Text: long("criterion")}},
		},
		Goals:    []api.GoalRef{{ID: "T-2", Title: long("goal"), Status: api.StatusOpen}},
		Children: []api.TaskSummary{{ID: "T-3", Title: long("child"), Status: api.StatusOpen, State: api.StateReady}},
		Questions: []api.Question{{ID: "Q-1", Kind: api.QuestionKindQuestion, Text: long("question"), Status: api.QuestionAnswered, Answer: long("answer"),
			AskedBy: "codex", AskedAt: answered, AnsweredBy: "ana", AnsweredAt: &answered}},
		Notes: []api.Note{{ID: 1, Kind: api.NoteHandoff, Body: long("handoff"), Actor: "codex", Session: "b7c1", CreatedAt: answered}},
	}
	got := briefText(testNow, b, 0)
	for _, whole := range []string{"title", "criterion", "question", "answer", "handoff"} {
		if !strings.Contains(got, long(whole)) {
			t.Errorf("the %s is not printed whole:\n%s", whole, got)
		}
	}
	for _, listed := range []string{"goal", "child"} {
		if strings.Contains(got, long(listed)) {
			t.Errorf("the title of the %s is not cut as in a list:\n%s", listed, got)
		}
	}
	if n := strings.Count(got, "…\""); n != 2 {
		t.Errorf("%d titles end in the cut mark, want the goal's and the child's:\n%s", n, got)
	}
}

// A task with no criteria says so in words: such a task is never handed out, and a
// section that is merely absent is easy to read past.
func TestBriefWithoutCriteria(t *testing.T) {
	b := &api.Brief{Task: api.TaskDetail{
		TaskSummary: api.TaskSummary{ID: "T-90", Title: "fix the footer overlap", Status: api.StatusOpen, State: api.StateNoCriteria, Priority: 2, EffectivePriority: 2, FiledByPerson: true, CreatedAt: writeAgo(3 * 24 * time.Hour)},
		Origin:      api.Origin{Kind: api.KindPerson, Actor: "ana", Session: "wt-1a2b3c4d"},
		UpdatedAt:   writeAgo(3 * 24 * time.Hour),
	}}
	want := `T-90  p2  "fix the footer overlap"   no-criteria
done when
  (none)
filed    3d ago by ana (person), session wt-1a2b3c4d
`
	writeSame(t, "a brief without criteria", briefText(testNow, b, 0), want)
}

// A closed task shows its result, and a merged one where it went.
func TestBriefOfAClosedTask(t *testing.T) {
	closed := writeAgo(3 * 24 * time.Hour)
	done := &api.Brief{Task: api.TaskDetail{
		TaskSummary: api.TaskSummary{ID: "T-38", Title: "Stabilise auth tests", Status: api.StatusDone, State: api.StateDone, Priority: 2, EffectivePriority: 2,
			Outcome: "pinned the clock in auth tests", CreatedAt: writeAgo(10 * 24 * time.Hour), ClosedAt: &closed},
		DoneWhen:  []api.Criterion{{N: 1, Text: "auth tests pass 200 runs"}},
		Origin:    api.Origin{Kind: api.KindAgent, Actor: "codex", Session: "b7c1"},
		Evidence:  "go test -count=200 ./auth\nfix in 4e1f",
		ClosedBy:  "b7c1",
		UpdatedAt: closed,
	}}
	writeSame(t, "a done task", briefText(testNow, done, 0), `T-38  p2  "Stabilise auth tests"   done 3d ago by b7c1
done when
  1. auth tests pass 200 runs
outcome  pinned the clock in auth tests
evidence go test -count=200 ./auth
         fix in 4e1f
filed    10d ago by codex, session b7c1 · updated 3d ago
`)

	merged := &api.Brief{Task: api.TaskDetail{
		TaskSummary: api.TaskSummary{ID: "T-87", Title: "Login test fails randomly", Status: api.StatusCanceled, State: api.StateCanceled, Priority: 2, EffectivePriority: 2,
			CreatedAt: writeAgo(4 * 24 * time.Hour), ClosedAt: &closed},
		Origin:    api.Origin{Kind: api.KindAgent, Actor: "codex", Session: "b7c1"},
		DupOf:     "T-41",
		UpdatedAt: closed,
	}}
	writeSame(t, "a merged task", briefText(testNow, merged, 0), `T-87  p2  "Login test fails randomly"   canceled 3d ago
done when
  (none)
merged   into T-41
filed    4d ago by codex, session b7c1 · updated 3d ago
`)
}

// The last line says what the budget left out and the command that shows it: --notes
// all for notes, a larger budget for the rest.
func TestBriefOmitted(t *testing.T) {
	tests := []struct {
		name      string
		omitted   *api.Omitted
		cutNotes  int
		maxTokens int
		want      string
	}{
		{"nothing left out", nil, 0, 0, ""},
		{"an empty count", &api.Omitted{}, 0, 0, ""},
		{"notes", &api.Omitted{Notes: 2}, 0, 0, "2 notes · see: {cmd} show T-41 --notes all"},
		{"one note", &api.Omitted{Notes: 1}, 0, 800, "1 note · see: {cmd} show T-41 --notes all"},
		{"notes that were shortened", nil, 2, 0, "2 notes shortened · see: {cmd} show T-41 --notes all"},
		{"lessons need a larger budget", &api.Omitted{Lessons: 2}, 0, 0, "2 lessons · see: {cmd} show T-41 --max-tokens 6000"},
		{"the budget in use is quadrupled", &api.Omitted{History: 1}, 0, 400, "1 history line · see: {cmd} show T-41 --max-tokens 1600"},
		{"links", &api.Omitted{Links: 12}, 0, 0, "12 linked tasks · see: {cmd} show T-41 --max-tokens 6000"},
		{"a why that was shortened", &api.Omitted{WhyCut: true}, 0, 0, "why shortened · see: {cmd} show T-41 --max-tokens 6000"},
		{"notes and the rest", &api.Omitted{Notes: 3, Links: 1}, 1, 0, "3 notes · 1 note shortened · 1 linked task · see: {cmd} show T-41 --notes all --max-tokens 6000"},
	}
	for _, tt := range tests {
		b := &api.Brief{Task: api.TaskDetail{TaskSummary: api.TaskSummary{ID: "T-41"}}, Omitted: tt.omitted}
		for i := 0; i < tt.cutNotes; i++ {
			b.Notes = append(b.Notes, api.Note{Kind: api.NoteProgress, Body: "long", Cut: true})
		}
		if got := briefOmitted(b, tt.maxTokens); got != expand(tt.want) {
			t.Errorf("%s:\n got  %s\n want %s", tt.name, got, expand(tt.want))
		}
	}
}

// A brief that holds only automatic handoff notes has no handoff line: the label is for
// what a session wrote for the next one.
func TestBriefHandoffIsTheLatestAnActorWrote(t *testing.T) {
	b := &api.Brief{
		Task: api.TaskDetail{TaskSummary: api.TaskSummary{ID: "T-41", Title: "x", State: api.StateReady}, DoneWhen: []api.Criterion{{N: 1, Text: "y"}}},
		Notes: []api.Note{
			// The session whose end made the tool write the note is recorded on it; the
			// text still names the tool as the author.
			{Kind: api.NoteHandoff, Body: "ended without handoff", Auto: true, Actor: "codex", Session: "b7c1", CreatedAt: writeAgo(time.Hour)},
			{Kind: api.NoteProgress, Body: "half way", Actor: "claude-code", CreatedAt: writeAgo(2 * time.Hour)},
		},
	}
	want := `T-41  p0  "x"   ready
done when
  1. y
notes    handoff {cmd} 1h ago: ended without handoff
         progress claude-code 2h ago: half way
`
	writeSame(t, "automatic handoff only", briefText(testNow, b, 0), want)
}

// A text of several paragraphs keeps its lines, and its empty lines stay empty.
func TestBriefKeepsParagraphs(t *testing.T) {
	b := &api.Brief{
		Task: api.TaskDetail{
			TaskSummary: api.TaskSummary{ID: "T-41", Title: "x", State: api.StateReady, Priority: 2, EffectivePriority: 2},
			Why:         "First paragraph.\n\nSecond paragraph.",
			DoneWhen:    []api.Criterion{{N: 1, Text: "y"}},
		},
		Notes: []api.Note{{Kind: api.NoteProgress, Body: "line one\n\nline three", Actor: "ana", CreatedAt: writeAgo(time.Hour)}},
	}
	want := "T-41  p2  \"x\"   ready\n" +
		"why      First paragraph.\n" +
		"\n" +
		"         Second paragraph.\n" +
		"done when\n" +
		"  1. y\n" +
		"notes    progress ana 1h ago: line one\n" +
		"\n" +
		"           line three\n"
	writeSame(t, "a brief with paragraphs", briefText(testNow, b, 0), want)
}

// A brief with nothing in it but an id still renders: the text never depends on a part
// being there.
func TestBriefWithNothingInIt(t *testing.T) {
	got := briefText(testNow, &api.Brief{Task: api.TaskDetail{TaskSummary: api.TaskSummary{ID: "T-1"}}}, 0)
	if want := "T-1  p0  \"\"\ndone when\n  (none)\n"; got != want {
		t.Errorf("an empty brief:\n%q\nwant:\n%q", got, want)
	}
}

// Identical state gives identical bytes, and no line carries trailing blanks.
func TestBriefIsStable(t *testing.T) {
	first := briefText(testNow, briefDesign(), 0)
	for i := 0; i < 3; i++ {
		if again := briefText(testNow, briefDesign(), 0); again != first {
			t.Fatalf("the same brief rendered differently:\n%s\n%s", first, again)
		}
	}
	for _, line := range strings.Split(strings.TrimSuffix(first, "\n"), "\n") {
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("line %q ends in blank space", line)
		}
	}
}
