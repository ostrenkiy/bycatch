package core

import (
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// prime (DESIGN section 5) and what the prime text must carry (section 9): the claims of
// this session, each with the newest handoff or progress note an actor wrote; the tasks
// this session released that are still unclaimed; the top of the ready queue with the
// total; open questions with the total; the grooming count; matching lessons; queue
// counts. One budget.

func (a *actor) prime() api.PrimeResult {
	a.w.t.Helper()
	return ok[api.PrimeResult](a, api.OpPrime, api.PrimeArgs{})
}

func (a *actor) startSession(source string) api.PrimeResult {
	a.w.t.Helper()
	return ok[api.PrimeResult](a, api.OpSessionStart, api.SessionStartArgs{Source: source})
}

func claimIDs(p api.PrimeResult) []string {
	var out []string
	for _, c := range p.Claims {
		out = append(out, c.Task.ID)
	}
	return out
}

func lessonIDs(ls []api.Lesson) []string {
	var out []string
	for _, l := range ls {
		out = append(out, l.ID)
	}
	return out
}

// lesson stores a lesson and returns its id.
func (a *actor) lesson(body string) string {
	a.w.t.Helper()
	return ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: body, Keywords: []string{"clock"}}).Lesson
}

// A backlog with a bit of everything a briefing shows, and three sessions to look at it
// from: one that holds tasks, one that gave tasks up, and one that has done nothing.
type primeWorld struct {
	w                       *world
	holder, quitter, fresh  *actor
	older, newer            string   // the holder's claims, in the order it took them
	handed, dropped, ended  string   // what the quitter gave up, in that order
	taken                   string   // given up by the quitter, taken by someone else since
	ready                   []string // the ready queue, in hand-out order
	blocking, small, nobody string   // open questions: blocks 3, blocks 1, about no task
	lessons                 []string
}

func buildPrimeWorld(t *testing.T) *primeWorld {
	t.Helper()
	w := newWorld(t)
	p := &primeWorld{w: w, holder: w.agent("holder"), quitter: w.codex("quitter"), fresh: w.agent("fresh")}
	maria := w.person("maria")

	// The holder's two claims. The older one has every kind of note on it.
	p.older = maria.file("Fix flaky login test", withPriority(1), withKeywords("auth"))
	p.newer = maria.file("Export CSV", withPriority(1))
	p.holder.claim(p.older)
	w.agent("earlier").note(p.older, "an earlier progress note")
	p.holder.note(p.older, "Reproduced with -count=50; suspect the shared clock.")
	ok[api.NoteResult](p.holder, api.OpNote, api.NoteArgs{Task: p.older, Kind: api.NoteDecision, Body: "a decision is not what to resume from"})
	ok[api.NoteResult](p.holder, api.OpNote, api.NoteArgs{Task: p.older, Kind: api.NoteProblem, Body: "nor is a problem note"})
	p.holder.claim(p.newer)

	// What the quitter gave up: a handoff, a plain release, a session end. A fourth
	// task it handed off has been taken by someone else since.
	p.handed, p.dropped, p.ended = maria.file("Handed off", withPriority(2)), maria.file("Dropped", withPriority(2)), maria.file("Held at session end", withPriority(2))
	p.taken = maria.file("Taken since", withPriority(2))
	for _, id := range []string{p.handed, p.dropped, p.ended, p.taken} {
		p.quitter.claim(id)
	}
	p.quitter.handoff(p.taken, "all yours")
	w.agent("other").claim(p.taken)
	p.quitter.handoff(p.handed, "Half done; the parser part is left.")
	p.quitter.release(p.dropped)
	p.quitter.endSession()

	// Seven more ready tasks, the urgent one filed last, and one that waits on it.
	for i := 0; i < 6; i++ {
		maria.file("Ready "+strconv.Itoa(i), withPriority(3))
	}
	urgent := maria.file("Urgent", withPriority(0))
	maria.file("Waits on the urgent one", withPriority(3), blockedBy(urgent))

	// Three open questions.
	parked := maria.file("Decide the API shape", withPriority(3))
	maria.file("Client", withPriority(3), blockedBy(parked))
	maria.file("Server", withPriority(3), blockedBy(parked))
	p.nobody = ok[api.AskResult](maria, api.OpAsk, api.AskArgs{Text: "Is CI ours to change?", General: true}).Question.ID
	p.small = maria.ask(maria.file("Pick a colour", withPriority(3)), "Blue or green?").Question.ID
	p.blocking = maria.ask(parked, "Keep the v1 API?").Question.ID

	// Grooming: one task without criteria.
	maria.file("fix the footer overlap", withoutCriteria(), withPriority(3))

	for i := 0; i < 4; i++ {
		p.lessons = append(p.lessons, maria.lesson("Lesson "+strconv.Itoa(i)+": tests share a package-level clock; reset it in TestMain."))
	}
	p.ready = p.fresh.readyIDs()
	return p
}

