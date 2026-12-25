// Package seed fills a store with a realistic, deterministic backlog, for the
// benchmark, the timing tests and demos.
//
// It writes rows straight into the tables, in one transaction, because filing ten
// thousand tasks through the operations takes minutes. What it writes is nonetheless
// what the operations would have written: every task has the log that led to its
// present state, claims are held by sessions that claimed them, a task the retry cap
// holds has bounced three times, a goal that was checked was checked by a session the
// log allows, and the full-text rows are built the way the core builds them. A test in
// internal/core holds a seeded store to the core's own invariants and decodes every
// event with the core's own types.
//
// The same Options give the same rows.
package seed

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"sort"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// Options say what backlog to write.
type Options struct {
	// Tasks is how many tasks the backlog has.
	Tasks int
	// LiveShare is the share of tasks that are open or active, above 0 and at most 1;
	// zero means one half. Old tasks are mostly closed and new ones mostly live.
	LiveShare float64
	// Seed selects the backlog: the same seed gives the same one.
	Seed uint64
	// Now is the moment the backlog is as of: the newest task was filed just before
	// it, and the claims that are held run past it. Zero means the system clock. A
	// process that reads the store with a clock much later than Now finds those
	// claims expired, so benchmarks pass the time of their own clock.
	Now time.Time
}

// Fill writes the backlog into the store of a project, the file store.Path names, which
// is created with its directories when it is missing and must not hold a backlog
// already. Nothing is created for a project name that is not one.
func Fill(ctx context.Context, dataDir, project string, o Options) error {
	switch {
	case dataDir == "":
		return api.Errorf(api.CodeUsage, "no data directory was given").
			Hint("pass the directory the stores belong in; %s names the usual one", brand.Env("DATA_DIR"))
	case !store.ValidProject(project):
		return api.Errorf(api.CodeUsage, "%q is not a project name", project).
			Hint("a project name is lower-case letters, digits, '.', '_' or '-', at most 64 characters, starting with a letter or digit")
	case o.Tasks < 1:
		return api.Errorf(api.CodeUsage, "a backlog of %d tasks cannot be written", o.Tasks).Hint("set Tasks to 1 or more")
	case o.LiveShare < 0 || o.LiveShare > 1:
		return api.Errorf(api.CodeUsage, "a live share of %v is not a share", o.LiveShare).
			Hint("set LiveShare above 0 and at most 1, or leave it 0 for one half")
	}
	if o.LiveShare == 0 {
		o.LiveShare = 0.5
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}

	g := &gen{o: o, r: rand.New(rand.NewPCG(o.Seed, 0x7f4a7c159e3779b9)), now: o.Now.Unix()}
	g.start = g.now - backlogAge
	for _, name := range people {
		g.persons = append(g.persons, &who{actor: name, kind: api.KindPerson, resolved: true,
			session: fmt.Sprintf("wt-%08x", uint32(mix(hashName(name))))})
	}
	g.plan()
	for id := o.Tasks; id >= 1; id-- {
		g.history(g.tasks[id])
	}
	g.extras()
	if err := g.finalize(); err != nil {
		return err
	}

	st, err := store.Open(ctx, store.Path(dataDir, project))
	if err != nil {
		return err
	}
	if err := st.Write(ctx, func(tx store.Tx) error { return g.write(ctx, tx) }); err != nil {
		st.Close()
		return err
	}
	return st.Close()
}

func hashName(s string) uint64 {
	h := uint64(1469598103934665603)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 1099511628211
	}
	return h
}

