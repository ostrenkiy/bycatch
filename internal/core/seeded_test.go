package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/seed"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// internal/seed writes a backlog straight into the tables. The tests here hold what it
// writes to the same standard as a store the operations produced: the core's own
// invariants, its own reading of the log, and its own way of writing every event.

// seededWorld fills a store with internal/seed and wraps it in the test harness, with
// the clock standing at the moment the backlog is as of.
func seededWorld(t testing.TB, o seed.Options) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), clock: &testClock{now: testEpoch}, ranker: &fakeRanker{}}
	o.Now = testEpoch
	if err := seed.Fill(context.Background(), w.dir, testProject, o); err != nil {
		t.Fatal(err)
	}
	w.hub = w.newHub()
	t.Cleanup(func() { w.hub.Close() })
	return w
}

var seededShapes = []seed.Options{
	{Tasks: 700, LiveShare: 0.5, Seed: 1},
	{Tasks: 700, LiveShare: 0.5, Seed: 2},
	{Tasks: 500, LiveShare: 0.2, Seed: 3},
	{Tasks: 500, LiveShare: 0.8, Seed: 4},
	{Tasks: 400, LiveShare: 1, Seed: 5},
	{Tasks: 60, LiveShare: 0.5, Seed: 6},
}

func shapeName(o seed.Options) string {
	return fmt.Sprintf("%d tasks, %.0f%% live, seed %d", o.Tasks, 100*o.LiveShare, o.Seed)
}

// A seeded store satisfies everything the operations promise about a store, and what
// the core computes from it agrees with the views, as it does for a store that grew.
func TestSeededStoreKeepsTheInvariants(t *testing.T) {
	shapes := seededShapes
	if testing.Short() || raceEnabled {
		shapes = shapes[:1]
	}
	for _, o := range shapes {
		t.Run(shapeName(o), func(t *testing.T) {
			w := seededWorld(t, o)
			if got := w.one(`PRAGMA integrity_check`); got != "ok" {
				t.Errorf("integrity check: %s", got)
			}
			if got := w.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
				t.Errorf("foreign key violations: %v", got)
			}
			before := w.snapshot()
			checkInvariants(t, w)
			checkAgainstViews(t, w, "seeded")
			checkGroomAgainstTables(t, w, "seeded")
			checkDigestAgainstTables(t, w, 14*24*time.Hour, "seeded")
			// None of that changed a row: no claim was past its expiry, so the first
			// sweep found nothing to do.
			if after := w.snapshot(); after != before {
				t.Errorf("reading a seeded store changed it:\n%s", diffLines(before, after))
			}
			checkSeeded(t, w)
		})
	}
}

// Small backlogs and odd shares are where a generator's corner cases live: one task, a
// goal that cannot find three children, no time left to close anything, everything
// live, nearly everything closed.
func TestSeededStoresOfManyShapes(t *testing.T) {
	shapes := 60
	if testing.Short() {
		shapes = 10
	}
	if raceEnabled {
		shapes = 4
	}
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < shapes; i++ {
		o := seed.Options{Tasks: 1 + r.IntN(260), LiveShare: []float64{0.05, 0.2, 0.5, 0.5, 0.8, 1}[r.IntN(6)], Seed: uint64(1000 + i)}
		w := seededWorld(t, o)
		checkSeeded(t, w)
		if i%3 == 0 {
			checkInvariants(t, w)
			checkGroomAgainstTables(t, w, "seeded")
		}
		if i%10 == 0 {
			checkAgainstViews(t, w, "seeded")
		}
		if got := w.one(`PRAGMA integrity_check`); got != "ok" {
			t.Errorf("integrity check: %s", got)
		}
		if got := w.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
			t.Errorf("foreign key violations: %v", got)
		}
		w.hub.Close()
		if t.Failed() {
			t.Fatalf("failed for %s", shapeName(o))
		}
	}
}