func TestPrimeForASessionWithNothing(t *testing.T) {
	p := buildPrimeWorld(t)
	w := p.w
	res := p.fresh.prime()

	// The header of the prime text: project, time, actor, kind, session.
	if res.Project != testProject || !res.Now.Equal(w.now()) || res.Actor != p.fresh.meta {
		t.Errorf("header: project %q, now %v, actor %+v", res.Project, res.Now, res.Actor)
	}
	// No claims and nothing released: the sections are there, and empty.
	if res.Claims == nil || len(res.Claims) != 0 || res.Released == nil || len(res.Released) != 0 || len(res.Reclaimed) != 0 {
		t.Errorf("claims %+v, released %+v, reclaimed %v; want empty lists", res.Claims, res.Released, res.Reclaimed)
	}
	// The top of the ready queue, five rows by default, with the total.
	if got := ids(res.Ready); !equal(got, p.ready[:5]) || res.ReadyTotal != len(p.ready) {
		t.Errorf("ready %v of %d, want the first five of %v", got, res.ReadyTotal, p.ready)
	}
	if first := res.Ready[0]; first.Title != "Urgent" || len(first.Unblocks) != 1 || first.State != api.StateReady {
		t.Errorf("the head of the queue: %+v, want the urgent task with what it unblocks", first)
	}
	// Open questions, three by default, the most blocking first, with the total.
	if got := questionIDs(res.Questions); !equal(got, []string{p.blocking, p.small, p.nobody}) || res.QuestionsOpen != 3 {
		t.Errorf("questions %v of %d", got, res.QuestionsOpen)
	}
	if q := res.Questions[0]; q.Blocks != 3 || q.Text != "Keep the v1 API?" || q.TaskTitle != "Decide the API shape" {
		t.Errorf("first question %+v", q)
	}
	// The grooming count is groom's Total.
	if groom := p.fresh.groom(); res.GroomFindings != groom.Total || res.GroomFindings != 1 {
		t.Errorf("groom findings %d, groom reports %d", res.GroomFindings, groom.Total)
	}
	// Lessons match claimed tasks; a session without claims gets none.
	w.ranker.lessons = map[string][]int64{"*": {num(p.lessons[0])}}
	if res := p.fresh.prime(); len(res.Lessons) != 0 {
		t.Errorf("lessons for a session that holds nothing: %v", lessonIDs(res.Lessons))
	}
	// Queue counts, from the same pass as ready.
	if res.Queue != p.fresh.ready().Queue || res.Queue.Ready != len(p.ready) || res.Queue.Active != 3 || res.Queue.Waiting != 2 || res.Queue.NoCriteria != 1 {
		t.Errorf("queue counts %+v", res.Queue)
	}
	if res.Omitted != nil {
		t.Errorf("omitted %+v although everything fits", res.Omitted)
	}
}