// extras adds what belongs to no task: questions about no task, and lessons that stand
// on their own, some of which replace an older lesson.
func (g *gen) extras() {
	n := g.o.Tasks
	asker := func(at int64) *who {
		if g.chance(40) {
			return g.person()
		}
		return g.agentAt(at)
	}
	ask := func(at int64, text string) *question {
		by := asker(at)
		q := &question{at: at, seq: g.nextSeq(), kind: api.QuestionKindQuestion, text: text, source: api.QuestionSourceAsked,
			status: api.QuestionOpen, askedBy: by}
		g.questions = append(g.questions, q)
		g.events = append(g.events, &event{at: at, seq: g.nextSeq(), by: by, op: "ask", question: q,
			summary: func() string {
				return fmt.Sprintf("%s asked by %s: %s", qref(q.id), short(by.session), line(text, 100))
			},
			data: func() any { return askData{Kind: api.QuestionKindQuestion} }})
		return q
	}
	for i := 0; i < max(n/500, 1); i++ {
		ask(g.between(max(g.start, g.now-30*day), g.now-3600), "May agents "+g.pick(nexts)+" without asking first?")
	}
	for i := 0; i < max(n/250, 1); i++ {
		at := g.between(g.start, g.now-2*3600)
		q := ask(at, "Is the "+g.pick(things)+" ours to change "+g.pick(qualifiers)+"?")
		by := g.person()
		q.status, q.answer, q.answeredBy = api.QuestionAnswered, g.answerText(), by
		q.answeredAt = min(at+g.between(600, 3*day), g.now-1)
		g.events = append(g.events, &event{at: q.answeredAt, seq: g.nextSeq(), by: by, op: "answer", question: q,
			summary: func() string { return fmt.Sprintf("%s answered by %s", qref(q.id), by.actor) },
			data:    func() any { return answerData{Source: api.QuestionSourceAsked} }})
	}

	// Lessons, oldest first, so that a lesson can replace one that was written before it.
	var lessons []*note
	for _, nt := range g.notes {
		if nt.kind == api.NoteLesson {
			lessons = append(lessons, nt)
		}
	}
	count := max(n/100, 3)
	times := make([]int64, count)
	for i := range times {
		times[i] = g.between(g.start, g.now-1)
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	for _, at := range times {
		by := asker(at)
		thing := g.pick(things)
		kind := []string{api.LessonGotcha, api.LessonHowTo, api.LessonDecision}[g.r.IntN(3)]
		body := upperFirst(g.pick(cautions)) + "; for the " + thing + ", " + g.pick(nexts) + "."
		nt := &note{at: at, seq: g.nextSeq(), kind: api.NoteLesson, lessonKind: kind, body: body, by: by,
			keywords: []string{firstWord(thing)}}
		if g.chance(50) {
			nt.labels = []string{g.pick(areas)}
		}
		if g.chance(30) {
			nt.paths = []string{"internal/" + g.pick(areas)}
		}
		// One in ten replaces an older lesson that nothing has replaced yet.
		var old *note
		if g.chance(10) {
			var open []*note
			for _, l := range lessons {
				if l.supersededBy == nil && l.at < at {
					open = append(open, l)
				}
			}
			if len(open) > 0 {
				old = open[g.r.IntN(len(open))]
				old.supersededBy = nt
			}
		}
		g.notes = append(g.notes, nt)
		lessons = append(lessons, nt)
		g.events = append(g.events, &event{at: at, seq: g.nextSeq(), by: by, op: "lesson", note: nt,
			summary: func() string { return fmt.Sprintf("lesson %s (%s) by %s", lref(nt.id), kind, short(by.session)) },
			data: func() any {
				d := lessonData{Lesson: nt.id, Kind: kind}
				if old != nil {
					d.Supersedes = old.id
				}
				return d
			}})
		if old != nil {
			g.events = append(g.events, &event{at: at, seq: g.nextSeq(), by: by, op: "supersede", note: old,
				summary: func() string { return fmt.Sprintf("%s superseded by %s", lref(old.id), lref(nt.id)) },
				data:    func() any { return lessonData{Lesson: old.id, By: nt.id} }})
		}
	}
}

func firstWord(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			return s[:i]
		}
	}
	return s
}

// finalize hands out the ids of notes, questions and events in the order of time, sets
// each task's time of last change, and checks that nothing lies in the future.
func (g *gen) finalize() error {
	sort.SliceStable(g.notes, func(i, j int) bool {
		a, b := g.notes[i], g.notes[j]
		return a.at < b.at || a.at == b.at && a.seq < b.seq
	})
	for i, n := range g.notes {
		n.id = int64(i + 1)
	}
	sort.SliceStable(g.questions, func(i, j int) bool {
		a, b := g.questions[i], g.questions[j]
		return a.at < b.at || a.at == b.at && a.seq < b.seq
	})
	for i, q := range g.questions {
		q.id = int64(i + 1)
	}
	sort.SliceStable(g.events, func(i, j int) bool {
		a, b := g.events[i], g.events[j]
		return a.at < b.at || a.at == b.at && a.seq < b.seq
	})
	for _, t := range g.tasks[1:] {
		t.updated = t.created
	}
	for _, e := range g.events {
		if e.at < g.start || e.at > g.now {
			return fmt.Errorf("seed: a %s event falls outside the backlog's time (%d, with now %d); this is a fault in the generator", e.op, e.at, g.now)
		}
		// Every entry in a task's log but a lesson moves the task's time of last change.
		if e.task != nil && e.op != "lesson" && e.at > e.task.updated {
			e.task.updated = e.at
		}
	}
	for _, t := range g.tasks[1:] {
		if t.status == api.StatusActive && (t.claimExpires <= g.now || t.claimedAt > g.now) {
			return fmt.Errorf("seed: the claim on %s does not run past now; this is a fault in the generator", ref(t.id))
		}
		if !t.live() && (t.closed < t.created || t.closed > g.now) {
			return fmt.Errorf("seed: %s was closed outside its own lifetime; this is a fault in the generator", ref(t.id))
		}
	}
	return nil
}

