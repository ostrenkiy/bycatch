package core

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// What each operation does beyond the eight rules (DESIGN section 5).

// Scenario 1: session A claims a task, writes a handoff note and ends. Session B runs
// claim --next and gets the task with A's note, the goal it belongs to and matching
// lessons in one brief.
func TestHandoffAcrossSessions(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	goal := maria.file("Stabilise CI", withDoneWhen("main is green 20 runs in a row"), withWhy("Merges are blocked."))
	task := maria.file("Fix flaky login test", withParent(goal), withPriority(1),
		withWhy("Fails about 1 run in 10 on CI; blocks merges."), withDoneWhen("passes 50 consecutive local runs", "root cause noted"))
	lesson := ok[api.NoteResult](maria, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha,
		Body: "tests share a package-level clock; reset it in TestMain", Keywords: []string{"clock", "flaky"}})
	w.ranker.lessons = map[string][]int64{"Fix flaky login test": {lesson.NoteID}}

	a := w.codex("b7c1")
	a.claim(task)
	w.advance(3 * time.Hour)
	a.note(task, "bisected to commit 4e1f")
	w.advance(time.Hour)
	a.handoff(task, "Reproduced with -count=50; suspect shared clock in auth_test.go.")
	a.endSession()
	w.advance(2 * time.Hour)

	b := w.agent("a3f2")
	res := b.next()
	if !res.Claimed || res.Brief.Task.ID != task {
		t.Fatalf("claim --next: %+v", res)
	}
	br := res.Brief
	// The task, as a brief for a session with no memory.
	if br.Task.Title != "Fix flaky login test" || br.Task.Why != "Fails about 1 run in 10 on CI; blocks merges." ||
		len(br.Task.DoneWhen) != 2 || br.Task.DoneWhen[0] != (api.Criterion{N: 1, Text: "passes 50 consecutive local runs"}) ||
		br.Task.Priority != 1 || br.Task.Parent != goal || !br.Task.FiledByPerson {
		t.Errorf("task %+v", br.Task)
	}
	if br.Task.Origin != (api.Origin{Kind: api.KindPerson, Actor: "maria", Session: "wt-maria"}) {
		t.Errorf("origin %+v", br.Task.Origin)
	}
	if c := br.Task.Claim; c == nil || !c.Yours || c.Session != "a3f2" || !c.ExpiresAt.Equal(w.now().Add(DefaultClaimTTL)) {
		t.Errorf("claim %+v", c)
	}
	// The goal it belongs to, with the goal's own criteria.
	if len(br.Goals) != 1 || br.Goals[0].ID != goal || br.Goals[0].Title != "Stabilise CI" || br.Goals[0].Status != api.StatusOpen ||
		len(br.Goals[0].DoneWhen) != 1 || br.Goals[0].DoneWhen[0].Text != "main is green 20 runs in a row" || br.Goals[0].Why != "Merges are blocked." {
		t.Errorf("goals %+v", br.Goals)
	}
	// A's notes, newest first: the handoff, then the progress note.
	if len(br.Notes) != 2 || br.Notes[0].Kind != api.NoteHandoff || br.Notes[0].Session != "b7c1" || br.Notes[0].Actor != "codex" ||
		br.Notes[0].Body != "Reproduced with -count=50; suspect shared clock in auth_test.go." ||
		!br.Notes[0].CreatedAt.Equal(testEpoch.Add(4*time.Hour)) || br.Notes[1].Body != "bisected to commit 4e1f" {
		t.Errorf("notes %+v", br.Notes)
	}
	// The matching lesson.
	if len(br.Lessons) != 1 || br.Lessons[0].ID != lesson.Lesson || br.Lessons[0].Kind != api.LessonGotcha ||
		br.Lessons[0].Body != "tests share a package-level clock; reset it in TestMain" || !equal(br.Lessons[0].Keywords, []string{"clock", "flaky"}) {
		t.Errorf("lessons %+v", br.Lessons)
	}
	// Who held it before, newest first.
	var hist []string
	for _, e := range br.History {
		hist = append(hist, e.Op+": "+e.Summary)
	}
	if want := []string{"claim: claimed by a3f2", "release: released by b7c1 with a handoff", "claim: claimed by b7c1"}; !equal(hist, want) {
		t.Errorf("history %q, want %q", hist, want)
	}
	if br.Omitted != nil {
		t.Errorf("omitted %+v from a small brief", br.Omitted)
	}
	// show returns the same body as claim did.
	if shown := b.show(task); shown.Task.Title != br.Task.Title || len(shown.Notes) != 2 || len(shown.Lessons) != 1 || len(shown.History) != 3 {
		t.Errorf("show differs from the claim's brief: %+v", shown)
	}
}

// If A dies without a note, the claim expires, the task returns to the queue and the
// log says why.
func TestSessionDiesWithoutANote(t *testing.T) {
	w := newWorld(t)
	maria := w.person("maria")
	task := maria.file("Fix flaky login test")
	a := w.codex("b7c1")
	a.claim(task)
	w.advance(DefaultClaimTTL + time.Minute)

	b := w.agent("a3f2")
	res := b.next()
	if !res.Claimed || res.Brief.Task.ID != task {
		t.Fatalf("claim --next after the expiry: %+v", res)
	}
	h := res.Brief.History
	if len(h) != 3 || h[1].Op != "expire" || h[1].Summary != "claim by b7c1 expired after 8h without a write" ||
		h[1].Actor != "bycatch" || h[1].Session != "b7c1" || !h[1].At.Equal(w.now()) {
		t.Errorf("history %+v, want the expiry between the two claims", h)
	}
	if len(res.Brief.Notes) != 0 {
		t.Errorf("notes %+v; an expiry writes none", res.Brief.Notes)
	}
}

