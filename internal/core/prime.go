package core

import (
	"github.com/ostrenkiy/bycatch/internal/api"
)

// The session briefing: what a session that has just started, with no memory, needs to
// know about the backlog. Its own claims with the note to resume from, what it gave up
// that nobody has taken since, the top of the queue, the questions that wait on a
// person, how much grooming there is to do, and the few lessons that bear on its
// claims. prime returns it on request; session_start returns the same after renewing
// and resuming the session's claims. The command line renders it as plain facts
// (DESIGN section 9, "The prime text"); everything that text carries is a field here.

const (
	// defaultPrimeTokens is the budget of a briefing when the caller sets none. It is
	// small on purpose: the text is injected into every session, wanted or not.
	defaultPrimeTokens = 600
	// defaultPrimeReady is how many rows of the queue a briefing lists.
	defaultPrimeReady = 5
	// primeQuestions and primeLessons are how many open questions and lessons it lists.
	primeQuestions = 3
	primeLessons   = 3
	// maxLessonClaims bounds how many claimed tasks the ranker is asked about. Subagents
	// share a session id, so a session can hold many; three lessons are shown in all.
	maxLessonClaims = 5
	// What the budget's cut order keeps (DESIGN section 5, prime).
	keepPrimeReady     = 3
	keepPrimeQuestions = 1
	primeTextLimit     = 120
)

// sourceResume is the session-start source on which a session takes its tasks back.
const sourceResume = "resume"

// prime returns the session briefing. It only reads: it names no task, so it renews no
// claim; the session-start hook does that.
func (c *opCtx) prime(a *api.PrimeArgs) (*api.PrimeResult, error) {
	if err := checkPrime(a); err != nil {
		return nil, err
	}
	return c.briefing(a.Limit, a.MaxTokens)
}

func checkPrime(a *api.PrimeArgs) error {
	switch {
	case a.Limit < 0:
		return usage("a limit cannot be negative").Hint("leave --limit out for the default of %d", defaultPrimeReady)
	case a.MaxTokens < 0:
		return usage("a token budget cannot be negative").Hint("leave --max-tokens out for the default of %d", defaultPrimeTokens)
	}
	return nil
}

// sessionStart is what the session-start hook runs (rule 2). A session that starts is
// alive, so every claim it holds is renewed. One that resumes takes back each task its
// own session end released, if nobody touched the task since and it is ready now; the
// release is then forgiven by rule 6. The result is the briefing, built after the
// writes, so it shows the claims as they now are.
func (c *opCtx) sessionStart(a *api.SessionStartArgs) (*api.PrimeResult, error) {
	switch {
	case a.Limit < 0:
		return nil, usage("a limit cannot be negative").Hint("send limit 0, or none, for the default of %d", defaultPrimeReady)
	case a.MaxTokens < 0:
		return nil, usage("a token budget cannot be negative").Hint("send max_tokens 0, or none, for the default of %d", defaultPrimeTokens)
	}
	if err := c.renewSession(); err != nil {
		return nil, err
	}
	// Any other source (startup, clear, compact, fork, or one a harness adds later)
	// takes nothing back: the hook must work with sources this build has never seen.
	var back []int64
	if a.Source == sourceResume {
		var err error
		if back, err = c.resume(); err != nil {
			return nil, err
		}
	}
	res, err := c.briefing(a.Limit, a.MaxTokens)
	if err != nil {
		return nil, err
	}
	for _, id := range back {
		res.Reclaimed = append(res.Reclaimed, ref(id))
	}
	return res, nil
}