func TestPrimeForASessionWithClaims(t *testing.T) {
	p := buildPrimeWorld(t)
	res := p.holder.prime()

	// Most recently claimed first.
	if got := claimIDs(res); !equal(got, []string{p.newer, p.older}) {
		t.Fatalf("claims %v, want [%s %s]", got, p.newer, p.older)
	}
	for _, c := range res.Claims {
		if c.Task.Claim == nil || !c.Task.Claim.Yours || c.Task.State != api.StateActive {
			t.Errorf("claim %s: %+v", c.Task.ID, c.Task)
		}
	}
	// The newest handoff or progress note an actor wrote: not the decision or the
	// problem note that came after it, and none at all where nothing was written.
	if n := res.Claims[1].LastNote; n == nil || n.Body != "Reproduced with -count=50; suspect the shared clock." || n.Kind != api.NoteProgress || n.Session != "holder" {
		t.Errorf("last note on %s: %+v", p.older, n)
	}
	if n := res.Claims[0].LastNote; n != nil {
		t.Errorf("last note on a task without notes: %+v", n)
	}
	if len(res.Released) != 0 {
		t.Errorf("released %v", ids(res.Released))
	}

	// A handoff from the previous holder is what a new holder resumes from.
	p.holder.handoff(p.older, "Stopped at the bisect; next: revert 4e1f.")
	next := p.w.agent("next")
	next.claim(p.older)
	if n := next.prime().Claims[0].LastNote; n == nil || n.Kind != api.NoteHandoff || n.Body != "Stopped at the bisect; next: revert 4e1f." {
		t.Errorf("last note after a handoff: %+v", n)
	}
	// A note the tool wrote itself is not an actor's.
	next.endSession()
	p.holder.claim(p.older)
	if n := p.holder.prime().Claims[0].LastNote; n == nil || n.Auto || n.Body != "Stopped at the bisect; next: revert 4e1f." {
		t.Errorf("last note after an automatic one: %+v", n)
	}

	// Up to three lessons that match the claimed tasks: the best for each claim before
	// anyone's second best.
	w := p.w
	l := func(i int) int64 { return num(p.lessons[i]) }
	w.ranker.lessons = map[string][]int64{
		"Fix flaky login test": {l(0), l(1), l(2)},
		"Export CSV":           {l(3), l(0)},
	}
	res = p.holder.prime()
	// The holder's claims are now the login test (claimed again, so the most recent)
	// and the export.
	if got := claimIDs(res); !equal(got, []string{p.older, p.newer}) {
		t.Fatalf("claims %v", got)
	}
	if got := lessonIDs(res.Lessons); !equal(got, []string{p.lessons[0], p.lessons[3], p.lessons[1]}) {
		t.Errorf("lessons %v, want the best of each claim first, without repeats", got)
	}
	// A superseded lesson is never shown.
	ok[api.NoteResult](w.person("maria"), api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "newer", Supersedes: p.lessons[3]})
	if got := lessonIDs(p.holder.prime().Lessons); !equal(got, []string{p.lessons[0], p.lessons[1], p.lessons[2]}) {
		t.Errorf("lessons with one superseded: %v", got)
	}
}

func TestPrimeForASessionWithReleasedTasks(t *testing.T) {
	p := buildPrimeWorld(t)
	res := p.quitter.prime()
	// Most recently released first; the task someone else took is not the quitter's
	// unfinished business any more.
	if got := ids(res.Released); !equal(got, []string{p.ended, p.dropped, p.handed}) {
		t.Errorf("released %v, want [%s %s %s]", got, p.ended, p.dropped, p.handed)
	}
	for _, s := range res.Released {
		if s.Claim != nil || s.Status != api.StatusOpen {
			t.Errorf("released %s: %+v", s.ID, s)
		}
	}
	if len(res.Claims) != 0 {
		t.Errorf("claims %v", claimIDs(res))
	}
	// Claimed again by anyone, or closed, a task leaves the list.
	p.fresh.claim(p.ended)
	p.fresh.done(p.dropped)
	if got := ids(p.quitter.prime().Released); !equal(got, []string{p.handed}) {
		t.Errorf("released after two were taken or closed: %v", got)
	}
	// Taken back by the quitter itself, it is a claim.
	p.quitter.claim(p.handed)
	res = p.quitter.prime()
	if len(res.Released) != 0 || !equal(claimIDs(res), []string{p.handed}) {
		t.Errorf("after taking it back: claims %v, released %v", claimIDs(res), ids(res.Released))
	}
	if n := res.Claims[0].LastNote; n == nil || n.Body != "Half done; the parser part is left." {
		t.Errorf("last note %+v, want the quitter's own handoff", n)
	}
}