// checkSeeded holds a seeded store to what a store the operations produced always
// satisfies, beyond the invariants every test checks: the things that follow from how
// the operations write, and that nothing would notice if a seeder got them wrong.
func checkSeeded(t *testing.T, w *world) {
	t.Helper()
	for name, q := range map[string]string{
		"ids of events out of the order of time":    `SELECT count(*) FROM event a JOIN event b ON b.id = a.id + 1 WHERE b.at < a.at`,
		"ids of notes out of the order of time":     `SELECT count(*) FROM note a JOIN note b ON b.id = a.id + 1 WHERE b.created_at < a.created_at`,
		"ids of questions out of the order of time": `SELECT count(*) FROM question a JOIN question b ON b.id = a.id + 1 WHERE b.asked_at < a.asked_at`,
		"ids of tasks out of the order of time":     `SELECT count(*) FROM task a JOIN task b ON b.id = a.id + 1 WHERE b.created_at < a.created_at`,
		"tasks whose add event is not their first": `SELECT count(*) FROM task t WHERE (SELECT op || '|' || at FROM event e WHERE e.task_id = t.id ORDER BY e.id LIMIT 1)
		                                                 IS NOT 'add|' || t.created_at`,
		"tasks whose updated_at is not their last change": `SELECT count(*) FROM task t WHERE t.updated_at IS NOT
		                                                 (SELECT max(e.at) FROM event e WHERE e.task_id = t.id AND e.op <> 'lesson')`,
		"waits-on edges that point from a newer task to an older one": `SELECT (SELECT count(*) FROM task WHERE parent_id >= id) + (SELECT count(*) FROM link WHERE kind = 'blocks' AND src <= dst)`,
		"events of agents and people with an empty session":           `SELECT count(*) FROM event WHERE session = '' AND op <> 'retry_cap'`,
		"claims that do not run past now":                             `SELECT count(*) FROM task WHERE status = 'active' AND (claim_expires <= ` + itoa(testEpoch.Unix()) + ` OR claimed_at > ` + itoa(testEpoch.Unix()) + `)`,
		"claims renewed before they were taken or after now":          `SELECT count(*) FROM task WHERE status = 'active' AND (claim_expires - claim_ttl < claimed_at OR claim_expires - claim_ttl > ` + itoa(testEpoch.Unix()) + `)`,
		// A claim is taken on a ready task: with criteria, no live blocker, no
		// open question, no live child.
		"claimed tasks that could not have been claimed": `SELECT count(*) FROM task t WHERE t.status = 'active' AND (
		       NOT EXISTS (SELECT 1 FROM criterion k WHERE k.task_id = t.id)
		    OR EXISTS (SELECT 1 FROM question q WHERE q.task_id = t.id AND q.status = 'open')
		    OR EXISTS (SELECT 1 FROM link l JOIN task b ON b.id = l.src WHERE l.kind = 'blocks' AND l.dst = t.id AND b.status IN ('open','active'))
		    OR EXISTS (SELECT 1 FROM task c WHERE c.parent_id = t.id AND c.status IN ('open','active')))`,
		"claims whose time is not that of their claim event": `SELECT count(*) FROM task t WHERE t.status = 'active' AND t.claimed_at IS NOT
		       (SELECT e.at FROM event e WHERE e.task_id = t.id AND e.op = 'claim' ORDER BY e.id DESC LIMIT 1)`,
		"done tasks that do not match their done event": `SELECT count(*) FROM task t WHERE t.status = 'done' AND
		       (SELECT e.session || '|' || e.at || '|' || json_extract(e.data, '$.outcome') || '|' || json_extract(e.data, '$.evidence')
		          FROM event e WHERE e.task_id = t.id AND e.op = 'done' ORDER BY e.id DESC LIMIT 1)
		       IS NOT t.closed_by || '|' || t.closed_at || '|' || t.outcome || '|' || t.evidence`,
		"canceled tasks that do not match their cancel event": `SELECT count(*) FROM task t WHERE t.status = 'canceled' AND
		       (SELECT e.session || '|' || e.at || '|' || COALESCE(json_extract(e.data, '$.into'), 0) || '|' || (e.op = 'merge')
		          FROM event e WHERE e.task_id = t.id AND e.op IN ('cancel','merge') ORDER BY e.id DESC LIMIT 1)
		       IS NOT t.closed_by || '|' || t.closed_at || '|' || COALESCE(t.dup_of, 0) || '|' || (t.dup_of IS NOT NULL)`,
		"live tasks with what only a closed task has": `SELECT count(*) FROM task WHERE status IN ('open','active') AND
		       (outcome IS NOT NULL OR evidence IS NOT NULL OR closed_by IS NOT NULL OR dup_of IS NOT NULL)`,
		// Rule 7: an agent that cancels or merges what a person filed names the person.
		"agents that canceled a person's task on nobody's word": `SELECT count(*) FROM event e JOIN task t ON t.id = e.task_id
		      WHERE e.op IN ('cancel','merge') AND e.actor_kind = 'agent' AND (t.origin_kind = 'person' OR t.origin_for IS NOT NULL)
		        AND json_extract(e.data, '$.for') IS NULL AND json_extract(e.data, '$.confirmed') IS NULL`,
		// A merge leaves the title as an alias on the survivor.
		"merges without their alias on the survivor": `SELECT count(*) FROM task t WHERE t.dup_of IS NOT NULL AND NOT EXISTS
		       (SELECT 1 FROM tag g WHERE g.task_id = t.dup_of AND g.kind = 'alias' AND g.value = t.title)`,
		"tasks merged into a task that is canceled or merged away": `SELECT count(*) FROM task t JOIN task s ON s.id = t.dup_of WHERE s.status = 'canceled'`,
		// A session comes back only to a task its own session end released last.
		"resumed claims that do not follow their own session end": `SELECT count(*) FROM event c WHERE c.op = 'claim' AND json_extract(c.data, '$.resumed') AND
		       (SELECT p.op || '|' || p.session || '|' || json_extract(p.data, '$.reason') FROM event p
		         WHERE p.task_id = c.task_id AND p.id < c.id ORDER BY p.id DESC LIMIT 1) IS NOT 'release|' || c.session || '|session_end'`,
		// An expiry comes after the claim's whole TTL of silence from its holder.
		"expiries sooner than the TTL after the holder's last sign": `SELECT count(*) FROM event x WHERE x.op = 'expire' AND x.at - json_extract(x.data, '$.ttl') <=
		       (SELECT max(p.at) FROM event p WHERE p.task_id = x.task_id AND p.id < x.id AND p.session = x.session)`,
		"criteria not numbered from one without a gap":        `SELECT count(*) FROM (SELECT task_id FROM criterion GROUP BY task_id HAVING max(pos) <> count(*) OR min(pos) <> 1)`,
		"lessons that replace a lesson written after them":    `SELECT count(*) FROM note o JOIN note n ON n.id = o.superseded_by WHERE n.id <= o.id OR n.kind <> 'lesson' OR o.kind <> 'lesson'`,
		"lessons without a full-text row":                     `SELECT count(*) FROM note n WHERE n.kind = 'lesson' AND NOT EXISTS (SELECT 1 FROM lesson_search s WHERE s.rowid = n.id AND s.body = n.body)`,
		"pairs filed apart whose later task is not the newer": `SELECT count(*) FROM suspect WHERE other_id >= task_id`,
	} {
		if n := w.count(q); n != 0 {
			t.Errorf("%s: %d", name, n)
		}
	}
}