func TestAddValidation(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	existing := a.file("existing")
	bad := []struct {
		name string
		args api.AddArgs
		code api.Code
	}{
		{"no title", api.AddArgs{Title: "  "}, api.CodeUsage},
		{"a title of two lines", api.AddArgs{Title: "one\ntwo"}, api.CodeUsage},
		{"a title with an escape sequence", api.AddArgs{Title: "plain \x1b[31mred\x1b[0m"}, api.CodeUsage},
		{"a title with a NUL", api.AddArgs{Title: "a\x00b"}, api.CodeUsage},
		{"a title with a Unicode line separator", api.AddArgs{Title: "one\u2028two"}, api.CodeUsage},
		{"a keyword with a carriage return", api.AddArgs{Title: "x", Keywords: []string{"a\rb"}}, api.CodeUsage},
		{"priority below range", api.AddArgs{Title: "x", Priority: ptr(-1)}, api.CodeUsage},
		{"priority above range", api.AddArgs{Title: "x", Priority: ptr(4)}, api.CodeUsage},
		{"an empty criterion", api.AddArgs{Title: "x", DoneWhen: []string{"ok", " "}}, api.CodeUsage},
		{"an empty label", api.AddArgs{Title: "x", Labels: []string{""}}, api.CodeUsage},
		{"a label of two lines", api.AddArgs{Title: "x", Labels: []string{"a\nb"}}, api.CodeUsage},
		{"--new with --dup-of", api.AddArgs{Title: "x", New: true, DupOf: existing}, api.CodeUsage},
		{"a parent that does not exist", api.AddArgs{Title: "x", Parent: "T-99"}, api.CodeNotFound},
		{"a blocker that does not exist", api.AddArgs{Title: "x", BlockedBy: []string{existing, "T-99"}}, api.CodeNotFound},
		{"a blocked task that does not exist", api.AddArgs{Title: "x", Blocks: []string{"T-99"}}, api.CodeNotFound},
		{"a related task that does not exist", api.AddArgs{Title: "x", Related: []string{"T-99"}}, api.CodeNotFound},
		{"--while a task that does not exist", api.AddArgs{Title: "x", While: "T-99"}, api.CodeNotFound},
		{"an id that is not a task id", api.AddArgs{Title: "x", Parent: "Q-1"}, api.CodeUsage},
		{"an id that is not an id", api.AddArgs{Title: "x", Blocks: []string{"soon"}}, api.CodeUsage},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			before := w.snapshot()
			fails(a, api.OpAdd, c.args, c.code)
			if after := w.snapshot(); after != before {
				t.Errorf("a refused add changed the store:\n%s", diffLines(before, after))
			}
		})
	}
	t.Run("ids are accepted in every documented form", func(t *testing.T) {
		for _, form := range []string{"T-1", "t-1", "T1", "t1", "1", " T-1 "} {
			res := a.add(api.AddArgs{Title: "child via " + form, Parent: form})
			if res.Created.Parent != existing {
				t.Errorf("parent given as %q resolved to %q", form, res.Created.Parent)
			}
		}
	})
}

func TestAddStoresTheTask(t *testing.T) {
	w := newWorld(t)
	a := w.codex("sess-1")
	parent := a.file("parent")
	blocked := a.file("blocked by the new one")
	w.advance(time.Hour)
	res := a.add(api.AddArgs{
		Title: "  Export CSV  ", Why: " Customers ask for it. ", DoneWhen: []string{"export | head works", "documented"},
		Priority: ptr(1), Parent: parent, Blocks: []string{blocked}, Labels: []string{"export", "cli", "export"},
		Paths: []string{"internal/export"}, Keywords: []string{"spreadsheet"}, For: "maria",
	})
	c := res.Created
	if c == nil || res.Noted != nil {
		t.Fatalf("result %+v", res)
	}
	// Text is trimmed and stored as written; lists lose their repeats.
	if c.Title != "Export CSV" || c.Status != api.StatusOpen || c.State != api.StateReady || c.Priority != 1 ||
		c.EffectivePriority != 1 || c.Parent != parent || !equal(c.Labels, []string{"cli", "export"}) ||
		!c.FiledByPerson || c.Claim != nil || !c.CreatedAt.Equal(testEpoch.Add(time.Hour)) || c.ClosedAt != nil {
		t.Errorf("created %+v", c)
	}
	if len(res.Hints) != 0 {
		t.Errorf("hints for a ready task: %q", res.Hints)
	}
	d := a.show(c.ID).Task
	if d.Why != "Customers ask for it." || len(d.DoneWhen) != 2 || d.DoneWhen[1] != (api.Criterion{N: 2, Text: "documented"}) ||
		!equal(d.Paths, []string{"internal/export"}) || !equal(d.Keywords, []string{"spreadsheet"}) || len(d.Aliases) != 0 ||
		!d.UpdatedAt.Equal(testEpoch.Add(time.Hour)) {
		t.Errorf("detail %+v", d)
	}
	if d.Origin != (api.Origin{Kind: api.KindAgent, Actor: "codex", For: "maria", Session: "sess-1"}) {
		t.Errorf("origin %+v", d.Origin)
	}
	if got := w.one(`SELECT title, why, tags FROM task_search WHERE rowid = ?`, num(c.ID)); got != "Export CSV|Customers ask for it.|spreadsheet cli export internal/export" {
		t.Errorf("search row %q", got)
	}
	if got := w.one(`SELECT op, actor, actor_kind, session, summary FROM event WHERE task_id = ?`, num(c.ID)); got != "add|codex|agent|sess-1|filed by sess-1 for maria" {
		t.Errorf("event %q", got)
	}
	if got := a.state(blocked); got != api.StateBlocked {
		t.Errorf("the task it blocks is %q", got)
	}

	t.Run("defaults", func(t *testing.T) {
		res := a.add(api.AddArgs{Title: "bare"})
		if res.Created.Priority != 2 || res.Created.State != api.StateNoCriteria || res.Created.FiledByPerson {
			t.Errorf("created %+v", res.Created)
		}
		// The result says the task is not ready and the one command that makes it so.
		if len(res.Hints) != 1 || !contains(res.Hints[0], "bycatch update "+res.Created.ID+" --done-when") {
			t.Errorf("hints %q", res.Hints)
		}
	})
	t.Run("a blocked task says what it waits on", func(t *testing.T) {
		res := a.add(api.AddArgs{Title: "later", DoneWhen: []string{"x"}, BlockedBy: []string{parent}})
		if len(res.Hints) != 1 || !contains(res.Hints[0], "not ready until "+parent+" closes") {
			t.Errorf("hints %q", res.Hints)
		}
	})
}

