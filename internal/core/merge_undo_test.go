package core

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// "Every merge can be undone" (SPEC, scenario 3). The store after an undo equals the
// store before the merge, apart from what DESIGN section 4 rule 7 says remains: the
// note the merge wrote on the survivor, the note that the merge was undone, and the
// events.

// stateWithoutLog is every table and column of the store except notes and events.
func (w *world) stateWithoutLog() string {
	w.t.Helper()
	var b strings.Builder
	for _, q := range []string{
		`SELECT 'task', * FROM task ORDER BY id`,
		`SELECT 'criterion', * FROM criterion ORDER BY task_id, pos`,
		`SELECT 'tag', * FROM tag ORDER BY task_id, kind, value`,
		`SELECT 'link', * FROM link ORDER BY kind, src, dst`,
		`SELECT 'question', * FROM question ORDER BY id`,
		`SELECT 'suspect', * FROM suspect ORDER BY task_id, other_id`,
		`SELECT 'note_tag', * FROM note_tag ORDER BY note_id, kind, value`,
		`SELECT 'task_search', rowid, title, why, tags FROM task_search ORDER BY rowid`,
		`SELECT 'lesson_search', rowid, body, tags FROM lesson_search ORDER BY rowid`,
		`SELECT 'state', id, state FROM task_state ORDER BY id`,
		`SELECT 'urgency', id, p FROM task_urgency ORDER BY id`,
	} {
		for _, r := range w.rows(q) {
			b.WriteString(r)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func TestMergeUndoRoundTrip(t *testing.T) {
	cases := []struct {
		name  string
		build func(w *world, a *actor) (dup, survivor string)
	}{
		{"two plain tasks", func(w *world, a *actor) (string, string) {
			return a.file("Login test fails randomly"), a.file("Fix flaky login test")
		}},
		{"with tags, criteria, a why and a question on each", func(w *world, a *actor) (string, string) {
			survivor := a.file("Fix flaky login test", withLabels("ci"), withKeywords("auth"), withPaths("internal/auth"))
			dup := a.file("Login test fails randomly", withWhy("Fails 1 run in 10."), withLabels("flaky"), withKeywords("random"),
				withDoneWhen("passes 50 runs", "root cause noted"))
			a.ask(dup, "Is this the same as the CI flake?")
			a.ask(survivor, "Which runner?")
			return dup, survivor
		}},
		{"the duplicate blocks tasks: some move, some stay", func(w *world, a *actor) (string, string) {
			survivor := a.file("survivor")
			dup := a.file("duplicate")
			a.file("moves", blockedBy(dup))
			a.file("survivor has it already", blockedBy(dup, survivor))
			a.update(api.UpdateArgs{Task: dup, AddBlocks: []string{survivor}})
			a.file("also moves", blockedBy(dup), withPriority(0))
			return dup, survivor
		}},
		{"the duplicate has a parent, children, blockers and related tasks", func(w *world, a *actor) (string, string) {
			goal := a.file("goal", withPriority(0))
			survivor := a.file("survivor")
			blocker := a.file("blocker")
			dup := a.file("duplicate", withParent(goal), blockedBy(blocker), relatedTo(survivor))
			a.file("child of the duplicate", withParent(dup))
			a.file("waits on the duplicate", blockedBy(dup))
			return dup, survivor
		}},
		{"the survivor is done", func(w *world, a *actor) (string, string) {
			survivor := a.file("survivor")
			w.agent("worker").done(survivor)
			dup := a.file("duplicate")
			a.file("waits on the duplicate", blockedBy(dup))
			return dup, survivor
		}},
		{"the duplicate's title is the survivor's title", func(w *world, a *actor) (string, string) {
			w.ranker.strong("Same title") // nothing strong: both are created
			survivor := a.file("Same title")
			return a.file("Same title"), survivor
		}},
		{"the survivor already has the duplicate's title as an alias", func(w *world, a *actor) (string, string) {
			survivor := a.file("survivor")
			a.add(api.AddArgs{Title: "Reported twice", DupOf: survivor})
			return a.file("Reported twice"), survivor
		}},
		{"the duplicate was suspected of duplicating the survivor", func(w *world, a *actor) (string, string) {
			survivor := a.file("Fix flaky login test")
			w.ranker.strong("Login test fails randomly", survivor)
			dup := a.file("Login test fails randomly", asNew())
			return dup, survivor
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("s1")
			dup, survivor := c.build(w, a)
			before := w.stateWithoutLog()
			notes := w.count(`SELECT count(*) FROM note`)

			merged := a.merge(dup, survivor)
			if during := w.stateWithoutLog(); during == before {
				t.Fatalf("the merge changed nothing")
			}
			if merged.Undo != "bycatch reopen "+dup {
				t.Errorf("undo command %q", merged.Undo)
			}
			res := a.reopen(dup, "")
			if res.Undid != "merge" {
				t.Errorf("reopen undid %q, want the merge", res.Undid)
			}

			if after := w.stateWithoutLog(); after != before {
				t.Errorf("the store after the undo differs from the store before the merge:\n%s", diffLines(before, after))
			}
			// What remains: two notes on the survivor, and the log.
			got := w.rows(`SELECT task_id, kind, auto FROM note ORDER BY id DESC LIMIT ?`, w.count(`SELECT count(*) FROM note`)-notes)
			want := []string{itoa(num(survivor)) + "|progress|1", itoa(num(survivor)) + "|progress|1"}
			if !equal(got, want) {
				t.Errorf("notes left by merge and undo: %v, want %v", got, want)
			}
			if ops := w.events(dup); !equal(ops[len(ops)-2:], []string{"merge", "undo"}) {
				t.Errorf("the duplicate's events end with %v, want merge then undo", ops[len(ops)-2:])
			}
		})
	}
}

// The same holds for a plain cancel.
func TestCancelUndoRoundTrip(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	goal := a.file("goal", withPriority(0))
	task := a.file("task", withParent(goal), withLabels("ci"))
	a.file("child", withParent(task))
	a.file("waiter", blockedBy(task))
	a.ask(task, "Keep it?")
	before := w.stateWithoutLog()

	a.cancel(task, "not needed")
	if w.stateWithoutLog() == before {
		t.Fatal("the cancel changed nothing")
	}
	a.reopen(task, "")
	if after := w.stateWithoutLog(); after != before {
		t.Errorf("the store after the undo differs from the store before the cancel:\n%s", diffLines(before, after))
	}
}