// prime only reads. It names no task, so it renews nothing; the sweep still runs first.
func TestPrimeReadsOnly(t *testing.T) {
	p := buildPrimeWorld(t)
	w := p.w
	w.advance(time.Hour)
	before := w.snapshot()
	expires := w.one(`SELECT group_concat(claim_expires) FROM task WHERE claim_session = 'holder'`)
	p.holder.prime()
	p.fresh.prime()
	if after := w.snapshot(); after != before {
		t.Errorf("prime changed the store:\n%s", diffLines(before, after))
	}
	if got := w.one(`SELECT group_concat(claim_expires) FROM task WHERE claim_session = 'holder'`); got != expires {
		t.Errorf("prime moved the holder's expiry from %s to %s", expires, got)
	}
	// Every operation begins with the sweep: claims that ran out are released before
	// the briefing is built, and the briefing shows the tasks as ready.
	w.advance(DefaultClaimTTL)
	res := p.holder.prime()
	if len(res.Claims) != 0 || res.Queue.Active != 0 {
		t.Errorf("after the claims expired: claims %v, %d active", claimIDs(res), res.Queue.Active)
	}
	if n := w.count(`SELECT count(*) FROM event WHERE op = 'expire'`); n != 3 {
		t.Errorf("%d expire events, want one per claim that ran out", n)
	}
}

func TestPrimeLimitAndArguments(t *testing.T) {
	p := buildPrimeWorld(t)
	for _, c := range []struct{ limit, want int }{{0, 5}, {1, 1}, {8, 8}, {1000, len(p.ready)}} {
		res := ok[api.PrimeResult](p.fresh, api.OpPrime, api.PrimeArgs{Limit: c.limit, MaxTokens: 100000})
		if got := ids(res.Ready); !equal(got, p.ready[:c.want]) || res.ReadyTotal != len(p.ready) {
			t.Errorf("limit %d: ready %v of %d", c.limit, got, res.ReadyTotal)
		}
		// The limit is for the queue; the questions keep their own number.
		if len(res.Questions) != 3 {
			t.Errorf("limit %d: %d questions", c.limit, len(res.Questions))
		}
	}
	e := fails(p.fresh, api.OpPrime, api.PrimeArgs{Limit: -1}, api.CodeUsage)
	if !hasHint(e, "--limit") {
		t.Errorf("hints %q", e.Hints)
	}
	e = fails(p.fresh, api.OpPrime, api.PrimeArgs{MaxTokens: -1}, api.CodeUsage)
	if !hasHint(e, "--max-tokens") {
		t.Errorf("hints %q", e.Hints)
	}

	// On an empty backlog every section is there, with zeros: [] in JSON, never null.
	empty := newWorld(t)
	raw, err := empty.hub.Dispatch(t.Context(), testProject, api.OpPrime, agentMeta, nil)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	for _, list := range []string{"claims", "released", "ready", "questions"} {
		if got := strings.TrimSpace(string(fields[list])); got != "[]" {
			t.Errorf("%s of an empty backlog is %s, want []", list, got)
		}
	}
	for _, n := range []string{"ready_total", "questions_open", "groom_findings"} {
		if got := string(fields[n]); got != "0" {
			t.Errorf("%s of an empty backlog is %s, want 0", n, got)
		}
	}
}