// origin_task is While, else the task the session holds: the most recently claimed if
// several. "Most recently" is by the id of the claim event, since the clock may not
// have moved between the claims.
func TestAddOrigin(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	one, two, three := a.file("one"), a.file("two"), a.file("three")
	origin := func(id string) string { return a.show(id).Task.Origin.Task }

	if got := origin(a.file("holding nothing")); got != "" {
		t.Errorf("origin %q with nothing held", got)
	}
	a.claim(two)
	if got := origin(a.file("holding two")); got != two {
		t.Errorf("origin %q, want %s", got, two)
	}
	a.claim(one) // claimed later, in the same second, with a lower id
	if got := origin(a.file("holding two and one")); got != one {
		t.Errorf("origin %q, want the most recently claimed %s", got, one)
	}
	if got := origin(a.file("named", whileOn(three))); got != three {
		t.Errorf("origin %q, want the task named with --while: %s", got, three)
	}
	// A repeated claim is not a new claim: it does not make a task the most recent.
	a.claim(two)
	if got := origin(a.file("after a repeated claim")); got != one {
		t.Errorf("origin %q after repeating the claim of %s, want %s still", got, two, one)
	}
	if got := w.one(`SELECT summary FROM event WHERE op = 'add' ORDER BY id DESC LIMIT 1`); got != "filed by s1 while working on "+one {
		t.Errorf("add event summary %q", got)
	}
}

func TestNote(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	one, two := a.file("one"), a.file("two")

	t.Run("kinds", func(t *testing.T) {
		for _, kind := range []string{"", api.NoteProgress, api.NoteDecision, api.NoteProblem, api.NoteHandoff} {
			res := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: one, Kind: kind, Body: " text of " + kind + " "})
			want := kind
			if want == "" {
				want = api.NoteProgress
			}
			if res.Kind != want || res.Task != one || res.Lesson != "" || res.Released {
				t.Errorf("kind %q: result %+v", kind, res)
			}
			got := w.one(`SELECT kind, body, auto, actor, actor_kind, session, created_at FROM note WHERE id = ?`, res.NoteID)
			if got != want+"|"+strings.TrimSpace("text of "+kind)+"|0|claude-code|agent|s1|"+itoa(testEpoch.Unix()) {
				t.Errorf("stored note %q", got)
			}
			if got := w.one(`SELECT op, task_id, summary FROM event WHERE note_id = ?`, res.NoteID); got != "note|1|"+want+" note by s1" {
				t.Errorf("note event %q", got)
			}
		}
		fails(a, api.OpNote, api.NoteArgs{Task: one, Kind: "rant", Body: "x"}, api.CodeUsage)
		if e := fails(a, api.OpNote, api.NoteArgs{Task: one, Body: "  "}, api.CodeUsage); len(e.Hints) != 1 || e.Hints[0] != `bycatch note T "..."` {
			t.Errorf("a note without text: hints %q", e.Hints)
		}
		fails(a, api.OpNote, api.NoteArgs{Task: "T-99", Body: "x"}, api.CodeNotFound)
		// Tags belong to lessons.
		fails(a, api.OpNote, api.NoteArgs{Task: one, Body: "x", Keywords: []string{"k"}}, api.CodeUsage)
		fails(a, api.OpNote, api.NoteArgs{Task: one, Body: "x", Supersedes: "L-1"}, api.CodeUsage)
	})
	t.Run("no task named: the one task this session holds", func(t *testing.T) {
		// None held: a usage error.
		e := fails(a, api.OpNote, api.NoteArgs{Body: "progress"}, api.CodeUsage)
		if !hasHint(e, `bycatch note T "..."`) {
			t.Errorf("hints %q", e.Hints)
		}
		a.claim(one)
		if res := a.note("", "progress"); res.Task != one {
			t.Errorf("note went to %q, want %s", res.Task, one)
		}
		// Several held: a usage error that lists them.
		a.claim(two)
		e = fails(a, api.OpNote, api.NoteArgs{Body: "progress"}, api.CodeUsage)
		if !contains(e.Message, one) || !contains(e.Message, two) || !hasHint(e, "bycatch note "+one) || !hasHint(e, "bycatch note "+two) {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
		// A handoff from a session that holds two: the hints keep --handoff, so that
		// following one hands off and gives the claim back rather than writing a
		// progress note.
		e = fails(a, api.OpNote, api.NoteArgs{Body: "stopping", Kind: api.NoteHandoff}, api.CodeUsage)
		for _, id := range []string{one, two} {
			if !hasHint(e, "bycatch note "+id+` "..." --handoff`) {
				t.Errorf("hints %q: want one for %s that keeps --handoff", e.Hints, id)
			}
		}
		for _, h := range e.Hints {
			if strings.HasPrefix(h, "bycatch note ") && !strings.Contains(h, "--handoff") {
				t.Errorf("the hint %q drops --handoff", h)
			}
		}
		a.release(one)
		a.release(two)
		e = fails(a, api.OpNote, api.NoteArgs{Body: "stopping", Kind: api.NoteDecision}, api.CodeUsage)
		if !hasHint(e, `bycatch note T "..." --decision`) {
			t.Errorf("hints %q: want the kind kept when no task is held", e.Hints)
		}
	})
	t.Run("a note on a closed task is still a note", func(t *testing.T) {
		closed := a.file("closed")
		a.done(closed)
		if res := a.note(closed, "for the record"); res.Task != closed {
			t.Errorf("result %+v", res)
		}
	})
}

