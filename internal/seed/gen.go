package seed

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strconv"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// A seeded store is generated in memory first and written in one transaction
// afterwards: tasks, then for each task the history that led to its present state, as
// the events, notes and questions the operations would have logged. Ids of notes,
// questions and events are handed out once everything exists, in the order of time, so
// that the store reads like one that grew.

const (
	day        = int64(86400)
	backlogAge = 120 * day // the first task was filed this long before now
	defaultTTL = int64(8 * 3600)

	// Sessions. Twenty agent sessions are at work on any one day; a few more only
	// groom and file reports and never hold a task, so that what they write into a
	// task's log cannot be mistaken for a sign of life from its holder.
	workersPerDay  = 20
	groomersPerDay = 4
)

// who is someone acting on the store. An agent's identity is settled only when the
// time of its first step is known: sessions belong to days.
type who struct {
	actor, kind, session string
	groomer              bool
	resolved             bool
	// A session that takes a task next is a different one from the session that just
	// gave it up, unless the script says it is the same one coming back.
	avoid *who
	// A session that checks a goal should not have worked under it.
	avoidSet map[string]struct{}
}

type task struct {
	id                int64
	title, why        string
	thing, qualifier  string
	priority          int
	parent            *task
	children          []*task
	blockedBy, blocks []*task
	related, similar  []*task
	mergeInto         *task
	relateLater       *task // the plan: an update links it to the task it resembles
	relatedSince      *task // the link that update made
	origin            *who
	forWhom           string
	while             *task
	created           int64
	criteria          []string
	labels, paths     []string
	keywords, aliases []string
	goal              bool
	splitBy           *who
	plan              string // the status the plan aims for: open, done or canceled
	cancelGoal        bool

	status                      string
	dupOf                       *task
	holder                      *who
	claimedAt, claimTTL         int64
	claimExpires                int64
	outcome, evidence, closedBy string
	closed, updated             int64
	// sub holds the sessions that have a claim or done event on the task or on
	// anything under it: rule 5's test of who may check a goal independently.
	sub map[string]struct{}
	// extern marks a task into whose log another task's history wrote (the note a
	// merge leaves on the survivor).
	extern bool
}

func (t *task) live() bool { return t.status == api.StatusOpen || t.status == api.StatusActive }

type note struct {
	id, at       int64
	seq          int
	task         *task
	kind, body   string
	lessonKind   string
	supersededBy *note
	auto         bool
	by           *who
	keywords     []string
	labels       []string
	paths        []string
}

type question struct {
	id, at             int64
	seq                int
	task               *task
	kind, text, source string
	status, answer     string
	askedBy            *who
	answeredBy         *who
	answeredFor        string
	answeredAt         int64
	// The retry cap's problem is asked by the tool, and its text quotes the bounce
	// that tripped it, which is known in full only once sessions have their names.
	systemAsked bool
	retryText   func() string
}

type event struct {
	at       int64
	seq      int
	by       *who
	system   bool // raised by the tool itself: expiry and the retry cap
	session  func() string
	op       string
	task     *task
	question *question
	note     *note
	summary  func() string
	data     func() any
}

type gen struct {
	o     Options
	r     *rand.Rand
	now   int64
	start int64

	tasks     []*task // by id; tasks[0] is unused
	notes     []*note
	questions []*question
	events    []*event
	seq       int
	persons   []*who
}

func (g *gen) nextSeq() int { g.seq++; return g.seq }

func (g *gen) chance(percent float64) bool { return g.r.Float64()*100 < percent }

func (g *gen) pick(list []string) string { return list[g.r.IntN(len(list))] }

// between returns a random integer in [lo, hi].
func (g *gen) between(lo, hi int64) int64 {
	if hi <= lo {
		return lo
	}
	return lo + g.r.Int64N(hi-lo+1)
}

// mix is a small deterministic hash: session ids must depend on the seed, the day and
// the slot alone, not on how many random numbers were drawn before.
func mix(vals ...uint64) uint64 {
	x := uint64(0x9e3779b97f4a7c15)
	for _, v := range vals {
		x ^= v + 0x9e3779b97f4a7c15 + (x << 6) + (x >> 2)
		x ^= x >> 30
		x *= 0xbf58476d1ce4e5b9
		x ^= x >> 27
		x *= 0x94d049bb133111eb
		x ^= x >> 31
	}
	return x
}