// One budget, counted as in show: the summed length of the text fields, divided by
// four. Cut, in this order, until it fits: the lessons; the queue beyond three rows; the
// questions beyond the first; then note bodies to 300 characters and question texts to
// 120. Claims and released tasks are never dropped.
func TestPrimeBudgetCutOrder(t *testing.T) {
	if raceEnabled {
		t.Skip("builds some four hundred briefings on one goroutine")
	}
	w := newWorld(t)
	maria := w.person("maria")
	me := w.agent("me")

	// Two claims with long notes, two released tasks, eight ready tasks, three long
	// questions, three lessons.
	var claims []string
	for i := 0; i < 2; i++ {
		id := maria.file(words("CLAIM-"+strconv.Itoa(i), 60))
		me.claim(id)
		me.note(id, words("NOTE-"+strconv.Itoa(i), 900))
		claims = append(claims, id)
	}
	var released []string
	for i := 0; i < 2; i++ {
		id := maria.file(words("RELEASED-"+strconv.Itoa(i), 60))
		me.claim(id)
		me.release(id)
		released = append(released, id)
	}
	for i := 0; i < 8; i++ {
		maria.file(words("READY-"+strconv.Itoa(i), 60), withPriority(3))
	}
	for i := 0; i < 3; i++ {
		maria.ask(maria.file(words("PARKED-"+strconv.Itoa(i), 60)), words("QUESTION-"+strconv.Itoa(i), 400))
	}
	var lessons []int64
	for i := 0; i < 3; i++ {
		lessons = append(lessons, num(maria.lesson(words("LESSON-"+strconv.Itoa(i), 300))))
	}
	w.ranker.lessons = map[string][]int64{"*": lessons}

	prime := func(tokens int) api.PrimeResult {
		return ok[api.PrimeResult](me, api.OpPrime, api.PrimeArgs{MaxTokens: tokens})
	}
	full := prime(1_000_000)
	fullSize := primeSize(&full)
	if len(full.Claims) != 2 || len(full.Released) != 2 || len(full.Ready) != 5 || full.ReadyTotal != 10 ||
		len(full.Questions) != 3 || len(full.Lessons) != 3 || full.Omitted != nil {
		t.Fatalf("the fixture is not what the test assumes: %d claims, %d released, %d ready of %d, %d questions, %d lessons, omitted %+v",
			len(full.Claims), len(full.Released), len(full.Ready), full.ReadyTotal, len(full.Questions), len(full.Lessons), full.Omitted)
	}

	// steps reports which steps of the cut order a briefing shows signs of.
	steps := func(p api.PrimeResult) [5]bool {
		var s [5]bool
		s[0] = len(p.Lessons) == 0
		s[1] = len(p.Ready) <= 3
		s[2] = len(p.Questions) <= 1
		s[3] = p.Claims[0].LastNote.Cut
		s[4] = strings.HasSuffix(p.Questions[0].Text, "…")
		return s
	}
	sizeAfter := map[int]int{0: fullSize}
	prev := 0
	for tokens := fullSize/4 + 20; tokens >= 1; tokens -= 3 {
		p := prime(tokens)
		st := steps(p)
		applied := 0
		for i, on := range st {
			if on {
				applied = i + 1
			}
		}
		// The steps taken are a prefix of the order.
		for i := 0; i < applied; i++ {
			if !st[i] {
				t.Fatalf("budget %d: step %d was applied but step %d was not: %v", tokens, applied, i+1, st)
			}
		}
		if applied < prev {
			t.Fatalf("budget %d: fewer steps (%d) than at a larger budget (%d)", tokens, applied, prev)
		}
		prev = applied
		size := primeSize(&p)
		if applied < 5 {
			if size > tokens*4 {
				t.Errorf("budget %d: %d bytes of text and steps remain", tokens, size)
			}
			if s, seen := sizeAfter[applied]; seen && s != size {
				t.Errorf("budget %d: size %d after %d steps, but %d at another budget", tokens, size, applied, s)
			}
			sizeAfter[applied] = size
		}
		// No step is taken that was not needed.
		if applied > 0 {
			if s, seen := sizeAfter[applied-1]; seen && s <= tokens*4 {
				t.Errorf("budget %d: step %d was applied although the briefing fit after step %d (%d bytes)", tokens, applied, applied-1, s)
			}
		}

		// Never dropped, at any budget: the claims and the released tasks, with their
		// titles whole.
		if !equal(claimIDs(p), []string{claims[1], claims[0]}) || !equal(ids(p.Released), []string{released[1], released[0]}) {
			t.Fatalf("budget %d: claims %v, released %v", tokens, claimIDs(p), ids(p.Released))
		}
		for i, c := range p.Claims {
			if c.Task.Title != full.Claims[i].Task.Title || c.LastNote == nil {
				t.Fatalf("budget %d: claim %s lost its title or its note", tokens, c.Task.ID)
			}
		}
		// The totals say what the shortened lists left out; Omitted counts the lessons.
		if p.ReadyTotal != 10 || p.QuestionsOpen != 3 || p.GroomFindings != full.GroomFindings || p.Queue != full.Queue {
			t.Errorf("budget %d: totals changed with the budget: %+v", tokens, p)
		}
		wantOmitted := 0
		if st[0] {
			wantOmitted = 3
		}
		if got := p.Omitted; (got == nil) != (wantOmitted == 0) || (got != nil && *got != api.Omitted{Lessons: 3}) {
			t.Errorf("budget %d: omitted %+v, want %d lessons", tokens, got, wantOmitted)
		}
	}
	for k := 0; k <= 4; k++ {
		if _, seen := sizeAfter[k]; !seen {
			t.Errorf("no budget stopped after exactly %d steps; the fixture does not exercise the order", k)
		}
	}
	if prev != 5 {
		t.Errorf("the smallest budget applied %d steps, want all 5", prev)
	}

	// What each step leaves, at the smallest budget.
	small := prime(1)
	if len(small.Ready) != 3 || !equal(ids(small.Ready), ids(full.Ready)[:3]) || len(small.Questions) != 1 || small.Questions[0].ID != full.Questions[0].ID {
		t.Errorf("smallest briefing: ready %v, questions %v", ids(small.Ready), questionIDs(small.Questions))
	}
	for _, c := range small.Claims {
		// (A cut never ends on a space, so it may fall a character or two short.)
		if n := c.LastNote; !n.Cut || len([]rune(n.Body)) > 300 || len([]rune(n.Body)) < 295 || !strings.HasSuffix(n.Body, "…") || !strings.HasPrefix(n.Body, "NOTE-") {
			t.Errorf("a note body after the cut: cut=%v, %d characters", n.Cut, len([]rune(n.Body)))
		}
	}
	if q := small.Questions[0].Text; len([]rune(q)) > 120 || len([]rune(q)) < 115 || !strings.HasPrefix(q, "QUESTION-") || !strings.HasSuffix(q, "…") {
		t.Errorf("the question text after the cut has %d characters", len([]rune(q)))
	}
	// A briefing still over budget after the last step is returned as it is.
	if primeSize(&small) <= 4 {
		t.Error("the smallest briefing fits in one token: the test checks nothing")
	}

	// A budget beyond any size cuts nothing.
	if huge := prime(1 << 62); huge.Omitted != nil || primeSize(&huge) != fullSize {
		t.Errorf("an enormous budget: omitted %+v, %d bytes of %d", huge.Omitted, primeSize(&huge), fullSize)
	}

	// The default budget is 600 tokens.
	def := ok[api.PrimeResult](me, api.OpPrime, api.PrimeArgs{})
	if got := primeSize(&def); got > defaultPrimeTokens*4 {
		t.Errorf("default budget: %d bytes of text, want at most %d", got, defaultPrimeTokens*4)
	}
	if len(def.Lessons) != 0 || def.Omitted == nil || def.Omitted.Lessons != 3 {
		t.Errorf("default budget: lessons %v, omitted %+v; the fixture does not fit in 600 tokens with them", lessonIDs(def.Lessons), def.Omitted)
	}
}