// A lesson is a note of kind lesson with a lesson kind, its own tags and an L-n id; it
// may stand without a task. Lessons are superseded, never edited.
func TestLessons(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")

	alone := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo,
		Body: "Run the suite with -count=50 to catch flakes.", Keywords: []string{"flaky", "ci"}, Labels: []string{"testing"}, Paths: []string{"internal/auth"}})
	if alone.Lesson != "L-1" || alone.Task != "" || alone.Kind != api.NoteLesson || alone.NoteID != 1 {
		t.Fatalf("lesson without a task: %+v", alone)
	}
	shown := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: "l1"}).Lesson
	if shown == nil || shown.ID != "L-1" || shown.Kind != api.LessonHowTo || shown.Body != "Run the suite with -count=50 to catch flakes." ||
		!equal(shown.Keywords, []string{"ci", "flaky"}) || !equal(shown.Labels, []string{"testing"}) || !equal(shown.Paths, []string{"internal/auth"}) ||
		shown.Actor != "claude-code" || shown.Session != "s1" || shown.SupersededBy != "" || shown.Task != "" {
		t.Errorf("show L-1: %+v", shown)
	}
	// The tags are in the order a rebuild from the tables would read them, not in the
	// order they were given.
	if got := w.one(`SELECT body, tags FROM lesson_search WHERE rowid = 1`); got != "Run the suite with -count=50 to catch flakes.|ci flaky testing internal/auth" {
		t.Errorf("lesson search row %q", got)
	}
	if got := w.one(`SELECT op, note_id, summary FROM event ORDER BY id DESC LIMIT 1`); got != "lesson|1|lesson L-1 (howto) by s1" {
		t.Errorf("lesson event %q", got)
	}

	// With a task named it belongs to that task; with exactly one held, to that one.
	onTask := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Task: task, Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "The clock is shared."})
	if onTask.Task != task {
		t.Errorf("lesson on a task: %+v", onTask)
	}
	a.claim(task)
	held := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonDecision, Body: "We pin the clock."})
	if held.Task != task {
		t.Errorf("lesson while holding one task: %+v", held)
	}
	// A lesson is not one of the task's notes: the brief lists lessons apart.
	if notes := a.show(task).Notes; len(notes) != 0 {
		t.Errorf("the task's notes include lessons: %+v", notes)
	}

	// Superseding.
	newer := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo,
		Body: "Run the suite with -count=100.", Supersedes: "L-1"})
	if newer.Superseded != "L-1" {
		t.Errorf("supersede result %+v", newer)
	}
	if old := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: "L-1"}).Lesson; old.SupersededBy != newer.Lesson || old.Body != "Run the suite with -count=50 to catch flakes." {
		t.Errorf("the superseded lesson: %+v; it is marked, not edited", old)
	}
	if got := w.one(`SELECT op, note_id, summary FROM event ORDER BY id DESC LIMIT 1`); got != "supersede|1|L-1 superseded by "+newer.Lesson {
		t.Errorf("supersede event %q", got)
	}
	// A lesson that is already superseded cannot be superseded again; the error names its successor.
	e := fails(a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "x", Supersedes: "L-1"}, api.CodeConflict)
	if !contains(e.Message, newer.Lesson) || hintIndex(e, "--supersedes "+newer.Lesson) != 0 {
		t.Errorf("message %q, hints %q", e.Message, e.Hints)
	}
	fails(a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "x", Supersedes: "L-99"}, api.CodeNotFound)
	// A progress note's id is not a lesson.
	plain := a.note(task, "just progress")
	fails(a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "x", Supersedes: "L-" + itoa(plain.NoteID)}, api.CodeNotFound)
	fails(a, api.OpShow, api.ShowArgs{ID: "L-" + itoa(plain.NoteID)}, api.CodeNotFound)
	// A lesson needs its kind.
	fails(a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, Body: "x"}, api.CodeUsage)
	fails(a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: "tip", Body: "x"}, api.CodeUsage)

	// A brief shows the ranker's picks in the ranker's order, at most three. A ranker
	// promises unsuperseded lessons; one that slips through is dropped, as is an id
	// that is no lesson at all.
	lessonIDs := func() []string {
		var got []string
		for _, l := range a.show(task).Lessons {
			got = append(got, l.ID)
		}
		return got
	}
	w.ranker.lessons = map[string][]int64{"*": {newer.NoteID, 1, held.NoteID}}
	if got, want := lessonIDs(), []string{newer.Lesson, held.Lesson}; !equal(got, want) {
		t.Errorf("brief lessons %v, want %v: the superseded L-1 is dropped", got, want)
	}
	w.ranker.lessons = map[string][]int64{"*": {onTask.NoteID, plain.NoteID, 999}}
	if got, want := lessonIDs(), []string{onTask.Lesson}; !equal(got, want) {
		t.Errorf("brief lessons %v, want %v", got, want)
	}
	w.ranker.lessons = map[string][]int64{"*": {held.NoteID, onTask.NoteID, newer.NoteID, 1}}
	if got, want := lessonIDs(), []string{held.Lesson, onTask.Lesson, newer.Lesson}; !equal(got, want) {
		t.Errorf("brief lessons %v, want %v", got, want)
	}
}