// sessionOf names the session in a slot of a day. Days are counted back from now, so
// the last twenty-four hours are one day and the sessions at work now are its twenty.
func (g *gen) sessionOf(dayIndex int64, slot int) (actor, session string) {
	a, b := mix(g.o.Seed, uint64(dayIndex), uint64(slot), 1), mix(g.o.Seed, uint64(dayIndex), uint64(slot), 2)
	// Harness session ids are UUIDs.
	session = fmt.Sprintf("%08x-%04x-4%03x-%04x-%012x", a>>32, (a>>16)&0xffff, a&0xfff, 0x8000|(b>>48)&0x3fff, b&0xffffffffffff)
	actor = "claude-code"
	if mix(g.o.Seed, uint64(dayIndex), uint64(slot), 3)%10 < 3 {
		actor = "codex"
	}
	return actor, session
}

// agent returns an agent whose session is settled later, at its first step.
func (g *gen) agent() *who { return &who{kind: api.KindAgent} }

// groomer returns an agent of the kind that never holds a task.
func (g *gen) groomer() *who { return &who{kind: api.KindAgent, groomer: true} }

func (g *gen) person() *who { return g.persons[g.r.IntN(len(g.persons))] }

// resolve settles an agent's session for a step at time t.
func (g *gen) resolve(w *who, t int64) {
	if w.resolved {
		return
	}
	w.resolved = true
	d := (g.now - t) / day
	base, n := 0, workersPerDay
	if w.groomer {
		base, n = workersPerDay, groomersPerDay
	}
	// A few draws find a session that is neither the one to avoid nor one of a set;
	// when none does, the last draw stands and the caller records the truth.
	for try := 0; try < 8; try++ {
		w.actor, w.session = g.sessionOf(d, base+g.r.IntN(n))
		if w.avoid != nil && w.avoid.session == w.session {
			continue
		}
		if _, in := w.avoidSet[w.session]; in {
			continue
		}
		return
	}
	if w.avoid != nil && w.avoid.session == w.session {
		// Never the same session by accident: take the neighbouring slot.
		for slot := 0; slot < n; slot++ {
			if w.actor, w.session = g.sessionOf(d, base+slot); w.session != w.avoid.session {
				return
			}
		}
	}
}

// agentAt returns an agent already settled for time t.
func (g *gen) agentAt(t int64) *who {
	w := g.agent()
	g.resolve(w, t)
	return w
}

// ---------------------------------------------------------------------------------------
// One task's history
// ---------------------------------------------------------------------------------------

// pending is one step of a history whose time is not settled yet.
type pending struct {
	min   int64 // seconds that must pass since the step before
	rigid bool  // the step follows the one before as soon as it can
	ats   []*int64
	whos  []*who
	then  []func(at int64)
}

type bounce struct {
	op       string
	holder   *who
	settled  bool // a claim came after it: forgiven or not, for good
	forgiven bool
	text     func() string
}

// hist builds the history of one task step by step, keeping the state the core would
// keep: who holds the task, and how often it has bounced since the retry cap last let
// it go. It writes the events the operations would have written, with their notes and
// questions. Steps are laid out in time afterwards, inside the window they belong to.
type hist struct {
	g *gen
	t *task

	lo, hi int64
	steps  []*pending

	status   string
	holder   *who
	prev     *who
	ttl      int64
	claimAt  int64
	lastSign int64
	check    *string // the kind of completion check the present claim is, if any
	bounces  []*bounce
	capQ     *question
	lastNote *note // the newest handoff note of the present claim's end, for the cap's text
	outcome  string
	evidence string
	closedBy *who
	closedAt int64
	criteria int
}

func (g *gen) newHist(t *task) *hist {
	return &hist{g: g, t: t, status: api.StatusOpen, criteria: len(t.criteria)}
}