// The session-start hook: renew every claim of the session; on resume take back what
// this session's own session end released, if it is still ready; return the briefing.
func TestSessionStartRenews(t *testing.T) {
	w := newWorld(t)
	a, b := w.agent("sess-a"), w.agent("sess-b")
	one, two, theirs := a.file("one"), a.file("two"), a.file("theirs")
	a.claim(one)
	ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: two, TTLSeconds: 3600})
	b.claim(theirs)
	w.advance(30 * time.Minute)
	events := w.count(`SELECT count(*) FROM event`)

	for _, source := range []string{"startup", "compact", "clear", "fork", "", "a source this build has never heard of"} {
		res := a.startSession(source)
		// Each claim now runs for its own TTL from this moment; the other session's is
		// as it was.
		for id, want := range map[string]time.Duration{one: 30*time.Minute + DefaultClaimTTL, two: 90 * time.Minute, theirs: DefaultClaimTTL} {
			if got := w.count(`SELECT claim_expires FROM task WHERE id = ?`, num(id)); int64(got) != testEpoch.Add(want).Unix() {
				t.Errorf("source %q: %s expires at %v, want %v", source, id, time.Unix(int64(got), 0).UTC(), testEpoch.Add(want))
			}
		}
		// Renewals are not logged, and nothing is taken back.
		if got := w.count(`SELECT count(*) FROM event`); got != events {
			t.Errorf("source %q: %d events were logged", source, got-events)
		}
		if len(res.Reclaimed) != 0 || !equal(claimIDs(res), []string{two, one}) {
			t.Errorf("source %q: reclaimed %v, claims %v", source, res.Reclaimed, claimIDs(res))
		}
		// The briefing shows the claims as renewed.
		for _, c := range res.Claims {
			want := testEpoch.Add(30*time.Minute + DefaultClaimTTL)
			if c.Task.ID == two {
				want = testEpoch.Add(90 * time.Minute)
			}
			if !c.Task.Claim.ExpiresAt.Equal(want) {
				t.Errorf("source %q: the briefing shows %s expiring at %v, want %v", source, c.Task.ID, c.Task.Claim.ExpiresAt, want)
			}
		}
	}

	// It returns the briefing prime returns.
	start, prime := a.startSession("startup"), a.prime()
	if !reflect.DeepEqual(start, prime) {
		t.Errorf("session_start returned\n  %+v\nprime returns\n  %+v", start, prime)
	}

	fails(a, api.OpSessionStart, api.SessionStartArgs{Limit: -1}, api.CodeUsage)
	fails(a, api.OpSessionStart, api.SessionStartArgs{MaxTokens: -1}, api.CodeUsage)
	limited := ok[api.PrimeResult](a, api.OpSessionStart, api.SessionStartArgs{Limit: 1, MaxTokens: 50})
	if len(limited.Ready) > 1 {
		t.Errorf("limit 1: %d ready rows", len(limited.Ready))
	}
}