func TestUpdate(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	other := a.file("other")
	parent := a.file("parent")
	task := a.file("Old title", withWhy("old why"), withLabels("old"), withKeywords("stale"), withDoneWhen("first", "second", "third"))
	w.advance(time.Hour)

	res := a.update(api.UpdateArgs{
		Task: task, Title: ptr(" New title "), Why: ptr("new why"), Priority: ptr(0), Parent: ptr(parent),
		AddDoneWhen: []string{"fourth"}, DropDoneWhen: []int{3},
		AddBlocks: []string{other}, AddRelated: []string{other},
		AddLabels: []string{"fresh"}, DropLabels: []string{"old"}, AddPaths: []string{"a/b.go"},
		AddKeywords: []string{"current"}, DropKeywords: []string{"stale", "never-there"},
	})
	if want := []string{"title", "why", "priority", "parent", "done-when", "blocks", "related", "labels", "paths", "keywords"}; !equal(res.Changed, want) {
		t.Errorf("changed %v, want %v", res.Changed, want)
	}
	if res.Task.Title != "New title" || res.Task.Priority != 0 || res.Task.Parent != parent || !equal(res.Task.Labels, []string{"fresh"}) {
		t.Errorf("task %+v", res.Task)
	}
	b := a.show(task)
	if b.Task.Why != "new why" || !b.Task.UpdatedAt.Equal(testEpoch.Add(time.Hour)) || !equal(b.Task.Keywords, []string{"current"}) ||
		!equal(b.Task.Paths, []string{"a/b.go"}) || !equal(ids(b.Blocks), []string{other}) || !equal(ids(b.Related), []string{other}) {
		t.Errorf("after the update: %+v", b.Task)
	}
	// Changing title, why or tags rewrites the search row.
	if got := w.one(`SELECT title, why, tags FROM task_search WHERE rowid = ?`, num(task)); got != "New title|new why|current fresh a/b.go" {
		t.Errorf("search row %q", got)
	}
	// The event records who, what, and what it was before.
	ev := w.one(`SELECT session, summary, json_extract(data, '$.was.title'), json_extract(data, '$.was.priority'), json_extract(data, '$.was.parent'),
	                    json_extract(data, '$.criteria_dropped'), json_extract(data, '$.criteria_added'), json_extract(data, '$.added'), json_extract(data, '$.removed')
	               FROM event WHERE task_id = ? AND op = 'update'`, num(task))
	want := "s1|updated by s1: title, why, priority, parent, done-when, blocks, related, labels, paths, keywords|Old title|2||[3]|[4]|" +
		`{"blocks":["` + other + `"],"done-when":["4: fourth"],"keywords":["current"],"labels":["fresh"],"paths":["a/b.go"],"related":["` + other + `"]}|` +
		`{"done-when":["3: third"],"keywords":["stale"],"labels":["old"]}`
	if ev != want {
		t.Errorf("update event\n got %q\nwant %q", ev, want)
	}
	// Anyone may update.
	if res := w.agent("someone-else").update(api.UpdateArgs{Task: task, AddLabels: []string{"theirs"}}); !equal(res.Changed, []string{"labels"}) {
		t.Errorf("another session's update: %+v", res)
	}

	t.Run("criterion numbers are assigned once and never used again", func(t *testing.T) {
		num := func() []int {
			var out []int
			for _, k := range a.show(task).Task.DoneWhen {
				out = append(out, k.N)
			}
			return out
		}
		if got := num(); !equalInts(got, []int{1, 2, 4}) {
			t.Fatalf("criteria numbered %v, want [1 2 4]", got)
		}
		// Drop the highest and add one: the new one does not take the freed number, so
		// "drop criterion 4", retried, cannot hit the wrong criterion.
		a.update(api.UpdateArgs{Task: task, DropDoneWhen: []int{4}})
		a.update(api.UpdateArgs{Task: task, AddDoneWhen: []string{"fifth"}})
		if got := num(); !equalInts(got, []int{1, 2, 5}) {
			t.Errorf("criteria numbered %v, want [1 2 5]", got)
		}
		// The same for numbers that add assigned: only the log remembers that 3 was used.
		fresh := a.file("fresh", withDoneWhen("one", "two", "three"))
		a.update(api.UpdateArgs{Task: fresh, DropDoneWhen: []int{3}})
		a.update(api.UpdateArgs{Task: fresh, AddDoneWhen: []string{"four"}})
		var nums []int
		for _, k := range a.show(fresh).Task.DoneWhen {
			nums = append(nums, k.N)
		}
		if !equalInts(nums, []int{1, 2, 4}) {
			t.Errorf("criteria numbered %v after dropping 3 and adding one, want [1 2 4]", nums)
		}
		// Dropping a number that was dropped before changes nothing...
		if res := a.update(api.UpdateArgs{Task: task, DropDoneWhen: []int{4, 3}}); len(res.Changed) != 0 {
			t.Errorf("dropping dropped criteria changed %v", res.Changed)
		}
		// ...and a number that never existed is an error that says which exist.
		e := fails(a, api.OpUpdate, api.UpdateArgs{Task: task, DropDoneWhen: []int{9}}, api.CodeUsage)
		if !contains(e.Message, "1, 2, 5") {
			t.Errorf("message %q", e.Message)
		}
		// The same criterion again is not added twice.
		if res := a.update(api.UpdateArgs{Task: task, AddDoneWhen: []string{"fifth"}}); len(res.Changed) != 0 {
			t.Errorf("adding an existing criterion changed %v", res.Changed)
		}
	})
	t.Run("links and tags can be taken away again", func(t *testing.T) {
		res := a.update(api.UpdateArgs{Task: task, DropBlocks: []string{other}, DropRelated: []string{other}, Parent: ptr("none"),
			DropLabels: []string{"fresh", "theirs"}, DropPaths: []string{"a/b.go"}})
		if want := []string{"parent", "blocks", "related", "labels", "paths"}; !equal(res.Changed, want) {
			t.Errorf("changed %v, want %v", res.Changed, want)
		}
		b := a.show(task)
		if b.Task.Parent != "" || len(b.Blocks) != 0 || len(b.Related) != 0 || len(b.Task.Labels) != 0 {
			t.Errorf("after dropping: %+v", b)
		}
		if got := a.state(other); got != api.StateReady {
			t.Errorf("the task that was blocked is %q", got)
		}
	})
	t.Run("blocked-by from the other side", func(t *testing.T) {
		a.update(api.UpdateArgs{Task: task, AddBlockedBy: []string{other}})
		if got := ids(a.show(task).BlockedBy); !equal(got, []string{other}) {
			t.Errorf("blocked by %v", got)
		}
		a.update(api.UpdateArgs{Task: task, DropBlockedBy: []string{other}})
		if got := a.show(task).BlockedBy; len(got) != 0 {
			t.Errorf("blocked by %v after the drop", ids(got))
		}
	})
	t.Run("an update that changes nothing logs nothing", func(t *testing.T) {
		events := w.count(`SELECT count(*) FROM event`)
		updated := w.one(`SELECT updated_at FROM task WHERE id = ?`, num(task))
		w.advance(time.Hour)
		res := a.update(api.UpdateArgs{Task: task, Title: ptr("New title"), Priority: ptr(0), DropLabels: []string{"never-there"}})
		if len(res.Changed) != 0 {
			t.Errorf("changed %v", res.Changed)
		}
		if got := w.count(`SELECT count(*) FROM event`); got != events {
			t.Errorf("%d events logged for no change", got-events)
		}
		if got := w.one(`SELECT updated_at FROM task WHERE id = ?`, num(task)); got != updated {
			t.Errorf("updated_at moved for no change")
		}
	})
	t.Run("refusals", func(t *testing.T) {
		for name, args := range map[string]api.UpdateArgs{
			"nothing to change":       {Task: task},
			"an empty title":          {Task: task, Title: ptr(" ")},
			"a title of two lines":    {Task: task, Title: ptr("a\nb")},
			"a priority out of range": {Task: task, Priority: ptr(7)},
			"an empty criterion":      {Task: task, AddDoneWhen: []string{""}},
			"related to itself":       {Task: task, AddRelated: []string{task}},
		} {
			if _, err := call[api.UpdateResult](a, api.OpUpdate, args); err == nil || err.Code != api.CodeUsage {
				t.Errorf("%s: %v, want a usage error", name, err)
			}
		}
		fails(a, api.OpUpdate, api.UpdateArgs{Task: "T-99", Title: ptr("x")}, api.CodeNotFound)
		fails(a, api.OpUpdate, api.UpdateArgs{Task: task, AddBlocks: []string{"T-99"}}, api.CodeNotFound)
		// A mistyped id in a drop is an error too, not "nothing to drop".
		fails(a, api.OpUpdate, api.UpdateArgs{Task: task, DropBlocks: []string{"T-99"}}, api.CodeNotFound)
		fails(a, api.OpUpdate, api.UpdateArgs{Task: task, Parent: ptr("T-99")}, api.CodeNotFound)
	})
}