// begin opens a window: the steps that follow happen after lo and no later than hi.
func (h *hist) begin(lo, hi int64) {
	h.lo, h.hi, h.steps = lo, max(hi, lo), nil
}

// room is how many seconds of the window are not yet spoken for.
func (h *hist) room() int64 {
	need := int64(0)
	for _, s := range h.steps {
		need += s.min
	}
	return h.hi - h.lo - need
}

func (h *hist) step(min int64) *pending {
	p := &pending{min: max(min, 1)}
	h.steps = append(h.steps, p)
	return p
}

func (h *hist) cur() *pending { return h.steps[len(h.steps)-1] }

// use notes that an actor acts in the current step, so that an agent's session is
// settled by the time of its first step.
func (h *hist) use(w *who) *who {
	if w != nil && !w.resolved {
		h.cur().whos = append(h.cur().whos, w)
	}
	return w
}

// end lays the window's steps out in time and settles what depended on it. With tight
// the last step falls on the window's end; otherwise some time is left after it.
func (h *hist) end(tight bool) {
	g := h.g
	k := len(h.steps)
	if k == 0 {
		return
	}
	need := int64(0)
	weights := make([]float64, k+1)
	total := 0.0
	for i, s := range h.steps {
		need += s.min
		if !s.rigid {
			weights[i] = g.r.ExpFloat64() + 0.05
			total += weights[i]
		}
	}
	if !tight {
		weights[k] = g.r.ExpFloat64() + 0.05
		total += weights[k]
	}
	slack := max(h.hi-h.lo-need, 0)
	t, used := h.lo, int64(0)
	times := make([]int64, k)
	last := -1 // the last step that may take up slack
	for i, s := range h.steps {
		share := int64(0)
		if total > 0 {
			share = int64(float64(slack) * weights[i] / total)
		}
		t += s.min + share
		used += share
		times[i] = t
		if !s.rigid {
			last = i
		}
	}
	if tight && last >= 0 {
		// What rounding left over goes before the last flexible step, so that the
		// window's final step lands exactly on its end.
		for i := last; i < k; i++ {
			times[i] += slack - used
		}
	}
	for i, s := range h.steps {
		for _, w := range s.whos {
			g.resolve(w, times[i])
		}
		for _, at := range s.ats {
			*at = times[i]
		}
		for _, fn := range s.then {
			fn(times[i])
		}
	}
	h.lo, h.steps = times[k-1], nil
}

// event logs one entry in the current step.
func (h *hist) event(by *who, op string, summary func() string, data func() any) *event {
	e := &event{seq: h.g.nextSeq(), by: h.use(by), op: op, task: h.t, summary: summary, data: data}
	h.cur().ats = append(h.cur().ats, &e.at)
	h.g.events = append(h.g.events, e)
	return e
}

// toolEvent logs an entry the tool raises by itself. session is the session the event
// concerns: the former holder for an expiry, none for the retry cap.
func (h *hist) toolEvent(op string, session func() string, summary func() string, data func() any) *event {
	e := h.event(nil, op, summary, data)
	e.system, e.session = true, session
	return e
}

func (h *hist) newNote(by *who, kind, body string, auto bool) *note {
	n := &note{seq: h.g.nextSeq(), task: h.t, kind: kind, body: body, auto: auto, by: h.use(by)}
	h.cur().ats = append(h.cur().ats, &n.at)
	h.g.notes = append(h.g.notes, n)
	return n
}

// writeNote stores a note with the log entry the core's note writer gives it.
func (h *hist) writeNote(by *who, kind, body string, auto bool) *note {
	n := h.newNote(by, kind, body, auto)
	e := h.event(by, "note", func() string {
		if auto {
			return fmt.Sprintf("automatic %s note: %s", kind, line(body, 80))
		}
		return fmt.Sprintf("%s note by %s", kind, short(by.session))
	}, func() any { return noteData{Kind: kind, Auto: auto} })
	e.note = n
	return n
}

// sign records a sign of life from the holder: any step of the holder that names the
// task renews its claim.
func (h *hist) sign() {
	h.cur().then = append(h.cur().then, func(at int64) { h.lastSign = at })
}