// Resume, through the operation: only what this session's own session end released, and
// only if it is still ready.
func TestSessionStartResume(t *testing.T) {
	cases := []struct {
		name    string
		between func(w *world, a *actor, task string) // between session end and the resume
		back    bool
	}{
		{"nothing happened", func(w *world, a *actor, task string) {}, true},
		{"days passed", func(w *world, a *actor, task string) { w.advance(72 * time.Hour) }, true},
		{"another session claimed it", func(w *world, a *actor, task string) { w.agent("other").claim(task) }, false},
		{"another session claimed and released it", func(w *world, a *actor, task string) {
			w.agent("other").claim(task)
			w.agent("other").release(task)
		}, false},
		{"someone wrote a note on it", func(w *world, a *actor, task string) { w.person("maria").note(task, "please wait with this") }, false},
		{"it was parked on a question", func(w *world, a *actor, task string) { w.person("maria").ask(task, "Still wanted?") }, false},
		{"it got a blocker", func(w *world, a *actor, task string) { w.person("maria").file("do this first", blocking(task)) }, false},
		{"it lost its criteria", func(w *world, a *actor, task string) {
			w.person("maria").update(api.UpdateArgs{Task: task, DropDoneWhen: []int{1}})
		}, false},
		{"it was closed", func(w *world, a *actor, task string) { w.agent("other").done(task) }, false},
		{"it was canceled", func(w *world, a *actor, task string) { w.person("maria").cancel(task, "dropped") }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			a := w.agent("sess-a")
			task := a.file("task")
			ok[api.ClaimResult](a, api.OpClaim, api.ClaimArgs{Task: task, TTLSeconds: 5400})
			a.endSession()
			c.between(w, a, task)
			before := w.snapshot()

			res := a.startSession("resume")
			if !c.back {
				if len(res.Reclaimed) != 0 || len(res.Claims) != 0 {
					t.Errorf("resume took back %v (claims %v)", res.Reclaimed, claimIDs(res))
				}
				if after := w.snapshot(); after != before {
					t.Errorf("a resume that took nothing back changed the store:\n%s", diffLines(before, after))
				}
				return
			}
			if !equal(res.Reclaimed, []string{task}) || !equal(claimIDs(res), []string{task}) {
				t.Fatalf("reclaimed %v, claims %v; want [%s] in both", res.Reclaimed, claimIDs(res), task)
			}
			// The claim is this session's again, with the TTL it had, from now.
			claim := res.Claims[0].Task.Claim
			if claim == nil || !claim.Yours || !claim.ExpiresAt.Equal(w.now().Add(90*time.Minute)) {
				t.Errorf("claim after resume %+v", claim)
			}
			// The briefing still resumes from a note: the automatic one is not an actor's.
			if n := res.Claims[0].LastNote; n != nil {
				t.Errorf("last note %+v; the only note is the tool's own", n)
			}
			if got := w.one(`SELECT json_extract(data, '$.resumed'), summary FROM event WHERE task_id = ? AND op = 'claim' ORDER BY id DESC LIMIT 1`, num(task)); got != "1|claimed again by sess-a on resume" {
				t.Errorf("claim event %q", got)
			}
			// The session came back: the release is forgiven (rule 6).
			if got := a.show(task).Task.Bounces; got != 0 {
				t.Errorf("bounces after resume: %d", got)
			}
			// A second resume has nothing left to take.
			again := a.startSession("resume")
			if len(again.Reclaimed) != 0 || !equal(claimIDs(again), []string{task}) {
				t.Errorf("second resume: reclaimed %v, claims %v", again.Reclaimed, claimIDs(again))
			}
		})
	}

	t.Run("only the release of a session end, and only this session's", func(t *testing.T) {
		w := newWorld(t)
		a, b := w.agent("sess-a"), w.agent("sess-b")
		handed, dropped, ended, kept := a.file("handed off"), a.file("dropped"), a.file("held at session end"), a.file("also held")
		theirs := a.file("another session's")
		for _, id := range []string{handed, dropped, ended, kept} {
			a.claim(id)
		}
		b.claim(theirs)
		a.handoff(handed, "done for today")
		a.release(dropped)
		a.endSession()
		b.endSession()

		// Any other source takes nothing back.
		if res := a.startSession("startup"); len(res.Reclaimed) != 0 || len(res.Claims) != 0 {
			t.Fatalf("startup took back %v", res.Reclaimed)
		}
		res := a.startSession("resume")
		if !equal(res.Reclaimed, []string{ended, kept}) {
			t.Errorf("reclaimed %v, want [%s %s]", res.Reclaimed, ended, kept)
		}
		// What it gave up of its own accord stays given up, and shows as such.
		if got := ids(res.Released); !equal(got, []string{dropped, handed}) {
			t.Errorf("released %v, want [%s %s]", got, dropped, handed)
		}
		if got := w.one(`SELECT status FROM task WHERE id = ?`, num(theirs)); got != "open" {
			t.Errorf("the other session's task is %s", got)
		}
		// The other session resuming takes its own, not this one's.
		if res := b.startSession("resume"); !equal(res.Reclaimed, []string{theirs}) {
			t.Errorf("the other session reclaimed %v", res.Reclaimed)
		}
	})

	t.Run("a claim that expired was not released at session end", func(t *testing.T) {
		w := newWorld(t)
		a := w.agent("sess-a")
		task := a.file("task")
		a.claim(task)
		w.advance(DefaultClaimTTL + time.Hour)
		res := a.startSession("resume")
		if len(res.Reclaimed) != 0 || len(res.Claims) != 0 {
			t.Errorf("resume took back %v", res.Reclaimed)
		}
		if got := w.events(task); !equal(got, []string{"add", "claim", "expire"}) {
			t.Errorf("events %v", got)
		}
	})

	t.Run("a goal held for its check keeps the kind of check", func(t *testing.T) {
		w := newWorld(t)
		goal, _ := goalWithChildren(w, "worker")
		checker := w.agent("checker")
		checker.claim(goal)
		checker.endSession()
		if res := checker.startSession("resume"); !equal(res.Reclaimed, []string{goal}) {
			t.Fatalf("reclaimed %v", res.Reclaimed)
		}
		if got := w.one(`SELECT json_extract(data, '$.check') FROM event WHERE task_id = ? AND op = 'claim' ORDER BY id DESC LIMIT 1`, num(goal)); got != api.CheckIndependent {
			t.Errorf("check recorded on the resumed claim: %q", got)
		}
	})
}

// DESIGN section 3, cost rules: prime makes one pass over the store. The queue counts,
// the top of the queue, the total and the grooming count all come from it.
func TestPrimeMakesOnePass(t *testing.T) {
	p := buildPrimeWorld(t)
	costs := map[string]opCost{}
	p.w.hub.observe = func(op string, cost opCost) { costs[op] = cost }
	p.holder.prime()
	p.holder.startSession("resume")
	p.holder.groom()
	p.holder.digest(0)
	ok[api.ExportResult](p.holder, api.OpExport, api.ExportArgs{})
	for _, op := range []string{api.OpPrime, api.OpSessionStart, api.OpGroom, api.OpDigest, api.OpExport} {
		if got := costs[op]; got.Urgency != 1 || got.Scans != 1 {
			t.Errorf("%s evaluated task_urgency %d times and passed over the open tasks %d times; want once each", op, got.Urgency, got.Scans)
		}
	}
}