func TestShow(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	q := a.ask(task, "Which way?").Question

	if res := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: "t1"}); res.Brief == nil || res.Question != nil || res.Lesson != nil {
		t.Errorf("show t1: %+v", res)
	}
	res := ok[api.ShowResult](a, api.OpShow, api.ShowArgs{ID: "q-1"})
	if res.Question == nil || res.Brief != nil || res.Question.ID != q.ID || res.Question.Text != "Which way?" || res.Question.TaskTitle != "task" {
		t.Errorf("show q-1: %+v", res)
	}
	// Without a prefix the kind is unknown.
	e := fails(a, api.OpShow, api.ShowArgs{ID: "1"}, api.CodeUsage)
	if !hasHint(e, "T-41") {
		t.Errorf("hints %q", e.Hints)
	}
	for id, code := range map[string]api.Code{"T-99": api.CodeNotFound, "Q-99": api.CodeNotFound, "L-99": api.CodeNotFound, "": api.CodeUsage, "X-1": api.CodeUsage} {
		fails(a, api.OpShow, api.ShowArgs{ID: id}, code)
	}

	// Questions in a brief: open ones and answered ones with their answers, newest
	// first; a withdrawn question is left out.
	w.person("maria").answer(q.ID, "Left.")
	second := a.ask(task, "How far?").Question.ID
	gone := a.ask(task, "Never mind?").Question.ID
	ok[api.AnswerResult](a, api.OpAnswer, api.AnswerArgs{Question: gone, Withdraw: true})
	qs := a.show(task).Questions
	if len(qs) != 2 || qs[0].ID != second || !qs[0].Open || qs[1].ID != q.ID || qs[1].Answer != "Left." || qs[1].AnsweredBy != "maria" {
		t.Errorf("brief questions %+v", qs)
	}
}