type claimOpt struct {
	next    bool
	resumed bool
	ttl     int64
	// checks: the task is a goal, and under holds the sessions that worked under it.
	checks bool
	under  map[string]struct{}
}

// claim takes the task for a session. A bounce that was waiting for its next claim is
// settled: forgiven when the session that gave the task up is the one coming back.
func (h *hist) claim(by *who, min int64, opt claimOpt) {
	h.step(min)
	for _, b := range h.bounces {
		if !b.settled && (b.op == "release" || b.op == "expire") {
			b.settled, b.forgiven = true, b.holder == by
		}
	}
	ttl := opt.ttl
	if ttl == 0 {
		ttl = defaultTTL
	}
	check := new(string)
	if opt.checks {
		under := opt.under
		h.cur().then = append(h.cur().then, func(int64) {
			*check = api.CheckIndependent
			if _, worked := under[by.session]; worked {
				*check = api.CheckSelf
			}
		})
	}
	h.holder, h.ttl, h.check, h.status = by, ttl, check, api.StatusActive
	h.cur().then = append(h.cur().then, func(at int64) { h.claimAt = at })
	h.sign()
	h.worked(by)
	h.event(by, "claim", func() string {
		if opt.resumed {
			return fmt.Sprintf("claimed again by %s on resume", short(by.session))
		}
		s := "claimed by " + short(by.session)
		switch *check {
		case api.CheckIndependent:
			s += " for its completion check"
		case api.CheckSelf:
			s += " for its completion check, as a self-check"
		}
		return s
	}, func() any { return claimData{TTL: ttl, Check: *check, Next: opt.next, Resumed: opt.resumed} })
}

// worked records, once the session is known, that it has a claim or done event here.
func (h *hist) worked(by *who) {
	t := h.t
	h.cur().then = append(h.cur().then, func(int64) {
		if t.sub == nil {
			t.sub = map[string]struct{}{}
		}
		t.sub[by.session] = struct{}{}
	})
}

// progress is a note by the holder.
func (h *hist) progress(kind, body string, min int64) *note {
	h.step(min)
	h.sign()
	return h.writeNote(h.holder, kind, body, false)
}

// comment is a note by someone who does not hold the task.
func (h *hist) comment(by *who, kind, body string, min int64) *note {
	h.step(min)
	return h.writeNote(by, kind, body, false)
}

// ended is a claim that has just ended. What it points at is settled once the steps
// have their times and the sessions their names, so it is read when the log is written.
type ended struct {
	holder    *who
	ttl       int64
	check     *string
	claimedAt *int64
}

// unclaim ends the present claim in the builder's own state.
func (h *hist) unclaim() ended {
	e := ended{holder: h.holder, ttl: h.ttl, check: h.check, claimedAt: new(int64)}
	h.prev, h.holder, h.check, h.status = h.holder, nil, nil, api.StatusOpen
	// Steps settle in order, so when this one does, claimAt still holds the time of
	// the claim that ends here and not of one that follows.
	h.cur().then = append(h.cur().then, func(int64) { *e.claimedAt = h.claimAt })
	return e
}

// bounced counts a bounce and, at the third unforgiven one, raises the retry cap's
// problem in the same step, as the core does in the same transaction.
func (h *hist) bounced(op string, holder *who, text func() string) {
	h.bounces = append(h.bounces, &bounce{op: op, holder: holder, text: text})
	var counted []*bounce
	for _, b := range h.bounces {
		if !b.forgiven {
			counted = append(counted, b)
		}
	}
	if len(counted) < 3 || h.capQ != nil {
		return
	}
	d := retryCapData{Count: len(counted)}
	for _, b := range counted {
		switch b.op {
		case "release":
			d.Released++
		case "expire":
			d.Expired++
		case "reopen":
			d.Reopened++
		}
	}
	t := h.t
	q := &question{seq: h.g.nextSeq(), task: t, kind: api.QuestionKindProblem, source: api.QuestionSourceRetryCap,
		status: api.QuestionOpen, systemAsked: true}
	q.retryText = func() string {
		return fmt.Sprintf("%s bounced %d times (%s). Last: %s. Rewrite it, split it, cancel it, or say how to proceed.",
			ref(t.id), d.Count, d.breakdown(), quoted(text(), 160))
	}
	h.cur().ats = append(h.cur().ats, &q.at)
	h.g.questions = append(h.g.questions, q)
	h.capQ = q
	e := h.toolEvent("retry_cap", func() string { return "" }, func() string {
		return fmt.Sprintf("held after %d bounces (%s); %s asks a person how to proceed", d.Count, d.breakdown(), qref(q.id))
	}, func() any { return d })
	e.question = q
}