// briefing builds the session briefing within a token budget. It passes over the open
// tasks once (c.queue): the queue counts, the top of the queue, the total and the
// grooming count all come from that pass.
func (c *opCtx) briefing(limit, maxTokens int) (*api.PrimeResult, error) {
	if limit == 0 {
		limit = defaultPrimeReady
	}
	if maxTokens == 0 {
		maxTokens = defaultPrimeTokens
	}
	res := &api.PrimeResult{
		Project: c.proj.name, Now: unix(c.now), Actor: c.meta,
		Claims: []api.PrimeClaim{}, Released: []api.TaskSummary{}, Ready: []api.TaskSummary{}, Questions: []api.Question{},
	}

	// The queue first: the summaries below then take their effective priorities from
	// its one evaluation of the urgency closure.
	q, err := c.queue()
	if err != nil {
		return nil, err
	}
	res.ReadyTotal, res.Queue = len(q.Ready), q.Counts
	if top := q.Ready[:min(len(q.Ready), limit)]; len(top) > 0 {
		if res.Ready, err = c.queueSummaries(top); err != nil {
			return nil, err
		}
	}

	// The session's claims, most recently claimed first, each with the newest handoff
	// or progress note an actor wrote: where to pick the task up.
	held, err := c.heldBy(c.meta.Session)
	if err != nil {
		return nil, err
	}
	rows, err := c.tasksByID(held)
	if err != nil {
		return nil, err
	}
	sums, err := c.summariesOf(held, rows)
	if err != nil {
		return nil, err
	}
	for i, id := range held {
		note, err := c.lastActorNote(id, api.NoteHandoff, api.NoteProgress)
		if err != nil {
			return nil, err
		}
		res.Claims = append(res.Claims, api.PrimeClaim{Task: sums[i], LastNote: note})
	}

	// What the session gave up and nobody has taken since.
	released, err := c.releasedBy(c.meta.Session)
	if err != nil {
		return nil, err
	}
	if len(released) > 0 {
		if res.Released, err = c.summaries(released); err != nil {
			return nil, err
		}
	}

	pend, err := c.needsPerson()
	if err != nil {
		return nil, err
	}
	res.QuestionsOpen = len(pend)
	res.Questions = asQuestions(pend)
	res.Questions = res.Questions[:min(len(res.Questions), primeQuestions)]

	fix, err := c.fixable()
	if err != nil {
		return nil, err
	}
	res.GroomFindings = fix.total()

	if res.Lessons, err = c.lessonsForClaims(held, rows); err != nil {
		return nil, err
	}

	fitPrime(res, maxTokens)
	return res, nil
}

// lessonsForClaims returns up to three lessons that match the tasks the session holds:
// the ranker's best for each claim before anyone's second best, so that one task with
// many lessons does not crowd out the others.
func (c *opCtx) lessonsForClaims(held []int64, rows map[int64]*taskRow) ([]api.Lesson, error) {
	var perClaim [][]api.Lesson
	for _, id := range held[:min(len(held), maxLessonClaims)] {
		d, err := c.draftOf(rows[id])
		if err != nil {
			return nil, err
		}
		ls, err := c.lessonsFor(d, primeLessons)
		if err != nil {
			return nil, err
		}
		perClaim = append(perClaim, ls)
	}
	var out []api.Lesson
	seen := map[string]bool{}
	for rank := 0; rank < primeLessons && len(out) < primeLessons; rank++ {
		for _, ls := range perClaim {
			if rank < len(ls) && !seen[ls[rank].ID] && len(out) < primeLessons {
				seen[ls[rank].ID] = true
				out = append(out, ls[rank])
			}
		}
	}
	return out, nil
}

// primeSize is the size of a briefing in bytes of text, counted as briefSize counts a
// brief: the sum over the text fields, of which the budget is a quarter.
func primeSize(p *api.PrimeResult) int {
	n := 0
	for _, cl := range p.Claims {
		n += len(cl.Task.Title)
		if cl.LastNote != nil {
			n += len(cl.LastNote.Body)
		}
	}
	for _, list := range [][]api.TaskSummary{p.Released, p.Ready} {
		for _, s := range list {
			n += len(s.Title) + len(s.Outcome)
		}
	}
	for _, q := range p.Questions {
		n += len(q.Text) + len(q.TaskTitle)
	}
	for _, l := range p.Lessons {
		n += len(l.Body)
	}
	return n
}

// fitPrime cuts a briefing down to its budget in the fixed order of DESIGN section 5
// and stops as soon as it fits: the lessons; the queue beyond three rows; the questions
// beyond the first; then the note bodies, to 300 characters, and the texts of the
// questions that are left, to 120. Claims and released tasks are never dropped, so a
// briefing that is still over budget after the last step is returned as it is. The
// totals beside the lists say what a shortened list left out.
func fitPrime(p *api.PrimeResult, maxTokens int) {
	over := func() bool {
		size := primeSize(p)
		// The first test keeps a budget too large to multiply by four from wrapping
		// round into a tiny one.
		return size/4 >= maxTokens && size > maxTokens*4
	}

	if over() && len(p.Lessons) > 0 {
		p.Omitted = &api.Omitted{Lessons: len(p.Lessons)}
		p.Lessons = nil
	}
	if over() && len(p.Ready) > keepPrimeReady {
		p.Ready = p.Ready[:keepPrimeReady]
	}
	if over() && len(p.Questions) > keepPrimeQuestions {
		p.Questions = p.Questions[:keepPrimeQuestions]
	}
	if over() {
		for i := range p.Claims {
			if n := p.Claims[i].LastNote; n != nil {
				if body, shortened := cutMarked(n.Body, noteBodyLimit); shortened {
					n.Body, n.Cut = body, true
				}
			}
		}
	}
	// The design also names the lesson texts here. A cut that gets this far dropped
	// the lessons in its first step, so there is none left to shorten.
	if over() {
		for i := range p.Questions {
			p.Questions[i].Text = cut(p.Questions[i].Text, primeTextLimit)
		}
	}
}