// Every event a seeded store holds is the event the core would have written: its data
// decodes into the core's own type for that kind of event with nothing left over and
// encodes back to the same bytes, and its summary is the line the core composes.
func TestSeededEventsAreTheCoresOwn(t *testing.T) {
	if raceEnabled {
		t.Skip("compares some thirteen thousand events on one goroutine")
	}
	w := seededWorld(t, seed.Options{Tasks: 2500, LiveShare: 0.5, Seed: 11})
	ctx := context.Background()
	type row struct {
		eventRow
		NoteBody, NoteKind, QuestionText, TaskTitle string
	}
	var events []row
	err := w.store().Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT e.id, e.at, e.actor, e.actor_kind, e.session, e.op, COALESCE(e.task_id, 0),
		         COALESCE(e.question_id, 0), COALESCE(e.note_id, 0), e.summary, e.data,
		         COALESCE(n.body, ''), COALESCE(n.kind, ''), COALESCE(qu.text, ''), COALESCE(t.title, '')
		    FROM event e LEFT JOIN note n ON n.id = e.note_id LEFT JOIN question qu ON qu.id = e.question_id
		         LEFT JOIN task t ON t.id = e.task_id ORDER BY e.id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.ID, &r.At, &r.Actor, &r.Kind, &r.Session, &r.Op, &r.Task, &r.Question, &r.Note, &r.Summary, &r.Data,
				&r.NoteBody, &r.NoteKind, &r.QuestionText, &r.TaskTitle); err != nil {
				return err
			}
			events = append(events, r)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}

	// strict decodes an event's data into the core's type and holds the bytes to what
	// the core's own encoding of that value is.
	strict := func(e row, into any) {
		t.Helper()
		dec := json.NewDecoder(strings.NewReader(e.Data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(into); err != nil {
			t.Errorf("event %d (%s): data %s does not decode into %T: %v", e.ID, e.Op, e.Data, into, err)
			return
		}
		back, err := json.Marshal(into)
		if err != nil || !bytes.Equal(back, []byte(e.Data)) {
			t.Errorf("event %d (%s): data\n  %s\nthe core writes\n  %s", e.ID, e.Op, e.Data, back)
		}
	}
	seen := map[string]int{}
	failures := 0
	for _, e := range events {
		seen[e.Op]++
		me := short(e.Session)
		want := ""
		byTool := false
		switch e.Op {
		case evAdd:
			var d addData
			strict(e, &d)
			want = "filed by " + me
			if d.For != "" {
				want += " for " + d.For
			}
			if d.While != 0 {
				want += " while working on " + ref(d.While)
			}
		case evAddDup:
			var d addDupData
			strict(e, &d)
			want = fmt.Sprintf("report %s added by %s", quoted(d.Title, 80), me)
			if e.Note == 0 || !strings.HasPrefix(e.NoteBody, "reported again as "+quoted(d.Title, 200)) {
				t.Errorf("event %d: the report's note reads %q", e.ID, e.NoteBody)
			}
		case evClaim:
			var d claimData
			strict(e, &d)
			want = "claimed by " + me
			switch {
			case d.Resumed:
				want = fmt.Sprintf("claimed again by %s on resume", me)
			case d.Check == api.CheckIndependent:
				want += " for its completion check"
			case d.Check == api.CheckSelf:
				want += " for its completion check, as a self-check"
			}
			if d.TTL <= 0 {
				t.Errorf("event %d: a claim with TTL %d", e.ID, d.TTL)
			}
		case evRelease:
			var d releaseData
			strict(e, &d)
			switch d.Reason {
			case reasonHandoff:
				want = fmt.Sprintf("released by %s with a handoff", me)
				if e.Note == 0 || e.Note != d.Note || e.NoteKind != api.NoteHandoff {
					t.Errorf("event %d: a handoff release without its note", e.ID)
				}
			case reasonReleased:
				want = fmt.Sprintf("released by %s without a note", me)
			case reasonSessionEnd:
				want = fmt.Sprintf("released at session end by %s, without a handoff", me)
				if e.Note != d.Note || e.NoteBody != noHandoffNote || d.Hook == "" {
					t.Errorf("event %d: a session end without its automatic note or its reason: %s", e.ID, e.Data)
				}
			default:
				t.Errorf("event %d: release with reason %q", e.ID, d.Reason)
			}
			if d.Holder != e.Session || d.TTL <= 0 || d.Actor != e.Actor {
				t.Errorf("event %d: release data %s for session %s", e.ID, e.Data, e.Session)
			}
		case evExpire:
			var d releaseData
			strict(e, &d)
			byTool = true
			want = fmt.Sprintf("claim by %s expired after %s without a write", short(d.Holder), span(d.TTL))
			if e.Session != d.Holder || d.Claimed == 0 || d.Actor == "" {
				t.Errorf("event %d: expire data %s for session %q", e.ID, e.Data, e.Session)
			}
		case evPark:
			var d releaseData
			strict(e, &d)
			want = fmt.Sprintf("parked by %s on %s", me, qref(d.Question))
			if d.Question != e.Question || d.Holder != e.Session {
				t.Errorf("event %d: park data %s", e.ID, e.Data)
			}
		case evSplit:
			var d releaseData
			strict(e, &d)
			want = fmt.Sprintf("claim given back by %s: split, first child %s", me, ref(d.Child))
		case evNote:
			var d noteData
			strict(e, &d)
			want = fmt.Sprintf("%s note by %s", d.Kind, me)
			if d.Auto {
				want = fmt.Sprintf("automatic %s note: %s", d.Kind, line(e.NoteBody, 80))
			}
			if d.Kind != e.NoteKind {
				t.Errorf("event %d: note event of kind %q for a %q note", e.ID, d.Kind, e.NoteKind)
			}
		case evLesson:
			var d lessonData
			strict(e, &d)
			want = fmt.Sprintf("lesson %s (%s) by %s", lref(d.Lesson), d.Kind, me)
			if d.Lesson != e.Note {
				t.Errorf("event %d: lesson data %s for note %d", e.ID, e.Data, e.Note)
			}
		case evSupersede:
			var d lessonData
			strict(e, &d)
			want = fmt.Sprintf("%s superseded by %s", lref(d.Lesson), lref(d.By))
		case evUpdate:
			var d updateData
			strict(e, &d)
			want = fmt.Sprintf("updated by %s: %s", me, strings.Join(d.Changed, ", "))
		case evDone:
			var d doneData
			strict(e, &d)
			want = fmt.Sprintf("closed by %s: %s", me, d.Outcome)
			if d.Direct {
				want = fmt.Sprintf("closed directly by %s, without a claim: %s", me, d.Outcome)
			}
			switch d.Check {
			case api.CheckIndependent:
				want += " (completion check)"
			case api.CheckSelf:
				want += " (completion check, as a self-check)"
			}
		case evReopen:
			var d reopenData
			strict(e, &d)
			want = fmt.Sprintf("reopened by %s: %s", me, d.Because)
			if e.Note != d.Note || e.NoteBody != d.Because || e.NoteKind != api.NoteProblem || d.Outcome == "" || d.ClosedBy == "" || d.ClosedAt == 0 {
				t.Errorf("event %d: reopen data %s with note %q", e.ID, e.Data, e.NoteBody)
			}
		case evCancel, evMerge:
			var d cancelData
			strict(e, &d)
			want = fmt.Sprintf("canceled by %s: %s", me, d.Reason)
			if e.Op == evMerge {
				want = fmt.Sprintf("merged into %s by %s", ref(d.Into), me)
				// (The alias is recorded when the merge added it; a survivor that had
				// the same alias already gains nothing.)
				if e.Note != d.Note || !strings.HasPrefix(e.NoteBody, "merged "+ref(e.Task)+": "+e.TaskTitle) || (d.Alias != "" && d.Alias != e.TaskTitle) {
					t.Errorf("event %d: merge data %s with note %q", e.ID, e.Data, e.NoteBody)
				}
			}
			if d.For != "" {
				want += ", for " + d.For
			}
		case evAsk:
			var d askData
			strict(e, &d)
			want = fmt.Sprintf("%s asked by %s: %s", qref(e.Question), me, line(e.QuestionText, 100))
		case evAnswer:
			var d answerData
			strict(e, &d)
			want = fmt.Sprintf("%s answered by %s", qref(e.Question), e.Actor)
			if d.For != "" {
				want += " for " + d.For
			}
		case evRetryCap:
			var d retryCapData
			strict(e, &d)
			byTool = true
			want = fmt.Sprintf("held after %d bounces (%s); %s asks a person how to proceed", d.Count, d.breakdown(), qref(e.Question))
			// The problem's text is the one the core composes, around the words of the
			// bounce that tripped the cap.
			prefix := fmt.Sprintf("%s bounced %d times (%s). Last: \"", ref(e.Task), d.Count, d.breakdown())
			if !strings.HasPrefix(e.QuestionText, prefix) || !strings.HasSuffix(e.QuestionText, "\". Rewrite it, split it, cancel it, or say how to proceed.") {
				t.Errorf("event %d: the retry cap's problem reads %q", e.ID, e.QuestionText)
			}
			if d.Count < retryCap || d.Count != d.Released+d.Expired+d.Reopened+d.Failed || e.Session != "" {
				t.Errorf("event %d: retry cap data %s, session %q", e.ID, e.Data, e.Session)
			}
		default:
			t.Errorf("event %d: a seeded store has a %q event the test does not know", e.ID, e.Op)
		}
		if got := line(want, 200); e.Summary != got {
			failures++
			if failures < 20 {
				t.Errorf("event %d (%s): summary\n  %q\nthe core writes\n  %q", e.ID, e.Op, e.Summary, got)
			}
		}
		// Who an event is attributed to: the tool itself for expiry and the retry cap.
		if byTool != (e.Actor == brand.SystemActor()) || (byTool && e.Kind != api.KindAgent) {
			t.Errorf("event %d (%s) is attributed to %s (%s)", e.ID, e.Op, e.Actor, e.Kind)
		}
	}
	// The backlog has every kind of event the seeder is meant to write.
	for _, op := range []string{evAdd, evAddDup, evClaim, evRelease, evExpire, evPark, evSplit, evNote, evLesson, evSupersede, evUpdate,
		evDone, evReopen, evCancel, evMerge, evAsk, evAnswer, evRetryCap} {
		if seen[op] == 0 {
			t.Errorf("the seeded backlog has no %s event", op)
		}
	}
	t.Logf("%d events: %v", len(events), seen)

	// Questions the tool asked are attributed as the core attributes them.
	if n := w.count(`SELECT count(*) FROM question WHERE (source = 'retry_cap') <> (asked_actor = ? AND asked_kind = 'agent' AND asked_session = '' AND kind = 'problem')`, brand.SystemActor()); n != 0 {
		t.Errorf("%d questions are attributed to the wrong asker", n)
	}
}

// The log of a seeded store means to the core what it was meant to mean: bounces,
// completion checks, and the full-text rows.
func TestSeededStoreReadsAsIntended(t *testing.T) {
	if raceEnabled {
		t.Skip("reads the log of 2,500 tasks one by one on one goroutine")
	}
	w := seededWorld(t, seed.Options{Tasks: 2500, LiveShare: 0.5, Seed: 12})
	observer := w.agent("observer")
	capped := map[int64]bool{}
	for _, r := range w.rows(`SELECT task_id FROM question WHERE source = 'retry_cap' AND status = 'open'`) {
		id, _ := strconv.ParseInt(r, 10, 64)
		capped[id] = true
	}
	n := w.count(`SELECT count(*) FROM task`)
	stuck, bounced := 0, 0
	w.inRead(observer, func(c *opCtx) error {
		for id := int64(1); id <= int64(n); id++ {
			// Rule 6: the retry cap holds exactly the tasks with three unforgiven bounces.
			bs, err := c.bounces(id)
			if err != nil {
				return err
			}
			if len(bs) > 0 {
				bounced++
			}
			if (len(bs) >= retryCap) != capped[id] {
				t.Errorf("%s has %d unforgiven bounces and an open retry-cap problem: %v", ref(id), len(bs), capped[id])
			}
			if capped[id] {
				stuck++
			}
			// The full-text row is the one the core's reindex writes.
			tags, err := c.allTags(id)
			if err != nil {
				return err
			}
			var title, why, stored string
			if _, err := c.get([]any{&title, &why, &stored}, `SELECT title, why, tags FROM task_search WHERE rowid = ?`, id); err != nil {
				return err
			}
			row, err := c.task(id)
			if err != nil {
				return err
			}
			if want := store.SearchTags(tags["keyword"], tags["alias"], tags["label"], tags["path"]); stored != want || title != row.Title || why != row.Why {
				t.Errorf("%s: full-text row %q / %q, the core writes %q / %q", ref(id), title, stored, row.Title, want)
			}
		}
		return nil
	})
	if stuck == 0 || bounced < n/20 {
		t.Errorf("%d tasks are held by the retry cap and %d have bounced; the backlog does not exercise the rule", stuck, bounced)
	}

	// Rule 5: every claim and close of a task that had children by then is recorded as
	// a completion check, independent exactly when the session had no claim or done
	// event under the goal before it.
	parents := map[string]bool{}
	for _, r := range w.rows(`SELECT DISTINCT parent_id FROM task WHERE parent_id IS NOT NULL`) {
		parents[r] = true
	}
	checks := map[string]int{}
	for _, r := range w.rows(`SELECT e.id, e.task_id, e.session, COALESCE(json_extract(e.data, '$.check'), ''), e.op
	                            FROM event e WHERE e.op IN ('claim','done') ORDER BY e.id`) {
		f := strings.Split(r, "|")
		event, _ := strconv.ParseInt(f[0], 10, 64)
		task, _ := strconv.ParseInt(f[1], 10, 64)
		want := ""
		if parents[f[1]] {
			hadChildren := w.count(`SELECT count(*) FROM task c WHERE c.parent_id = ? AND
			      (SELECT min(a.id) FROM event a WHERE a.task_id = c.id AND a.op = 'add') < ?`, task, event) > 0
			worked := w.count(sqlDescendants+`SELECT count(*) FROM d JOIN event x ON x.task_id = d.id
			      WHERE x.session = ?2 AND x.op IN ('claim','done') AND x.id < ?3`, task, f[2], event) > 0
			switch {
			case hadChildren && worked:
				want = api.CheckSelf
			case hadChildren:
				want = api.CheckIndependent
			}
		}
		if f[3] != want {
			t.Errorf("event %s (%s of T-%s by %s) records check %q, the log says %q", f[0], f[4], f[1], f[2], f[3], want)
		}
		checks[f[3]]++
	}
	if checks[api.CheckIndependent] == 0 {
		t.Errorf("no completion check in the seeded backlog: %v", checks)
	}

	// show makes sense of tasks in every state.
	for _, state := range []string{"ready", "active", "blocked", "waiting", "stuck", "goal", "no-criteria", "done", "canceled"} {
		tasks := w.rows(`SELECT ref FROM tasks WHERE state = ? ORDER BY id DESC LIMIT 5`, state)
		if len(tasks) == 0 {
			t.Errorf("no seeded task is %s", state)
		}
		for _, id := range tasks {
			if b := observer.show(id); b.Task.State != state || b.Task.ID != id {
				t.Errorf("show %s: state %s, want %s", id, b.Task.State, state)
			}
		}
	}
}

// SPEC scenario 3: "Start from a seeded messy backlog. groom lists each finding with ids,
// a reason and a suggested command. A session fixes them with ordinary commands, and
// groom then reports nothing." The session here takes each finding's suggestions in
// the order given and moves on to the next when one is refused: rule 7 stands between
// an agent and a merge of what a person filed.
func TestGroomASeededStoreUntilClean(t *testing.T) {
	tasks := 4000
	if testing.Short() || raceEnabled {
		tasks = 400
	}
	w := seededWorld(t, seed.Options{Tasks: tasks, LiveShare: 0.5, Seed: 31})
	groomer, maria := w.agent("groomer"), w.person("maria")
	first := groomer.groom()
	seen := map[string]int{}
	for _, f := range first.Findings {
		seen[f.Kind]++
		if f.Reason == "" || len(f.IDs) == 0 || len(f.Suggest) == 0 {
			t.Errorf("finding without ids, a reason or a suggestion: %+v", f)
		}
	}
	for _, kind := range []string{api.FindingDuplicates, api.FindingNoCriteria, api.FindingOrphaned, api.FindingStuck, api.FindingOldQuestion} {
		if seen[kind] == 0 && tasks == 4000 {
			t.Errorf("the seeded backlog has no %s finding: %v", kind, seen)
		}
	}
	if first.Total != seen[api.FindingDuplicates]+seen[api.FindingNoCriteria]+seen[api.FindingOrphaned] ||
		first.Waiting != seen[api.FindingStuck]+seen[api.FindingOldQuestion] || first.Total < 5 {
		t.Fatalf("total %d and waiting %d for %v", first.Total, first.Waiting, seen)
	}

	fixed, refused := 0, 0
	for round := 0; ; round++ {
		res := ok[api.GroomResult](groomer, api.OpGroom, api.GroomArgs{})
		if res.Total == 0 {
			break
		}
		if round > first.Total {
			t.Fatalf("grooming does not converge: %d findings left of %d", res.Total, first.Total)
		}
		for _, f := range res.Findings {
			if f.WaitingOn != "" {
				continue
			}
			done := false
			for _, suggestion := range f.Suggest {
				err := groomer.attempt(suggestion)
				if err == nil {
					done = true
					fixed++
					break
				}
				// A refusal or a conflict is an answer, not a fault: the next
				// suggestion is the way round it.
				if err.Code != api.CodeRefused && err.Code != api.CodeConflict {
					t.Fatalf("%s failed: %s (%s)", suggestion, err.Message, err.Code)
				}
				refused++
			}
			if !done {
				t.Fatalf("none of the suggestions for %s %v worked: %q", f.Kind, f.IDs, f.Suggest)
			}
		}
	}
	if fixed < first.Total {
		t.Errorf("%d fixes for %d findings", fixed, first.Total)
	}
	t.Logf("%d findings fixed with the suggested commands; %d suggestions were refused on the way", fixed, refused)

	// What waits on a person is still there, and goes when the person has answered.
	clean := groomer.groom()
	if clean.Total != 0 || clean.Waiting < first.Waiting {
		t.Errorf("after grooming: total %d, waiting %d (was %d)", clean.Total, clean.Waiting, first.Waiting)
	}
	for _, f := range clean.Findings {
		groomer.run(f.Suggest[0])
		maria.answer(f.WaitingOn, "Go ahead.")
	}
	if res := groomer.groom(); res.Total != 0 || res.Waiting != 0 || len(res.Findings) != 0 {
		t.Errorf("a groomed backlog whose questions are answered reports %+v", res)
	}
	if p := groomer.prime(); p.GroomFindings != 0 {
		t.Errorf("prime counts %d grooming findings in a clean backlog", p.GroomFindings)
	}
	checkGroomAgainstTables(t, w, "after grooming")
	assertNoLoop(t, w)
}

// The operations work on a seeded store as on any other: everything that was canceled
// or merged can be undone, what was done can be reopened, holders can go on and finish,
// questions can be answered, sessions can end and resume; and after a few hundred more
// operations by other sessions the store still satisfies every invariant.
func TestOperationsOnASeededStore(t *testing.T) {
	steps, tasks := 300, 600
	if testing.Short() || raceEnabled {
		steps, tasks = 80, 250
	}
	w := seededWorld(t, seed.Options{Tasks: tasks, LiveShare: 0.5, Seed: 21})
	maria := w.person("maria")
	// The fake ranker finds no duplicates and no lessons: these are the rules' tests.

	// Undo every merge and a share of the cancels, newest first.
	for _, r := range w.rows(`SELECT 'T-' || id, COALESCE(dup_of, 0), title FROM task WHERE status = 'canceled' ORDER BY id DESC`) {
		f := strings.SplitN(r, "|", 3)
		if f[1] == "0" && num(f[0])%3 != 0 {
			continue
		}
		res := maria.reopen(f[0], "not a duplicate after all")
		if res.Task.Status != api.StatusOpen || (f[1] != "0") != (res.Undid == evMerge) {
			t.Errorf("undo of %s: %+v", f[0], res)
		}
		if f[1] != "0" && w.one(`SELECT COALESCE(json_extract(data, '$.alias'), '') FROM event WHERE task_id = ? AND op = 'merge'`, num(f[0])) != "" {
			// The survivor loses the alias the merge gave it.
			if n := w.count(`SELECT count(*) FROM tag WHERE task_id = ? AND kind = 'alias' AND value = ?`, f[1], f[2]); n != 0 {
				t.Errorf("the alias %q is still on T-%s after the merge of %s was undone", f[2], f[1], f[0])
			}
		}
	}
	// Reopen some of what was done.
	for _, id := range w.rows(`SELECT 'T-' || id FROM task WHERE status = 'done' AND id % 7 = 0 ORDER BY id`) {
		if res := maria.reopen(id, "it is back"); res.Task.Status != api.StatusOpen {
			t.Errorf("reopen of %s: %+v", id, res)
		}
	}
	// Every holder writes a note; half of them finish, a quarter end their session and
	// resume, the rest hand off.
	for i, r := range w.rows(`SELECT 'T-' || id, claim_session, claim_actor FROM task WHERE status = 'active' ORDER BY id`) {
		f := strings.Split(r, "|")
		holder := &actor{w: w, hub: w.hub, meta: api.Meta{Actor: f[2], Kind: api.KindAgent, Session: f[1]}}
		holder.note(f[0], "still on it")
		held := func() bool {
			return w.one(`SELECT COALESCE(claim_session, '') FROM task WHERE id = ?`, num(f[0])) == f[1]
		}
		switch i % 4 {
		case 0, 1:
			// (A goal whose child was reopened above cannot be closed; that conflict is
			// the right answer, not a fault.)
			if held() {
				try[api.DoneResult](holder, api.OpDone, api.DoneArgs{Task: f[0], Outcome: "finished", Evidence: "ran it"})
			}
		case 2:
			holder.handoff(f[0], "over to the next session")
		case 3:
			// A session that holds several tasks releases them all at its end, and
			// takes back the ones that are still ready.
			if !held() {
				continue
			}
			holder.endSession()
			ready := w.one(`SELECT state FROM task_state WHERE id = ?`, num(f[0])) == api.StateReady
			back := holder.startSession("resume")
			if took := contains(strings.Join(back.Reclaimed, " ")+" ", f[0]+" "); took != ready {
				t.Errorf("session %s ended holding %s (ready afterwards: %v) and on resume took back %v", f[1], f[0], ready, back.Reclaimed)
			}
		}
	}
	// A person answers every question that is open.
	for _, q := range w.rows(`SELECT ref FROM open_questions ORDER BY id`) {
		maria.answer(q, "Go ahead.")
	}
	checkInvariants(t, w)
	checkAgainstViews(t, w, "after undoing, reopening and answering")

	// Then a few sessions work on it as on any backlog.
	s := &simulation{w: w, r: rand.New(rand.NewPCG(9, 9)), maria: maria}
	for _, name := range []string{"s1", "s2", "s3", "s4"} {
		s.actors = append(s.actors, w.agent(name))
	}
	s.actors = append(s.actors, maria)
	for i := 1; i <= steps; i++ {
		s.step()
		if t.Failed() {
			t.Fatalf("stopped after step %d", i)
		}
	}
	// And the queue is worked off from the top for a while.
	for i := 0; i < 40; i++ {
		worker := w.agent("worker-" + strconv.Itoa(i))
		res := worker.next()
		if !res.Claimed {
			break
		}
		if res.Check == "" || res.Check == api.CheckIndependent {
			worker.done(res.Brief.Task.ID)
		}
	}
	checkInvariants(t, w)
	checkAgainstViews(t, w, "after working on the seeded store")
	checkGroomAgainstTables(t, w, "after working on the seeded store")
	if got := w.one(`PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity check: %s", got)
	}
	if got := w.rows(`PRAGMA foreign_key_check`); len(got) != 0 {
		t.Errorf("foreign key violations: %v", got)
	}
}