// unforgiven counts the bounces that count toward the retry cap right now.
func (h *hist) unforgiven() int {
	n := 0
	for _, b := range h.bounces {
		if !b.forgiven {
			n++
		}
	}
	return n
}

// handoff: the holder writes a handoff note and gives the task back.
func (h *hist) handoff(body string, min int64) {
	h.step(min)
	by := h.holder
	n := h.writeNote(by, api.NoteHandoff, body, false)
	c := h.unclaim()
	e := h.event(by, "release", func() string {
		return fmt.Sprintf("released by %s with a handoff", short(by.session))
	}, func() any {
		return releaseData{Reason: "handoff", Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Check: *c.check, Note: n.id}
	})
	e.note = n
	h.bounced("release", c.holder, func() string { return body })
}

// release: the holder gives the task back without a note.
func (h *hist) release(min int64) {
	h.step(min)
	by := h.holder
	c := h.unclaim()
	summary := func() string { return fmt.Sprintf("released by %s without a note", short(by.session)) }
	h.event(by, "release", summary, func() any {
		return releaseData{Reason: "released", Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Check: *c.check}
	})
	h.bounced("release", c.holder, summary)
}

// sessionEnd: the holder's session ends while it holds the task. No handoff was
// written during the claim, so the tool leaves its own note.
func (h *hist) sessionEnd(min int64) {
	h.step(min)
	by := h.holder
	const body = "ended without handoff"
	n := h.writeNote(by, api.NoteHandoff, body, true)
	c := h.unclaim()
	hook := h.g.pick(hookReasons)
	e := h.event(by, "release", func() string {
		return fmt.Sprintf("released at session end by %s, without a handoff", short(by.session))
	}, func() any {
		reason := hook
		if by.actor == "codex" {
			reason = "other" // the only reason that harness gives
		}
		return releaseData{Reason: "session_end", Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Check: *c.check, Note: n.id, Hook: reason}
	})
	e.note = n
	h.bounced("release", c.holder, func() string { return body })
}

// expire: the holder went silent and the sweep released the claim. The step follows the
// holder's last sign of life by the claim's whole TTL, and the sweep is prompt: on a
// store in use the next operation of anyone comes within minutes.
func (h *hist) expire() {
	p := h.step(h.ttl + 1 + h.g.between(0, 240))
	p.rigid = true
	c := h.unclaim()
	summary := func() string {
		return fmt.Sprintf("claim by %s expired after %s without a write", short(c.holder.session), span(c.ttl))
	}
	h.toolEvent("expire", func() string { return c.holder.session }, summary, func() any {
		return releaseData{Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Check: *c.check, Claimed: *c.claimedAt}
	})
	h.bounced("expire", c.holder, summary)
}

// done closes the task. by is the holder, or anyone when nobody holds it (a direct
// close).
func (h *hist) done(by *who, outcome, evidence string, min int64) {
	h.step(min)
	direct := h.holder == nil
	ch := h.check
	if !direct {
		h.sign()
	}
	h.worked(by)
	h.holder, h.check, h.status = nil, nil, api.StatusDone
	h.outcome, h.evidence, h.closedBy = outcome, evidence, by
	h.cur().then = append(h.cur().then, func(at int64) { h.closedAt = at })
	check := func() string {
		if ch == nil {
			return ""
		}
		return *ch
	}
	h.event(by, "done", func() string {
		s := fmt.Sprintf("closed by %s: %s", short(by.session), outcome)
		if direct {
			s = fmt.Sprintf("closed directly by %s, without a claim: %s", short(by.session), outcome)
		}
		switch check() {
		case api.CheckIndependent:
			s += " (completion check)"
		case api.CheckSelf:
			s += " (completion check, as a self-check)"
		}
		return s
	}, func() any { return doneData{Outcome: outcome, Evidence: evidence, Direct: direct, Check: check()} })
}