// Linked tasks in a brief: live ones first, and each as a summary with its state.
func TestBriefLinkedTasks(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	goal := a.file("goal")
	closedKid := a.file("closed child", withParent(goal))
	liveKid := a.file("live child", withParent(goal))
	w.agent("worker").done(closedKid)
	blocker := a.file("blocker")
	doneBlocker := a.file("done blocker")
	task := a.file("task", withParent(goal), blockedBy(doneBlocker, blocker), relatedTo(closedKid))
	a.done(doneBlocker)
	after := a.file("after", blockedBy(task))

	g := a.show(goal)
	if got := ids(g.Children); !equal(got, []string{liveKid, task, closedKid}) {
		t.Errorf("children %v, want live ones first: %v", got, []string{liveKid, task, closedKid})
	}
	if g.Children[2].Outcome != closedKid+" works" || g.Children[2].State != api.StateDone || g.Children[1].State != api.StateBlocked {
		t.Errorf("children summaries %+v", g.Children)
	}
	b := a.show(task)
	if got := ids(b.BlockedBy); !equal(got, []string{blocker, doneBlocker}) {
		t.Errorf("blocked by %v, want the live blocker first", got)
	}
	if got := ids(b.Blocks); !equal(got, []string{after}) {
		t.Errorf("blocks %v", got)
	}
	if got := ids(b.Related); !equal(got, []string{closedKid}) {
		t.Errorf("related %v", got)
	}
	if got := ids(a.show(closedKid).Related); !equal(got, []string{task}) {
		t.Errorf("related, seen from the other side: %v", got)
	}
}

func TestDone(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	for name, args := range map[string]api.DoneArgs{
		"no outcome":              {Task: task, Evidence: "ran it"},
		"no evidence":             {Task: task, Outcome: "works"},
		"an outcome of two lines": {Task: task, Outcome: "works\nreally", Evidence: "ran it"},
	} {
		e := fails(a, api.OpDone, args, api.CodeUsage)
		if !hasHint(e, "--evidence") {
			t.Errorf("%s: hints %q", name, e.Hints)
		}
	}
	fails(a, api.OpDone, api.DoneArgs{Task: "T-99", Outcome: "x", Evidence: "y"}, api.CodeNotFound)

	t.Run("by the holder", func(t *testing.T) {
		held := a.file("held")
		a.claim(held)
		w.advance(time.Hour)
		res := ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: held, Outcome: " CSV export works ", Evidence: "exported the sample store\nand diffed it"})
		if res.Already || res.Check != "" || res.Task.Status != api.StatusDone || res.Task.Outcome != "CSV export works" ||
			res.Task.Claim != nil || res.Task.ClosedAt == nil || !res.Task.ClosedAt.Equal(testEpoch.Add(time.Hour)) {
			t.Errorf("result %+v", res)
		}
		d := a.show(held).Task
		if d.Evidence != "exported the sample store\nand diffed it" || d.ClosedBy != "s1" {
			t.Errorf("detail %+v", d)
		}
		if got := w.one(`SELECT json_extract(data, '$.direct'), summary FROM event WHERE task_id = ? AND op = 'done'`, num(held)); got != "NULL|closed by s1: CSV export works" {
			t.Errorf("done event %q", got)
		}
	})
	t.Run("a direct close is logged as such", func(t *testing.T) {
		res := a.done(task)
		if res.Task.State != api.StateDone {
			t.Errorf("result %+v", res)
		}
		if got := w.one(`SELECT json_extract(data, '$.direct'), summary FROM event WHERE task_id = ? AND op = 'done'`, num(task)); got != "1|closed directly by s1, without a claim: "+task+" works" {
			t.Errorf("done event %q", got)
		}
	})
	t.Run("held by another session", func(t *testing.T) {
		theirs := a.file("theirs")
		w.agent("s2").claim(theirs)
		e := fails(a, api.OpDone, api.DoneArgs{Task: theirs, Outcome: "x", Evidence: "y"}, api.CodeConflict)
		if !contains(e.Message, "s2") {
			t.Errorf("message %q", e.Message)
		}
	})
	t.Run("a canceled task", func(t *testing.T) {
		dropped := a.file("dropped")
		a.cancel(dropped, "not needed")
		e := fails(a, api.OpDone, api.DoneArgs{Task: dropped, Outcome: "x", Evidence: "y"}, api.CodeConflict)
		if !contains(e.Message, "not needed") || !hasHint(e, "bycatch reopen "+dropped) {
			t.Errorf("message %q, hints %q", e.Message, e.Hints)
		}
	})
	t.Run("a task that waits on a question or a blocker can still be closed", func(t *testing.T) {
		parked := a.file("parked")
		q := a.ask(parked, "Which way?").Question.ID
		blocker := a.file("blocker")
		blocked := a.file("blocked", blockedBy(blocker))
		a.done(parked)
		a.done(blocked)
		// done never touches a question.
		if got := w.one(`SELECT status FROM question WHERE id = ?`, num(q)); got != "open" {
			t.Errorf("question status %q after done", got)
		}
	})
}