// ---------------------------------------------------------------------------------------
// Writing
// ---------------------------------------------------------------------------------------

type preparer interface {
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
}

// inserter runs one INSERT many times. It prepares the statement when the transaction
// can: a hundred thousand rows would otherwise each be parsed.
type inserter struct {
	ctx   context.Context
	tx    store.Tx
	query string
	stmt  *sql.Stmt
}

func newInserter(ctx context.Context, tx store.Tx, query string) (*inserter, error) {
	in := &inserter{ctx: ctx, tx: tx, query: query}
	if p, ok := tx.(preparer); ok {
		stmt, err := p.PrepareContext(ctx, query)
		if err != nil {
			return nil, fmt.Errorf("seed: %w", err)
		}
		in.stmt = stmt
	}
	return in, nil
}

func (in *inserter) exec(args ...any) error {
	var err error
	if in.stmt != nil {
		_, err = in.stmt.ExecContext(in.ctx, args...)
	} else {
		_, err = in.tx.ExecContext(in.ctx, in.query, args...)
	}
	if err != nil {
		return fmt.Errorf("seed: %s: %w", in.query, err)
	}
	return nil
}

func (in *inserter) close() {
	if in.stmt != nil {
		in.stmt.Close()
	}
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullID(t *task) any {
	if t == nil {
		return nil
	}
	return t.id
}

func (g *gen) write(ctx context.Context, tx store.Tx) error {
	var have int
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM task) + (SELECT count(*) FROM event) + (SELECT count(*) FROM note)`).Scan(&have); err != nil {
		return err
	}
	if have != 0 {
		return api.Errorf(api.CodeConflict, "the store already holds a backlog").
			Hint("seed a project that has no store yet, or remove the store file first")
	}

	var open []*inserter
	defer func() {
		for _, in := range open {
			in.close()
		}
	}()
	prep := func(query string) (*inserter, error) {
		in, err := newInserter(ctx, tx, query)
		if err == nil {
			open = append(open, in)
		}
		return in, err
	}

	insTask, err := prep(`INSERT INTO task(id, title, why, status, priority, parent_id, dup_of, origin_kind, origin_actor,
		origin_for, origin_session, origin_task, claim_session, claim_actor, claimed_at, claim_ttl, claim_expires,
		outcome, evidence, closed_by, created_at, updated_at, closed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	insCriterion, err := prep(`INSERT INTO criterion(task_id, pos, text) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	insTag, err := prep(`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	insSearch, err := prep(`INSERT INTO task_search(rowid, title, why, tags) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	for _, t := range g.tasks[1:] {
		var claimSession, claimActor, claimedAt, claimTTL, claimExpires, closedAt any
		if t.status == api.StatusActive {
			claimSession, claimActor = t.holder.session, t.holder.actor
			claimedAt, claimTTL, claimExpires = t.claimedAt, t.claimTTL, t.claimExpires
		}
		if !t.live() {
			closedAt = t.closed
		}
		if err := insTask.exec(t.id, t.title, t.why, t.status, t.priority, nullID(t.parent), nullID(t.dupOf),
			t.origin.kind, t.origin.actor, nullable(t.forWhom), t.origin.session, nullID(t.while),
			claimSession, claimActor, claimedAt, claimTTL, claimExpires,
			nullable(t.outcome), nullable(t.evidence), nullable(t.closedBy), t.created, t.updated, closedAt); err != nil {
			return err
		}
		for i, text := range t.criteria {
			if err := insCriterion.exec(t.id, i+1, text); err != nil {
				return err
			}
		}
		for _, tags := range []struct {
			kind   string
			values []string
		}{{"label", t.labels}, {"path", t.paths}, {"keyword", t.keywords}, {"alias", t.aliases}} {
			for _, v := range tags.values {
				if err := insTag.exec(t.id, tags.kind, v); err != nil {
					return err
				}
			}
		}
		// The full-text row, as the core rewrites it: the tags in the order it reads
		// them back, by kind and then by value.
		if err := insSearch.exec(t.id, t.title, t.why,
			store.SearchTags(sorted(t.keywords), sorted(t.aliases), sorted(t.labels), sorted(t.paths))); err != nil {
			return err
		}
	}

	insLink, err := prep(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	insSuspect, err := prep(`INSERT INTO suspect(task_id, other_id, score, at) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	for _, t := range g.tasks[1:] {
		for _, dst := range t.blocks {
			if err := insLink.exec(t.id, dst.id, "blocks"); err != nil {
				return err
			}
		}
		for _, o := range append(append([]*task(nil), t.related...), t.relatedSince) {
			if o == nil {
				continue
			}
			// A related link has no direction and is stored once, lower id first.
			if err := insLink.exec(min(t.id, o.id), max(t.id, o.id), "related"); err != nil {
				return err
			}
		}
		for _, a := range t.similar {
			// The score is the ranker's business; any strong one will do.
			score := 0.6 + float64(mix(g.o.Seed, uint64(t.id), uint64(a.id))%35)/100
			if err := insSuspect.exec(t.id, a.id, score, t.created); err != nil {
				return err
			}
		}
	}

	insNote, err := prep(`INSERT INTO note(id, task_id, kind, body, lesson_kind, auto, actor, actor_kind, session, created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	insNoteTag, err := prep(`INSERT OR IGNORE INTO note_tag(note_id, kind, value) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	insLessonSearch, err := prep(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?,?,?)`)
	if err != nil {
		return err
	}
	for _, n := range g.notes {
		auto := 0
		if n.auto {
			auto = 1
		}
		if err := insNote.exec(n.id, nullID(n.task), n.kind, n.body, nullable(n.lessonKind), auto,
			n.by.actor, n.by.kind, n.by.session, n.at); err != nil {
			return err
		}
		if n.kind != api.NoteLesson {
			continue
		}
		for _, tags := range []struct {
			kind   string
			values []string
		}{{"keyword", n.keywords}, {"label", n.labels}, {"path", n.paths}} {
			for _, v := range tags.values {
				if err := insNoteTag.exec(n.id, tags.kind, v); err != nil {
					return err
				}
			}
		}
		// As the core writes it: each kind of tag in the order it is read back, by value.
		if err := insLessonSearch.exec(n.id, n.body, store.SearchTags(sorted(n.keywords), sorted(n.labels), sorted(n.paths))); err != nil {
			return err
		}
	}
	// A lesson points at the newer lesson that replaced it, so the pointers are set
	// once every lesson exists.
	setSuperseded, err := prep(`UPDATE note SET superseded_by = ? WHERE id = ?`)
	if err != nil {
		return err
	}
	for _, n := range g.notes {
		if n.supersededBy != nil {
			if err := setSuperseded.exec(n.supersededBy.id, n.id); err != nil {
				return err
			}
		}
	}

	insQuestion, err := prep(`INSERT INTO question(id, task_id, kind, text, status, answer, source, asked_actor, asked_kind,
		asked_session, asked_at, answered_actor, answered_for, answered_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	for _, q := range g.questions {
		text, actor, kind, session := q.text, systemActor(), api.KindAgent, ""
		if q.systemAsked {
			text = q.retryText()
		} else {
			actor, kind, session = q.askedBy.actor, q.askedBy.kind, q.askedBy.session
		}
		var answeredActor, answeredAt any
		if q.status != api.QuestionOpen {
			answeredActor, answeredAt = q.answeredBy.actor, q.answeredAt
		}
		if err := insQuestion.exec(q.id, nullID(q.task), q.kind, text, q.status, nullable(q.answer), q.source,
			actor, kind, session, q.at, answeredActor, nullable(q.answeredFor), answeredAt); err != nil {
			return err
		}
	}

	insEvent, err := prep(`INSERT INTO event(id, at, actor, actor_kind, session, op, task_id, question_id, note_id, summary, data)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	for i, e := range g.events {
		actor, kind, session := systemActor(), api.KindAgent, ""
		if e.system {
			session = e.session()
		} else {
			actor, kind, session = e.by.actor, e.by.kind, e.by.session
		}
		data := "{}"
		if e.data != nil {
			b, err := json.Marshal(e.data())
			if err != nil {
				return fmt.Errorf("seed: %w", err)
			}
			data = string(b)
		}
		var question, note any
		if e.question != nil {
			question = e.question.id
		}
		if e.note != nil {
			note = e.note.id
		}
		if err := insEvent.exec(i+1, e.at, actor, kind, session, e.op, nullID(e.task), question, note,
			line(e.summary(), 200), data); err != nil {
			return err
		}
	}
	return nil
}