// reopen sends a done task back with the failure, which becomes a problem note.
func (h *hist) reopen(by *who, because string, min int64) {
	h.step(min)
	n := h.newNote(by, api.NoteProblem, because, false)
	outcome, evidence, closedBy := h.outcome, h.evidence, h.closedBy
	closedAt := new(int64)
	was := &h.closedAt
	h.cur().then = append(h.cur().then, func(int64) { *closedAt = *was })
	h.status, h.outcome, h.evidence, h.closedBy = api.StatusOpen, "", "", nil
	e := h.event(by, "reopen", func() string {
		return fmt.Sprintf("reopened by %s: %s", short(by.session), because)
	}, func() any {
		return reopenData{Because: because, Outcome: outcome, Evidence: evidence, ClosedBy: closedBy.session, ClosedAt: *closedAt, Note: n.id}
	})
	e.note = n
	h.bounced("reopen", nil, func() string { return because })
}

// ask raises a question on the task. When the asker holds the task, the claim is parked:
// given back without a bounce.
func (h *hist) ask(by *who, kind, text string, min int64) *question {
	h.step(min)
	q := &question{seq: h.g.nextSeq(), task: h.t, kind: kind, text: text, source: api.QuestionSourceAsked,
		status: api.QuestionOpen, askedBy: h.use(by)}
	h.cur().ats = append(h.cur().ats, &q.at)
	h.g.questions = append(h.g.questions, q)
	parked := h.holder == by && by != nil
	e := h.event(by, "ask", func() string {
		return fmt.Sprintf("%s asked by %s: %s", qref(q.id), short(by.session), line(text, 100))
	}, func() any { return askData{Kind: kind, Parked: parked} })
	e.question = q
	if parked {
		c := h.unclaim()
		p := h.event(by, "park", func() string {
			return fmt.Sprintf("parked by %s on %s", short(by.session), qref(q.id))
		}, func() any {
			return releaseData{Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Question: q.id}
		})
		p.question = q
	}
	return q
}

// answer resolves a question: a person answers, or an agent passes a person's answer on.
func (h *hist) answer(q *question, by *who, forWhom, text string, min int64) {
	h.step(min)
	q.status, q.answer, q.answeredBy, q.answeredFor = api.QuestionAnswered, text, h.use(by), forWhom
	h.cur().ats = append(h.cur().ats, &q.answeredAt)
	e := h.event(by, "answer", func() string {
		s := fmt.Sprintf("%s answered by %s", qref(q.id), by.actor)
		if forWhom != "" {
			s += " for " + forWhom
		}
		return s
	}, func() any { return answerData{For: forWhom, Source: q.source} })
	e.question = q
	if q == h.capQ {
		// The count starts over after the answer to the retry cap's problem.
		h.capQ, h.bounces = nil, nil
	}
}