// Reopening a done task clears what done set (the event keeps it) and appends the
// failure as a problem note.
func TestReopenDone(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	w.agent("worker").done(task)
	fails(a, api.OpReopen, api.ReopenArgs{Task: task}, api.CodeUsage) // the specific failure is required
	w.advance(time.Hour)
	res := a.reopen(task, "the export is empty for stores without notes")
	if res.Already || res.Undid != "" || res.Task.Status != api.StatusOpen || res.Task.State != api.StateReady ||
		res.Task.Outcome != "" || res.Task.ClosedAt != nil {
		t.Errorf("result %+v", res)
	}
	b := a.show(task)
	if b.Task.Evidence != "" || b.Task.ClosedBy != "" || b.Task.Bounces != 1 {
		t.Errorf("detail %+v", b.Task)
	}
	if len(b.Notes) != 1 || b.Notes[0].Kind != api.NoteProblem || b.Notes[0].Body != "the export is empty for stores without notes" ||
		b.Notes[0].Auto || b.Notes[0].Session != "s1" {
		t.Errorf("notes %+v", b.Notes)
	}
	ev := w.one(`SELECT note_id, json_extract(data, '$.outcome'), json_extract(data, '$.evidence'), json_extract(data, '$.closed_by'), json_extract(data, '$.closed_at'), summary
	               FROM event WHERE task_id = ? AND op = 'reopen'`, num(task))
	if want := itoa(b.Notes[0].ID) + "|" + task + " works|ran it|worker|" + itoa(testEpoch.Unix()) + "|reopened by s1: the export is empty for stores without notes"; ev != want {
		t.Errorf("reopen event\n got %q\nwant %q", ev, want)
	}
	if b.History[0].Op != "reopen" || !strings.Contains(b.History[0].Summary, "the export is empty") {
		t.Errorf("history %+v", b.History)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Summaries and messages are printed as they are, so free text is folded into one line
// before it goes into them: no line break and no tab survives. (No other control
// character gets as far as the store; stored_text_test.go.)
func TestSummariesAreOneLine(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	a.done(task)
	a.reopen(task, "first line\nsecond line\twith a tab")
	a.ask(task, "a question\nover two lines")
	a.cancel(task, "reason\r\nover two lines")
	for _, s := range w.rows(`SELECT summary FROM event ORDER BY id`) {
		if !isOneLine(s) {
			t.Errorf("summary %q is not one clean line", s)
		}
	}
	if got := w.one(`SELECT summary FROM event WHERE op = 'reopen'`); got != "reopened by s1: first line second line with a tab" {
		t.Errorf("reopen summary %q", got)
	}
	if got := w.one(`SELECT summary FROM event WHERE op = 'cancel'`); got != "canceled by s1: reason over two lines" {
		t.Errorf("cancel summary %q", got)
	}
	// Whatever a text holds, also one written before the rule or straight into the
	// tables, its summary is one clean line.
	if got := line("a\x1b[31mb\u0085c\u2028d\x00e\u009bf\x7fg\vh", 100); got != "a [31mb c d e f g h" {
		t.Errorf("line folds control characters to %q", got)
	}
	// The note keeps the text as it was written.
	if got := w.one(`SELECT body FROM note WHERE kind = 'problem'`); !strings.Contains(got, "first line\nsecond line\twith a tab") {
		t.Errorf("problem note %q", got)
	}
	// A long text is cut, with a mark.
	long := a.file("long")
	a.done(long)
	a.reopen(long, strings.Repeat("very long reason ", 40))
	got := w.one(`SELECT summary FROM event WHERE op = 'reopen' AND task_id = ?`, num(long))
	if n := len([]rune(got)); n != 200 || !strings.HasSuffix(got, "…") {
		t.Errorf("summary of %d characters: %q", n, got)
	}
}

func TestTextHelpers(t *testing.T) {
	for _, c := range []struct {
		sec  int64
		want string
	}{{28800, "8h"}, {5400, "1h30m"}, {90, "1m30s"}, {172800, "2d"}, {1, "1s"}, {0, "0s"}, {90061, "1d1h1m1s"}} {
		if got := span(c.sec); got != c.want {
			t.Errorf("span(%d) = %q, want %q", c.sec, got, c.want)
		}
	}
	for _, c := range []struct {
		sec  int64
		want string
	}{{0, "0s"}, {59, "59s"}, {60, "1m"}, {2400, "40m"}, {7200, "2h"}, {86400 + 3600, "25h"}, {3 * 86400, "3d"}} {
		if got := about(c.sec); got != c.want {
			t.Errorf("about(%d) = %q, want %q", c.sec, got, c.want)
		}
	}
	for in, want := range map[string]string{
		"plain":            "plain",
		"internal/auth.go": "internal/auth.go",
		"two words":        "'two words'",
		"it's":             `'it'\''s'`,
		"":                 "''",
		"$(rm -rf x)":      "'$(rm -rf x)'",
		"a\nb":             "'a\nb'",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"s1": "s1", "wt-1a2b3c4d": "wt-1a2b3c4d", "0b7c1e52-8d3f-4c8e-9a6b-1f2e3d4c5b6a": "0b7c1e52",
	} {
		if got := short(in); got != want {
			t.Errorf("short(%q) = %q, want %q", in, got, want)
		}
	}
	if got := cut("ünïcödé text", 5); got != "ünïc…" {
		t.Errorf("cut = %q", got)
	}
	if got := wallClock(testEpoch.Add(13*time.Hour+10*time.Minute).Unix(), testEpoch.Unix()); got != "22:10 UTC" {
		t.Errorf("wallClock today = %q", got)
	}
	if got := wallClock(testEpoch.Add(17*time.Hour).Unix(), testEpoch.Unix()); got != "Dec 11 02:00 UTC" {
		t.Errorf("wallClock tomorrow = %q", got)
	}
}
