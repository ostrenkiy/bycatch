package seed

import (
	"fmt"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// The histories. Each task gets the log the operations would have written on its way to
// its present state: filed; perhaps commented on, updated, reported again; taken by a
// session and given back by handoff, release, session end or expiry, perhaps more than
// once; parked on a question; closed, reopened, canceled, merged. The builder in gen.go
// keeps the rules (bounces, forgiveness, the retry cap, completion checks); the scripts
// here only choose what happens.

const (
	// activeShare is the chance that a task which could be claimed right now is: a few
	// percent of the live tasks end up held, by the sessions of the last day.
	activeShare = 3.6
	// finalNeed is the room a history keeps for the steps that must come last.
	finalNeed = 400
)

var cancelReasons = []string{"no longer needed", "superseded by other work", "cannot reproduce it", "out of scope for now",
	"the feature was dropped", "fixed elsewhere"}

func (g *gen) gap() int64 { return g.between(20, 110) }

func (g *gen) progressText() string {
	return upperFirst(g.pick(actions)) + "; next: " + g.pick(nexts) + "."
}

func (g *gen) handoffText() string {
	return "Stopped after I " + g.pick(actions) + ". Next: " + g.pick(nexts) + ". Watch out: " + g.pick(cautions) + "."
}

func (g *gen) decisionText() string {
	return "Decided to " + g.pick(nexts) + ", because " + g.pick(cautions) + "."
}

func (g *gen) commentText(t *task) string {
	return "For the " + t.thing + ": " + g.pick(nexts) + " before anything else."
}

func (g *gen) outcomeText(t *task) string { return upperFirst(t.thing) + " works " + t.qualifier }

func (g *gen) evidenceText() string {
	return fmt.Sprintf("go test ./internal/%s/... passes; %s", g.pick(areas), g.pick(actions))
}

func (g *gen) questionText(t *task, kind string) string {
	switch kind {
	case api.QuestionKindApproval:
		return "OK to drop the " + t.thing + " " + t.qualifier + "?"
	case api.QuestionKindProblem:
		return "No credentials to test the " + t.thing + " " + t.qualifier + "."
	}
	return "Should the " + t.thing + " keep its present behaviour " + t.qualifier + "?"
}

func (g *gen) questionKind() string {
	switch x := g.r.IntN(10); {
	case x < 7:
		return api.QuestionKindQuestion
	case x < 9:
		return api.QuestionKindProblem
	}
	return api.QuestionKindApproval
}

func (g *gen) answerText() string {
	if g.chance(50) {
		return "Yes; " + g.pick(nexts) + "."
	}
	return "No. " + upperFirst(g.pick(nexts)) + " instead."
}

func ids(tasks []*task) []int64 {
	var out []int64
	for _, t := range tasks {
		out = append(out, t.id)
	}
	return out
}

// lifetime draws how long something took within the room there is: mostly hours,
// sometimes weeks, never less than ten minutes.
func (g *gen) lifetime(room int64) int64 {
	u := g.r.Float64()
	return min(max(int64(u*u*u*float64(min(room, 40*day))), 600), room)
}

// history writes everything that happened to a task after its plan was made. Tasks are
// done newest first: a task's blockers and children are newer than it is, so their fate
// is known when its own is written.
func (g *gen) history(t *task) {
	h := g.newHist(t)
	g.filed(h)

	// A task is not worked on while a blocker or a child of it is live, so its own work
	// begins when the last of them closed.
	lo := t.created
	liveBlocker, liveChild := false, false
	for _, b := range t.blockedBy {
		if b.live() {
			liveBlocker = true
		} else {
			lo = max(lo, b.closed)
		}
	}
	for _, c := range t.children {
		if c.live() {
			liveChild = true
		} else {
			lo = max(lo, c.closed)
		}
	}
	plan := t.plan
	// What cannot have been finished stays live: a task with a live blocker or a live
	// child, and one for which no time was left.
	if plan == api.StatusDone && (liveBlocker || liveChild) {
		plan = api.StatusOpen
	}
	if t.goal {
		g.goalHistory(h, lo, plan, liveChild, liveBlocker)
	} else {
		if plan != api.StatusOpen && g.now-1-lo < 900 {
			plan = api.StatusOpen
		}
		switch plan {
		case api.StatusDone:
			g.doneHistory(h, lo)
		case api.StatusCanceled:
			g.canceledHistory(h, lo, liveBlocker)
		default:
			g.openHistory(h, lo, liveBlocker)
		}
	}
	h.finish()
}

// filed logs the add event, at the moment the task was created.
func (g *gen) filed(h *hist) {
	t := h.t
	by := t.origin
	h.begin(t.created-1, t.created)
	h.step(1)
	h.event(by, "add", func() string {
		s := "filed by " + short(by.session)
		if t.forWhom != "" {
			s += " for " + t.forWhom
		}
		if t.while != nil {
			s += " while working on " + ref(t.while.id)
		}
		return s
	}, func() any {
		d := addData{For: t.forWhom, Blocks: ids(t.blocks), Related: ids(t.related), Similar: ids(t.similar)}
		if t.parent != nil {
			d.Parent = t.parent.id
		}
		if t.while != nil {
			d.While = t.while.id
		}
		return d
	})
	h.end(true)
}

// preamble is what happens to a task before anyone takes it: a done-when for one filed
// without, a comment, a change of priority or labels, a second report of the same thing,
// a link to the task it was found to resemble.
func (g *gen) preamble(h *hist, wantCriteria float64) {
	t := h.t
	bystander := func() *who {
		if g.chance(50) {
			return g.person()
		}
		return g.groomer()
	}
	fits := func() bool { return h.room() >= finalNeed+300 }
	if len(t.criteria) == 0 && g.chance(wantCriteria) && fits() {
		text := fmt.Sprintf("the %s works %s", t.thing, t.qualifier)
		t.criteria = append(t.criteria, text)
		h.update(bystander(), updateData{
			Changed: []string{"done-when"}, Added: map[string][]string{"done-when": {"1: " + text}}, CriteriaAdded: []int{1},
		}, g.gap())
	}
	if g.chance(18) && fits() {
		kind := api.NoteProgress
		if g.chance(30) {
			kind = api.NoteDecision
		}
		h.comment(bystander(), kind, g.commentText(t), g.gap())
	}
	if g.chance(14) && fits() {
		// The priority it has now is the one it was changed to.
		was := (t.priority + 1 + g.r.IntN(3)) % 4
		h.update(bystander(), updateData{Changed: []string{"priority"}, Was: map[string]any{"priority": was}}, g.gap())
	}
	if g.chance(14) && fits() {
		if label := g.pick(kinds); !contains(t.labels, label) {
			t.labels = append(t.labels, label)
			h.update(bystander(), updateData{Changed: []string{"labels"}, Added: map[string][]string{"labels": {label}}}, g.gap())
		}
	}
	if g.chance(1.5) && fits() {
		why := ""
		if g.chance(50) {
			why = "Seen again " + t.qualifier + "."
		}
		h.addDup(g.groomer(), upperFirst(t.thing)+" "+g.pick(problems)+" "+t.qualifier, why, g.gap())
	}
	if a := t.relateLater; a != nil && fits() {
		t.relatedSince = a
		h.update(g.groomer(), updateData{Changed: []string{"related"}, Added: map[string][]string{"related": {ref(a.id)}}}, g.gap())
	}
}

// work is what a session does while it holds a task: notes, now and then a lesson.
func (g *gen) work(h *hist, notes int, each float64) {
	t := h.t
	for i := 0; i < notes; i++ {
		if !g.chance(each) || h.room() < finalNeed+200 {
			continue
		}
		switch x := g.r.IntN(100); {
		case x < 3:
			kind := []string{api.LessonGotcha, api.LessonGotcha, api.LessonHowTo, api.LessonDecision}[g.r.IntN(4)]
			h.lesson(kind, g.lessonText(t, kind), g.lessonKeywords(t), append([]string(nil), t.labels...), append([]string(nil), t.paths...), g.gap())
		case x < 13:
			h.progress(api.NoteDecision, g.decisionText(), g.gap())
		default:
			h.progress(api.NoteProgress, g.progressText(), g.gap())
		}
	}
}

func (g *gen) lessonText(t *task, kind string) string {
	switch kind {
	case api.LessonHowTo:
		return "To check the " + t.thing + " " + t.qualifier + ": " + g.pick(nexts) + ", then " + g.pick(nexts) + "."
	case api.LessonDecision:
		return "For the " + t.thing + " we " + g.pick(nexts) + "; " + g.pick(cautions) + "."
	}
	return upperFirst(g.pick(cautions)) + ", which bites the " + t.thing + " " + t.qualifier + "."
}

func (g *gen) lessonKeywords(t *task) []string {
	out := []string{strings.Fields(t.thing)[0]}
	if w := strings.Fields(g.pick(things))[0]; w != out[0] && g.chance(50) {
		out = append(out, w)
	}
	return out
}

// failEnding picks how an attempt that did not finish the task ended.
func (g *gen) failEnding(t *task) string {
	switch x := g.r.IntN(100); {
	case x < 45:
		return "handoff"
	case x < 65:
		// The session ended and came back. Coming back needs the release to be the last
		// word in the task's log; a task that another task's merge writes into cannot
		// promise that.
		if t.extern {
			return "handoff"
		}
		return "resume"
	case x < 75:
		return "end"
	case x < 85:
		return "expire"
	case x < 95:
		return "release"
	}
	return "park"
}

// attempt has a session take the task, work on it and give it up. It reports false, and
// does nothing, when the window has no room left for it.
func (g *gen) attempt(h *hist, ending string) bool {
	need := int64(600)
	switch ending {
	case "resume":
		need = 1100
	case "park":
		need = 800
	case "expire":
		need = defaultTTL + 900
	}
	if h.room() < need+finalNeed {
		return false
	}
	// A session can only come back to a task that is still ready. Were its session end
	// the third bounce, the retry cap would hold the task instead.
	if ending == "resume" && h.unforgiven() >= 2 {
		ending = "handoff"
	}
	w := g.agent()
	w.avoid = h.prev
	h.claim(w, g.gap(), claimOpt{next: g.chance(80)})
	g.work(h, 2, 55)
	switch ending {
	case "handoff":
		h.handoff(g.handoffText(), g.gap())
	case "end":
		h.sessionEnd(g.gap())
	case "release":
		h.release(g.gap())
	case "expire":
		h.expire()
	case "park":
		kind := g.questionKind()
		g.answerIt(h, h.ask(w, kind, g.questionText(h.t, kind), g.gap()))
	case "resume":
		h.sessionEnd(g.gap())
		h.claim(w, g.gap(), claimOpt{resumed: true})
		g.work(h, 1, 55)
		h.handoff(g.handoffText(), g.gap())
	}
	return true
}

// answerIt has a person answer a question, or an agent pass a person's answer on.
func (g *gen) answerIt(h *hist, q *question) {
	if g.chance(85) {
		h.answer(q, g.person(), "", g.answerText(), g.gap())
		return
	}
	h.answer(q, g.groomer(), g.pick(people), g.answerText(), g.gap())
}

// answerCap has a person answer the retry cap's problem, which lets the task go again.
func (g *gen) answerCap(h *hist) {
	h.answer(h.capQ, g.person(), "", "Try once more: "+g.pick(nexts)+".", g.gap())
}

// doneHistory: a task that was finished.
func (g *gen) doneHistory(h *hist, lo int64) {
	t := h.t
	h.begin(lo, lo+g.lifetime(g.now-1-lo))
	g.preamble(h, 85)
	claimable := len(t.criteria) > 0
	if claimable {
		fails := 0
		switch x := g.r.IntN(100); {
		case x >= 92:
			fails = 2
		case x >= 64:
			fails = 1
		}
		for i := 0; i < fails; i++ {
			if !g.attempt(h, g.failEnding(t)) {
				break
			}
			if h.capQ != nil {
				g.answerCap(h)
			}
		}
	}
	if claimable && g.chance(90) {
		w := g.agent()
		w.avoid = h.prev
		h.claim(w, g.gap(), claimOpt{next: g.chance(80)})
		if !t.extern && h.unforgiven() < 2 && g.chance(12) && h.room() >= finalNeed+400 {
			h.sessionEnd(g.gap())
			h.claim(w, g.gap(), claimOpt{resumed: true})
		}
		g.work(h, 3, 62)
		h.done(w, g.outcomeText(t), g.evidenceText(), g.gap())
		h.prev = w
	} else {
		by := g.agent()
		if g.chance(30) {
			by = g.person()
		}
		h.done(by, g.outcomeText(t), g.evidenceText(), g.gap())
	}
	// Now and then it comes back, and is finished a second time.
	if claimable && g.chance(5) && h.room() >= 900 {
		by := g.groomer()
		if g.chance(50) {
			by = g.person()
		}
		h.reopen(by, "The "+t.thing+" still "+g.pick(problems)+" "+t.qualifier+".", g.gap())
		if h.capQ != nil {
			g.answerCap(h)
		}
		w := g.agent()
		w.avoid = h.prev
		h.claim(w, g.gap(), claimOpt{next: g.chance(80)})
		g.work(h, 1, 70)
		h.done(w, g.outcomeText(t)+", also the second time", g.evidenceText(), g.gap())
	}
	h.end(true)
}

// canceler picks who cancels a task. An agent canceling what a person filed names the
// person who said so: rule 7's guard would have refused it otherwise.
func (g *gen) canceler(t *task) (by *who, forWhom string) {
	if g.chance(40) {
		return g.person(), ""
	}
	switch {
	case t.origin.kind == api.KindPerson:
		forWhom = t.origin.actor
	case t.forWhom != "":
		forWhom = t.forWhom
	}
	return g.groomer(), forWhom
}

// canceledHistory: a task that was canceled, or merged into the one it duplicated.
func (g *gen) canceledHistory(h *hist, lo int64, liveBlocker bool) {
	t := h.t
	h.begin(lo, lo+g.lifetime(g.now-1-lo))
	if t.mergeInto == nil {
		g.preamble(h, 20)
		if len(t.criteria) > 0 && !liveBlocker && g.chance(30) {
			g.attempt(h, []string{"handoff", "end", "release"}[g.r.IntN(3)])
		}
	}
	by, forWhom := g.canceler(t)
	reason := ""
	if t.mergeInto == nil {
		reason = g.pick(cancelReasons)
	}
	h.cancel(by, reason, forWhom, t.mergeInto, g.gap())
	h.end(true)
}

// openHistory: a task that is still live.
func (g *gen) openHistory(h *hist, lo int64, liveBlocker bool) {
	t := h.t
	h.begin(lo, g.now-1)
	g.preamble(h, 50)
	for i := 0; i < 2; i++ {
		if g.chance(22) && h.room() >= finalNeed+300 {
			by := g.person()
			if g.chance(40) {
				by = g.groomer()
			}
			h.comment(by, api.NoteProgress, g.commentText(t), g.gap())
		}
	}
	claimable := len(t.criteria) > 0 && !liveBlocker
	if claimable {
		switch {
		case g.chance(0.4):
			// Three sessions in a row gave it up: the retry cap holds it for a person.
			for h.capQ == nil {
				if !g.attempt(h, []string{"handoff", "handoff", "end", "release", "expire"}[g.r.IntN(5)]) {
					break
				}
			}
		case g.chance(62):
			tries := 1
			if g.chance(30) {
				tries = 2
			}
			for i := 0; i < tries && h.capQ == nil; i++ {
				if !g.attempt(h, g.failEnding(t)) {
					break
				}
			}
		}
	}
	// Some wait on a question.
	asked := false
	if h.capQ == nil && g.chance(3) && h.room() >= 600 {
		kind := g.questionKind()
		if claimable && g.chance(60) {
			w := g.agent()
			w.avoid = h.prev
			h.claim(w, g.gap(), claimOpt{next: g.chance(80)})
			g.work(h, 1, 55)
			h.ask(w, kind, g.questionText(t, kind), g.gap())
		} else {
			by := g.person()
			if g.chance(50) {
				by = g.groomer()
			}
			h.ask(by, kind, g.questionText(t, kind), g.gap())
		}
		asked = true
	}
	h.end(false)
	if claimable && !asked && h.capQ == nil && g.chance(activeShare) {
		g.claimNow(h, false, nil)
	}
}

// claimNow has one of the sessions at work today hold the task: claimed within the last
// hours, perhaps with a note since, and with time left on the claim.
func (g *gen) claimNow(h *hist, checks bool, under map[string]struct{}) {
	at := max(g.now-g.between(300, 7*3600), h.lo+60)
	if at >= g.now-60 {
		return
	}
	w := g.agent()
	w.avoid, w.avoidSet = h.prev, under
	h.begin(at-1, at)
	h.claim(w, 1, claimOpt{next: g.chance(80), checks: checks, under: under})
	h.end(true)
	if g.chance(60) && g.now-1-at > 120 {
		h.begin(at, g.now-1)
		h.progress(api.NoteProgress, g.progressText(), 30)
		h.end(false)
	}
}

// goalHistory: a task that has children. Nobody works on a goal itself; when its last
// child has closed it is claimed once more, for its completion check, by a session that
// did none of the children if one can be found.
func (g *gen) goalHistory(h *hist, lo int64, plan string, liveChild, liveBlocker bool) {
	t := h.t
	under := map[string]struct{}{}
	for _, c := range t.children {
		for s := range c.sub {
			under[s] = struct{}{}
		}
	}
	defer func() {
		// Whoever worked under the goal worked under its parent too.
		if t.sub == nil {
			t.sub = map[string]struct{}{}
		}
		for s := range under {
			t.sub[s] = struct{}{}
		}
	}()

	first, last := t.children[0], t.children[len(t.children)-1]
	if s := t.splitBy; s != nil {
		// It was an ordinary task once: a session held it, found it too big, and filed
		// its first part under it. The claim was given back in that very step.
		h.begin(t.created, first.created-1)
		h.claim(s, 30, claimOpt{})
		if g.chance(50) && h.room() > 200 {
			h.progress(api.NoteProgress, "Too big for one sitting; splitting it into parts.", 30)
		}
		h.end(false)
		h.begin(first.created-1, first.created)
		h.step(1)
		c := h.unclaim()
		h.event(s, "split", func() string {
			return fmt.Sprintf("claim given back by %s: split, first child %s", short(s.session), ref(first.id))
		}, func() any {
			return releaseData{Holder: c.holder.session, Actor: c.holder.actor, TTL: c.ttl, Child: first.id}
		})
		h.end(true)
	}

	// The children were filed while the goal was live, so nothing below happens before
	// the last of them exists.
	lo = max(lo, last.created)
	room := g.now - 1 - lo
	if t.cancelGoal {
		// Canceled over the heads of its children, by a person, whenever.
		lo = max(t.created, last.created)
		if room = g.now - 1 - lo; room < 900 {
			plan = api.StatusOpen
		}
	} else if plan == api.StatusDone && room < 900 {
		plan = api.StatusOpen
	}

	comments := func() {
		for i := 0; i < 2; i++ {
			if g.chance(25) && h.room() >= finalNeed+300 {
				h.comment(g.person(), api.NoteDecision, g.decisionText(), g.gap())
			}
		}
	}
	switch plan {
	case api.StatusCanceled:
		h.begin(lo, lo+g.lifetime(room))
		comments()
		h.cancel(g.person(), g.pick(cancelReasons), "", nil, g.gap())
		h.end(true)
	case api.StatusDone:
		h.begin(lo, lo+g.lifetime(room))
		g.preamble(h, 90)
		comments()
		if len(t.criteria) == 0 {
			// Nobody said when it is done, so nobody could check it: it stays open.
			h.end(false)
			return
		}
		w := g.agent()
		w.avoidSet = under
		h.claim(w, g.gap(), claimOpt{next: g.chance(70), checks: true, under: under})
		if g.chance(70) {
			h.progress(api.NoteProgress, "Checked each criterion against the finished parts; "+g.pick(actions)+".", g.gap())
		}
		h.done(w, g.outcomeText(t), g.evidenceText(), g.gap())
		h.end(true)
	default:
		h.begin(lo, g.now-1)
		g.preamble(h, 60)
		comments()
		h.end(false)
		if !liveChild && !liveBlocker && len(t.criteria) > 0 && g.chance(2*activeShare) {
			g.claimNow(h, true, under)
		}
	}
}