// cancel cancels the task; into, when set, is the task it is merged into.
func (h *hist) cancel(by *who, reason, forWhom string, into *task, min int64) {
	h.step(min)
	t := h.t
	status := h.status
	holder := ""
	if h.holder != nil {
		hw := h.holder
		h.cur().then = append(h.cur().then, func(int64) { holder = hw.session })
	}
	h.holder, h.check, h.status, h.closedBy = nil, nil, api.StatusCanceled, by
	h.cur().then = append(h.cur().then, func(at int64) { h.closedAt = at })
	if into == nil {
		h.event(by, "cancel", func() string {
			s := fmt.Sprintf("canceled by %s: %s", short(by.session), reason)
			if forWhom != "" {
				s += ", for " + forWhom
			}
			return s
		}, func() any { return cancelData{Reason: reason, For: forWhom, Status: status, Holder: holder} })
		return
	}
	// A merge: the survivor gains the title as an alias and a note that says so. Both
	// land in the survivor's own log, at this step's time.
	alias := ""
	if !contains(into.aliases, t.title) && into.title != t.title {
		into.aliases = append(into.aliases, t.title)
		alias = t.title
	}
	into.extern = true
	body := fmt.Sprintf("merged %s: %s", ref(t.id), t.title)
	if t.why != "" {
		body += " — " + t.why
	}
	n := &note{seq: h.g.nextSeq(), task: into, kind: api.NoteProgress, body: body, auto: true, by: by}
	h.cur().ats = append(h.cur().ats, &n.at)
	h.g.notes = append(h.g.notes, n)
	ne := h.event(by, "note", func() string {
		return fmt.Sprintf("automatic %s note: %s", api.NoteProgress, line(body, 80))
	}, func() any { return noteData{Kind: api.NoteProgress, Auto: true} })
	ne.task, ne.note = into, n
	if reason == "" {
		reason = "duplicate of " + ref(into.id)
	}
	e := h.event(by, "merge", func() string {
		s := fmt.Sprintf("merged into %s by %s", ref(into.id), short(by.session))
		if forWhom != "" {
			s += ", for " + forWhom
		}
		return s
	}, func() any {
		return cancelData{Reason: reason, For: forWhom, Status: status, Holder: holder, Into: into.id, Alias: alias, Note: n.id}
	})
	e.note = n
	t.dupOf = into
}

// update logs a change of fields. changed names what changed; the rest of the data is
// the caller's.
func (h *hist) update(by *who, d updateData, min int64) {
	h.step(min)
	if h.holder == by {
		h.sign()
	}
	h.event(by, "update", func() string {
		s := "updated by " + short(by.session) + ": "
		for i, c := range d.Changed {
			if i > 0 {
				s += ", "
			}
			s += c
		}
		return s
	}, func() any { return d })
}

// addDup folds someone's report of the same work into the task: a note with the
// report, and its title as an alias so that the next paraphrase still finds the task.
func (h *hist) addDup(by *who, title, why string, min int64) {
	h.step(min)
	t := h.t
	body := "reported again as " + quoted(title, 200)
	if why != "" {
		body += ": " + why
	}
	n := h.newNote(by, api.NoteProgress, body, false)
	alias := false
	if title != t.title && !contains(t.aliases, title) {
		t.aliases = append(t.aliases, title)
		alias = true
	}
	e := h.event(by, "add_dup", func() string {
		return fmt.Sprintf("report %s added by %s", quoted(title, 80), short(by.session))
	}, func() any { return addDupData{Title: title, Why: why, Alias: alias} })
	e.note = n
}

// lesson: the holder writes down something worth keeping; with one task held, the
// lesson attaches to it.
func (h *hist) lesson(kind, body string, keywords, labels, paths []string, min int64) *note {
	h.step(min)
	h.sign()
	by := h.holder
	n := h.newNote(by, api.NoteLesson, body, false)
	n.lessonKind, n.keywords, n.labels, n.paths = kind, keywords, labels, paths
	e := h.event(by, "lesson", func() string {
		return fmt.Sprintf("lesson %s (%s) by %s", lref(n.id), kind, short(by.session))
	}, func() any { return lessonData{Lesson: n.id, Kind: kind} })
	e.note = n
	return n
}

// finish copies the builder's final state onto the task.
func (h *hist) finish() {
	t := h.t
	t.status = h.status
	switch h.status {
	case api.StatusActive:
		t.holder, t.claimedAt, t.claimTTL, t.claimExpires = h.holder, h.claimAt, h.ttl, h.lastSign+h.ttl
	case api.StatusDone:
		t.outcome, t.evidence, t.closedBy, t.closed = h.outcome, h.evidence, h.closedBy.session, h.closedAt
	case api.StatusCanceled:
		t.closedBy, t.closed = h.closedBy.session, h.closedAt
	}
}

// ---------------------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------------------

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func sorted(list []string) []string {
	out := append([]string(nil), list...)
	sort.Strings(out)
	return out
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// systemActor is the actor of the events the tool raises itself.
func systemActor() string { return brand.SystemActor() }
