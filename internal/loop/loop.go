// Package loop is what a repository on the loop does with a leftover: it is noted in
// the buffer, and later it is done, sent to the home of its kind, put in its place by
// the agent, or dropped. The rules file says which kinds there are and where each goes;
// the buffer keeps the item until then; a home takes it.
//
// Every rule of the loop is here, behind the command line, which only reads arguments
// and prints results. Nothing here judges a text: which kind an item is, who owns it
// and whether it is worth keeping is said by whoever calls. The package starts no
// process and reaches no network; the homes it sends to are handed to it.
package loop

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Limits on what an item holds. The buffer is for leftovers of a line or a paragraph,
// read again in every brief until they are sorted; a document belongs in a file.
const (
	MaxTitle    = 200
	MaxWhy      = 4000
	MaxDoneWhen = 1000
	MaxOwner    = 100
	MaxAnswer   = 2000
	MaxPointer  = 400
)

// Homes gives the adapter for a kind whose home has one: a tracker or a file.
type Homes func(k rules.Kind) (home.Home, error)

// Loop is the loop of one repository, for one caller at one moment.
type Loop struct {
	Rules  *rules.Rules
	Buffer buffer.Buffer
	Homes  Homes
	Files  home.Files // watches the files an agent put items into; nil when nothing does
	Who    api.Meta   // who is calling
	Now    time.Time  // the time of the call

	// Zone is where the caller is, for every day that is written without a time; nil means UTC.
	Zone *time.Location
}

// Entry is an item in the buffer as a list shows it.
type Entry struct {
	buffer.Item
	AgeSeconds int64 `json:"age_seconds"`
	Stale      bool  `json:"stale,omitempty"` // unsorted for longer than the age limit

	// From is where it comes from in at most sixty characters, for a list; empty when not known.
	From string `json:"from,omitempty"`
}

// Age is how long the item has been in the buffer.
func (e Entry) Age() time.Duration { return time.Duration(e.AgeSeconds) * time.Second }

// State is what the buffer holds.
type State struct {
	// Unsorted are the items a session can sort, in the order of InView (view.go).
	Unsorted []Entry `json:"unsorted"`

	// Waiting are the items that wait for a person, in the same order. They are not flagged
	// as stale: no session can settle them. Proposed are those among the waiting that need no
	// answer but a yes or a no: they are prepared, and go home as they stand (yes.go).
	Waiting  []Entry `json:"waiting"`
	Proposed []Entry `json:"proposed"`

	// Unsent is how many notes of this machine a server did not take. They are in none of
	// the lists.
	Unsent int `json:"unsent,omitempty"`

	// Asleep is how many items were left out of the lists, because newer ones are in view.
	// State itself leaves none out.
	Asleep int `json:"asleep,omitempty"`

	Stale           int   `json:"stale"`             // how many of Unsorted are past the age limit
	AgeLimitSeconds int64 `json:"age_limit_seconds"` // the limit

	// Elsewhere are rules and the like that went into a file and are not on the caller's branch
	// yet (elsewhere.go).
	Elsewhere []Elsewhere `json:"elsewhere,omitempty"`

	// Undecided are the kinds without a home that Unsorted has items of (homes.go).
	Undecided []Undecided `json:"undecided,omitempty"`

	// Groom is set when a grooming is worth offering (tally.go).
	Groom *GroomDue `json:"groom,omitempty"`

	// Decisions is where the decisions of the project are kept, if there is something to read
	// (decisions.go). Only the brief sets it.
	Decisions string `json:"decisions,omitempty"`

	// Tasks is where the open tasks are kept, in the same way, and TaskCount how many there are, or 0
	// for a tool that only the agent reads.
	Tasks     string `json:"tasks,omitempty"`
	TaskCount int    `json:"task_count,omitempty"`

	// ByAgent are the places where the agent makes the entries itself, for what Unsorted has
	// items of. Whoever lists the buffer hears of them before the first entry is made.
	ByAgent []Reach `json:"by_agent,omitempty"`
}

// AgeLimit is the age past which an unsorted item is flagged.
func (s State) AgeLimit() time.Duration { return time.Duration(s.AgeLimitSeconds) * time.Second }

// State reads the buffer, once it was seen to that what got lost is in it again.
func (l *Loop) State(ctx context.Context) (State, error) {
	copies := l.settle(ctx, 0)
	items, err := l.Buffer.List(ctx)
	if err != nil {
		return State{}, err
	}
	st := l.state(items)
	st.Elsewhere = l.elsewhere(copies, items)
	if b, ok := l.Buffer.(interface{ Unsent() int }); ok {
		st.Unsent = b.Unsent()
	}
	return st, nil
}

func (l *Loop) state(items []buffer.Item) State {
	s := State{Unsorted: []Entry{}, Waiting: []Entry{}, Proposed: []Entry{}, AgeLimitSeconds: int64(l.Rules.AgeLimit / time.Second)}
	for _, it := range items {
		e := l.entry(it)
		if it.Waits {
			e.Stale = false
			if it.Prepared {
				s.Proposed = append(s.Proposed, e)
			} else {
				s.Waiting = append(s.Waiting, e)
			}
			continue
		}
		if e.Stale {
			s.Stale++
		}
		s.Unsorted = append(s.Unsorted, e)
	}
	s.Undecided = l.undecidedIn(s.Unsorted)
	s.ByAgent = l.byAgent(s.Unsorted)
	sooner := l.sooner
	for _, list := range [][]Entry{s.Unsorted, s.Waiting, s.Proposed} {
		slices.SortStableFunc(list, sooner)
	}
	return s
}

func (l *Loop) entry(it buffer.Item) Entry {
	age := l.Now.Sub(it.NotedAt)
	if age < 0 {
		age = 0
	}
	return Entry{Item: it, AgeSeconds: int64(age / time.Second), Stale: it.Open() && !it.Waits && age > l.Rules.AgeLimit, From: l.From(it)}
}

// NoteArgs is a leftover as it is noted.
type NoteArgs struct {
	Title    string
	Why      string
	Kind     string // optional: it can be said when the item is sorted
	DoneWhen string // optional

	Origin buffer.Origin // where it was noticed, as far as that is known
}

// Noted is a leftover as it was noted, and what there is to say about it at once.
type Noted struct {
	Entry
	Hints []string `json:"hints,omitempty"`
}

// Note puts a leftover into the buffer.
func (l *Loop) Note(ctx context.Context, a NoteArgs) (Noted, error) {
	title, err := oneLine("title", a.Title, MaxTitle)
	if err != nil {
		return Noted{}, err.Hint("the title says what it is in one line; the rest goes in --why")
	}
	if title == "" {
		return Noted{}, api.Errorf(api.CodeUsage, "the title is empty")
	}
	why, err := text("reason", a.Why, MaxWhy)
	if err != nil {
		return Noted{}, err
	}
	if why == "" {
		return Noted{}, api.Errorf(api.CodeUsage, "a leftover is noted with its reason: without it nobody can tell later whether it is worth keeping").
			Hint("%s", brand.Cmd("add", inCommand(title, "TITLE"), "--why", `"..."`))
	}
	doneWhen, err := text("done-when", a.DoneWhen, MaxDoneWhen)
	if err != nil {
		return Noted{}, err
	}
	n := buffer.Note{Key: newKey(), Title: title, Why: why, DoneWhen: doneWhen, Actor: l.Who.Actor, Session: l.Who.Session, At: l.Now, Origin: a.Origin}
	if strings.TrimSpace(a.Kind) != "" {
		k, ok := l.Rules.Kind(a.Kind)
		if !ok {
			return Noted{}, l.Rules.NotAKind(a.Kind)
		}
		n.Kind, n.Waits = k.Name, k.Home == rules.HomeBuffer
	}
	it, addErr := l.Buffer.Add(ctx, n)
	if addErr != nil {
		return Noted{}, addErr
	}
	return Noted{Entry: l.entry(it), Hints: l.asksSomething(it)}, nil
}

// asksSomething is the hint for an item without a kind whose title ends in a question mark.
// Sorted as an ordinary leftover it is done, sent home or dropped, and never put to the
// person it may be for. The last character is all that is looked at: whether it is a question
// for a person is still said by whoever calls.
func (l *Loop) asksSomething(it buffer.Item) []string {
	if it.Kind != "" || !strings.HasSuffix(it.Title, "?") {
		return nil
	}
	for _, k := range l.Rules.Kinds {
		if k.Home == rules.HomeBuffer {
			return []string{"if work waits for a person's answer, say so: " + brand.Cmd("sort", it.Ref, "--kind", k.Name)}
		}
	}
	return nil
}

// Result is what sorting an item came to.
type Result struct {
	Item buffer.Item `json:"item"`

	// Already says that the item had left the buffer this way before, and the call
	// changed nothing: repeating a sort is safe.
	Already bool `json:"already,omitempty"`

	// Waits says that the item stays in the buffer for a person to answer.
	Waits bool `json:"waits,omitempty"`

	// Proposed says that the item is prepared and stays until a person says yes or no, and
	// Later that they said yes and an agent is still to put it into its home (yes.go).
	Proposed bool `json:"proposed,omitempty"`
	Later    bool `json:"later,omitempty"`

	// Quiet is the day until which nobody reminds the person of the item, after their "later" (faults.go).
	Quiet string `json:"quiet_until,omitempty"`

	// Joined is the older item that is the same, as it is now (same.go).
	Joined *buffer.Item `json:"joined,omitempty"`

	// Undecided says that the item stays because its kind has no home yet, and Handoff that
	// it stays until the agent has put it into its home (homes.go).
	Undecided *Undecided `json:"undecided,omitempty"`
	Handoff   *Handoff   `json:"handoff,omitempty"`

	// Next is what makes a sent item safe, in the words of a home where it is not yet; for an
	// item that was brought back, what is left of it where it had been put.
	Next string `json:"next,omitempty"`

	// Detail says that the item left as a detail (details.go), and Under what the larger item
	// is called, where its home knows.
	Detail bool   `json:"detail,omitempty"`
	Under  string `json:"under,omitempty"`

	// Link is how the item and the change that settles it name each other (links.go). It is
	// empty but there for work in a file of the repository.
	Link *home.Link `json:"link,omitempty"`

	// Unread says that nothing was recorded yet: the agent came with an address before it had
	// read what the entry has to say, which Handoff now tells it.
	Unread bool `json:"unread,omitempty"`

	// Check is what the entry has to say and the agent was not told before it made it: the
	// owner and the done-when, where they were first given with the address.
	Check []string `json:"check,omitempty"`

	// Back is the line in the larger item, for one that is part of it (partof.go).
	Back *Back `json:"back,omitempty"`

	// Similar is what homes hold already, for an item that is looked at (similar.go).
	Similar *Similar `json:"similar,omitempty"`
}

// get reads an item for a sort. An item that is sorted already comes back with sorted
// set; one that is not there is a not-found error. An item that got lost where it was sent
// is in the buffer again by then.
func (l *Loop) get(ctx context.Context, id int64) (buffer.Item, error) {
	l.settle(ctx, id)
	it, err := l.Buffer.Get(ctx, id)
	if errors.Is(err, buffer.ErrNotFound) {
		return buffer.Item{}, api.Errorf(api.CodeNotFound, "there is no leftover %s", buffer.Ref(id)).
			Hint("%s lists the leftovers in the buffer", brand.Cmd("sort"))
	}
	return it, err
}

// gone is the answer to sorting an item that left the buffer before: the same outcome
// again changes nothing, another one is a contradiction.
func (l *Loop) gone(it buffer.Item, want string) (Result, error) {
	if it.Outcome == want {
		return Result{Item: it, Already: true}, nil
	}
	e := api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, l.left(it))
	if want == buffer.Done && (it.Outcome == buffer.Sent || it.Outcome == buffer.Placed) {
		return Result{}, e.Hint("it lives in its home now: mark it as done there, %s. Nothing is left to do here", it.Pointer)
	}
	if undoable(it) {
		e.Hint("%s brings it back", brand.Cmd("sort", it.Ref, "--undo"))
	}
	return Result{}, e.Hint("%s lists what is still in the buffer", brand.Cmd("sort"))
}

// left says how an item left the buffer, in words.
func (l *Loop) left(it buffer.Item) string {
	when := l.Day(it.SortedAt)
	switch it.Outcome {
	case buffer.Sent:
		return fmt.Sprintf("it was sent to %s on %s", it.Pointer, when)
	case buffer.Placed:
		return fmt.Sprintf("it was placed in %s on %s", it.Pointer, when)
	case buffer.Dropped:
		if it.Pointer != "" {
			when += ", " + it.Pointer
		}
		return "it was dropped on " + when
	default:
		if proof := Proof(it); proof != "" {
			when += ", solved: " + proof
		}
		return "it was done on " + when
	}
}

// refuse is the error of an agent that would settle by itself what waits for a person. The
// way on is always the same: to ask, and to pass the answer on.
func refuse(it buffer.Item, why string) *api.Error {
	return api.Errorf(api.CodeRefused, "%s waits for a person%s", it.Ref, why).
		Hint("ask the person; then pass their answer on with the name of who gave it: %s", brand.Cmd("sort", it.Ref, "--answer", `"..."`, "--owner", "NAME"))
}

// guard keeps an item that waits for a person from an agent. Whatever would end the waiting
// asks here first: the item leaves the buffer, or it becomes something that waits for nobody.
//
// A person is not refused, because what they do with a question is their word on it. An
// agent has one way to pass a person's word on, which is Answer: it keeps what they said and
// who said it, and leaves an ordinary leftover to sort.
func (l *Loop) guard(it buffer.Item, why string) error {
	if !it.Waits || l.person() {
		return nil
	}
	if it.Prepared {
		return refuseProposed(it)
	}
	return refuse(it, why).
		Hint(`"drop it" is an answer too: with it the item is a leftover again, to sort like any other`)
}

// What guard says of the two ways to end the waiting.
const (
	guardLeaves = ", and only a person's word takes it out of the buffer"
	guardKind   = ": only the session that noted it can correct its kind, until the end of a turn lists it, for ten minutes at most"
)

// slipTime is how long a session can take back a kind that was given by mistake (ownSlip). A
// slip is noticed at once or not at all.
const slipTime = 10 * time.Minute

// ownSlip reports whether the caller can still take back a kind that was given by mistake: it
// is the session that noted the item, which it could as well not have done. That ends when the
// end of a turn lists the item, because from there on the session has been told to put it to
// the person, and when a person has answered it.
//
// The list alone would not do. Only the session that noted an item is ever asked about it, so
// the question of a session that was killed is never listed, and every later session could
// change it. In a harness without a Stop hook nothing is, and what a session notes while it
// goes on at the hook's word is listed a turn later: so the clock ends it as well.
func (l *Loop) ownSlip(it buffer.Item) bool {
	return it.Session == l.Who.Session && it.AskedAt.IsZero() && it.Answer == "" && l.Now.Sub(it.NotedAt) < slipTime
}

// close takes an item out of the buffer one of the plain ways.
func (l *Loop) close(ctx context.Context, id int64, outcome, pointer string) (Result, error) {
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, outcome)
	}
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{Outcome: outcome, Pointer: pointer, At: l.Now, Keep: l.keepUntil(), Holder: l.ownHold()})
	var before *buffer.SortedError
	if errors.As(err, &before) {
		// Another session sorted it in between.
		return l.gone(before.Item, outcome)
	}
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: sorted}, nil
}

// Done records that an item was done on the spot.
func (l *Loop) Done(ctx context.Context, id int64) (Result, error) {
	return l.close(ctx, id, buffer.Done, "")
}

// Drop takes an item out that is not worth keeping.
func (l *Loop) Drop(ctx context.Context, id int64) (Result, error) {
	return l.close(ctx, id, buffer.Dropped, "")
}

// SetKind says what an item is, without sorting it. A kind that waits for a person
// (a question) is thereby settled as far as a session can settle it: every session may give
// an item such a kind, and to take it away again is a person's, but for a slip (ownSlip).
func (l *Loop) SetKind(ctx context.Context, id int64, kind string) (Result, error) {
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, l.left(it)).
			Hint("%s lists what is still in the buffer", brand.Cmd("sort"))
	}
	k, ok := l.Rules.Kind(kind)
	if !ok {
		return Result{}, l.Rules.NotAKind(kind)
	}
	waits := k.Home == rules.HomeBuffer
	if !waits && (it.Prepared || !l.ownSlip(it)) {
		if err := l.guard(it, guardKind); err != nil {
			return Result{}, err
		}
	}
	ch := buffer.Change{Kind: &k.Name, Waits: &waits, Holder: l.ownHold()}
	if err := l.rekind(it, k, &ch); err != nil {
		return Result{}, err
	}
	it, err = l.Buffer.Update(ctx, id, ch)
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: it, Waits: waits}, nil
}

// SendArgs is what a send may say. What an earlier, failed send of the same item said
// is remembered, so a repeat can leave it out.
type SendArgs struct {
	Kind     string    // needed when the item has none yet
	Owner    string    // who answers for the item
	To       string    // the doc, for a kind whose home has no fixed file
	DoneWhen string    // how to tell that it is done, for work
	Date     time.Time // zero: the day of the call
	Dated    bool      // the caller said the day, so nobody has to ask for it (days.go)
	PartOf   string    // the larger item it belongs to, which then names it (partof.go); remembered with a proposal only

	// Ask prepares the item and leaves it to a person, also where the rules do not ask first.
	Ask bool
}

// shape fills in what a send or a placing was told, checks each part and says what the
// item is. The parts that were given are kept with the item whatever happens next. holder is
// who has reserved the item, if the caller did. ask says that a person has to say yes before
// the item goes anywhere (yes.go); placed, that it is there already, so that this is refused.
func (l *Loop) shape(ctx context.Context, it buffer.Item, a SendArgs, holder string, placed bool) (_ buffer.Item, _ rules.Kind, ask bool, _ error) {
	name := strings.TrimSpace(a.Kind)
	if name == "" {
		name = it.Kind
	}
	if name == "" {
		return it, rules.Kind{}, false, api.Errorf(api.CodeUsage, "%s has no kind yet, and its kind decides where it goes", it.Ref).
			Hint("say what it is with --kind: the kinds are %s", list(l.Rules.KindNames()))
	}
	k, ok := l.Rules.Kind(name)
	if !ok {
		return it, rules.Kind{}, false, l.Rules.NotAKind(name)
	}
	waits := k.Home == rules.HomeBuffer
	if !waits && !it.Proposed() {
		// Before anything is written: what was said is kept also when the send fails, and a
		// kind that waits for nobody would have ended the waiting by then.
		if err := l.guard(it, guardLeaves); err != nil {
			return it, k, false, err
		}
	}
	if waits {
		if err := l.guardWord(it, k); err != nil {
			return it, k, false, err
		}
	}
	owner, err := oneLine("owner", a.Owner, MaxOwner)
	if err != nil {
		return it, k, false, err
	}
	doneWhen, err := text("done-when", a.DoneWhen, MaxDoneWhen)
	if err != nil {
		return it, k, false, err
	}
	to := strings.TrimSpace(a.To)
	if to != "" {
		if why := rules.CheckTarget(to); why != "" {
			return it, k, false, api.Errorf(api.CodeUsage, "--to %s: a doc is named by its path in the repository, %s", quote(to), why).
				Hint("write it as --to docs/FILE.md, --to docs/FILE.md#Heading for a section of it, or --to docs/FOLDER/ for a file of its own")
		}
	}

	ch := buffer.Change{Kind: &k.Name, Waits: &waits, Holder: holder}
	if owner != "" {
		ch.Owner = &owner
	}
	if doneWhen != "" {
		ch.DoneWhen = &doneWhen
	}
	if to != "" {
		ch.To = &to
	}
	ask = !waits && l.asksFirst(it, k, ch, a)
	if ask && placed {
		return it, k, true, refusePlaced(it, k)
	}
	l.keepWord(it, waits, ask, &ch)
	it, upErr := l.Buffer.Update(ctx, it.ID, ch)
	if upErr != nil {
		return it, k, ask, l.changedSince(upErr)
	}
	return it, k, ask, nil
}

// item is a buffer item as a home takes it.
func (l *Loop) item(it buffer.Item, k rules.Kind, date time.Time) home.Item {
	why := WithoutAdvice(it.Why)
	if it.Answer != "" {
		// An answered question carries its answer home with it.
		why = strings.TrimSpace(why + "\nAnswer: " + it.Answer)
	}
	return home.Item{
		Kind: k.Name, Title: it.Title, Why: why, Owner: it.Owner, Noted: it.NotedAt, Date: l.dayOf(date),
		DoneWhen: it.DoneWhen, NeedsDoneWhen: k.NeedsDoneWhen(), To: it.To, Noticed: l.Noticed(it),
	}
}

// missing turns the parts an item lacks into the usage error that names the flag for each.
func missing(it buffer.Item, parts []string, flag string) *api.Error {
	e := api.Errorf(api.CodeUsage, "%s has no %s, and nothing is kept without it", it.Ref, list(parts))
	for _, part := range parts {
		switch part {
		case home.PartOwner:
			e.Hint("say who answers for it: %s", brand.Cmd("sort", it.Ref, flag, "--owner", "NAME"))
		case home.PartDoneWhen:
			e.Hint("say how to tell that it is done: --done-when TEXT")
		case home.PartKind:
			e.Hint("say what it is: --kind KIND")
		case home.PartReason:
			e.Hint("it was noted without a reason: drop it and note it again with --why")
		}
	}
	return e
}

// Send sends an item to the home of its kind.
func (l *Loop) Send(ctx context.Context, id int64, a SendArgs) (Result, error) {
	partOf, bad := larger(a.PartOf)
	if bad != nil {
		return Result{}, bad
	}
	a.PartOf = partOf
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, buffer.Sent)
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	it, holder, release, err := l.reserve(ctx, id)
	var before *buffer.SortedError
	if errors.As(err, &before) {
		// Another session sorted it in between.
		return l.gone(before.Item, buffer.Sent)
	}
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	defer release()
	it, k, ask, err := l.shape(ctx, it, a, holder, false)
	if err != nil {
		return Result{}, err
	}
	if partOf == "" {
		partOf = it.PartOf
	}
	switch k.Home {
	case rules.HomeBuffer:
		// Its home is the buffer: it stays until a person answers it.
		return Result{Item: it, Waits: true}, nil
	case rules.HomeUndecided:
		return l.stays(it, k), nil
	}

	out := l.item(it, k, a.Date)
	out.PartOf = partOf
	if parts := home.Missing(out); len(parts) > 0 {
		return Result{}, missing(it, parts, "--send")
	}
	if ask {
		return l.propose(ctx, it, k, partOf, holder)
	}
	if k.Home == rules.HomeAgent {
		// From here on the item is this session's to put there, and no other's.
		release()
		if _, err := l.Buffer.Reserve(ctx, id, l.ownHold(), handoffFor); err != nil {
			return Result{}, l.changedSince(err)
		}
		return l.handoff(it, k, partOf, a), nil
	}
	if days := l.otherDays(it, k, a); len(days) > 0 {
		return Result{}, l.whichDay(it, days, a)
	}
	if l.Homes == nil {
		return Result{}, api.Errorf(api.CodeInternal, "no home is set up for the kind %s", k.Name).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	h, err := l.Homes(k)
	if err != nil {
		return Result{}, err
	}
	pointer, err := h.Send(ctx, out)
	if err != nil {
		return Result{}, l.failed(ctx, it, k, home.AsError(err), holder)
	}
	s := buffer.Sorting{Outcome: buffer.Sent, Pointer: string(pointer), At: l.Now, Holder: holder}
	next := l.keepSent(&s, h, out, pointer)
	sorted, err := l.Buffer.Sort(ctx, id, s)
	if err != nil {
		// The home has the item and the buffer does not know it. Saying so is all that
		// is left: a second send would make a second entry.
		return Result{}, api.Errorf(api.CodeInternal, "%s went to %s, and the buffer could not record that: %v", it.Ref, pointer, err).
			Hint("do not send it again: record where it went with %s", brand.Cmd("sort", it.Ref, "--placed", inCommand(string(pointer), "ADDRESS")))
	}
	return Result{Item: sorted, Next: next, Link: l.link(sorted), Back: l.back(ctx, partOf, out.Title, sorted.Pointer, a.Date)}, nil
}

// failed records a send that failed and returns the error a caller reads. The item
// stays in the buffer either way.
func (l *Loop) failed(ctx context.Context, it buffer.Item, k rules.Kind, e *home.Error, holder string) error {
	if len(e.Missing) > 0 {
		return missing(it, e.Missing, "--send")
	}
	msg := flat(e.Message)
	// Best effort: the send has failed already, and its error is the one to report.
	l.Buffer.Update(ctx, it.ID, buffer.Change{Failure: &msg, FailedAt: l.Now, Holder: holder})

	var out *api.Error
	if e.Cause == home.Unreachable {
		out = api.Errorf(api.CodeUnavailable, "the home of %s could not be reached: %s; %s stays in the buffer, marked as failed to send", home.WithArticle(k.Name), msg, it.Ref)
	} else {
		out = api.Errorf(api.CodeConflict, "the home of %s did not take %s: %s; it stays in the buffer", home.WithArticle(k.Name), it.Ref, msg)
	}
	for _, hint := range e.Hints {
		out.Hint("%s", flat(hint))
	}
	if e.Cause == home.Unreachable {
		out.Hint("send it again later; what was said about it is remembered: %s", brand.Cmd("sort", it.Ref, "--send"))
	}
	if a := k.Adapter(); a != nil && a.Open != nil && a.Open(k.Set) != "" && it.To == "" {
		out.Hint("name the doc it belongs in: %s", brand.Cmd("sort", it.Ref, "--send", "--to", "FILE"))
	}
	if len(out.Hints) == 0 {
		out.Hint("%s shows the item as it stands", brand.Cmd("sort"))
	}
	return out
}

// Placed records where the agent itself put an item: one whose home it reaches with its own
// tools, or one it wrote into its home by hand.
func (l *Loop) Placed(ctx context.Context, id int64, where string, a SendArgs) (Result, error) {
	where, err := pointer(where)
	if err != nil {
		return Result{}, err
	}
	partOf, bad := larger(a.PartOf)
	if bad != nil {
		return Result{}, bad
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gonePlaced(it, where)
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}
	before := it
	a.PartOf = partOf
	it, k, _, err := l.shape(ctx, it, a, l.ownHold(), true)
	if err != nil {
		return Result{}, err
	}
	if partOf == "" {
		partOf = it.PartOf
	}
	if k.Home == rules.HomeBuffer {
		return Result{}, api.Errorf(api.CodeUsage, "%s is placed nowhere: it waits in the buffer until a person answers it", home.WithArticle(k.Name)).
			Hint("a person answers it with %s", brand.Cmd("sort", it.Ref, "--answer", `"..."`))
	}
	if parts := home.Missing(l.item(it, k, a.Date)); len(parts) > 0 {
		return Result{}, missing(it, parts, "--placed PATH")
	}
	if l.toRead(k, where) {
		unread, err := l.unread(ctx, id)
		if err != nil {
			return Result{}, err
		}
		if unread {
			res := l.handoff(it, k, partOf, a)
			res.Unread = true
			return res, nil
		}
	}
	if err := l.placedFile(it, where); err != nil {
		return Result{}, err
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{Outcome: buffer.Placed, Pointer: where, At: l.Now, Keep: l.keepUntil(), Trace: l.tracePlaced(where), Holder: l.ownHold()})
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	return Result{Item: sorted, Check: untold(before, it, k, where), Link: l.link(sorted), Back: l.back(ctx, partOf, it.Title, where, a.Date)}, nil
}

// pointer checks the address that an agent records.
func pointer(where string) (string, error) {
	where = strings.TrimSpace(where)
	switch {
	case where == "":
		return "", api.Errorf(api.CodeUsage, "--placed is empty: it says where the item went")
	case strings.ContainsAny(where, "\r\n\t") || !utf8.ValidString(where):
		return "", api.Errorf(api.CodeUsage, "--placed says where the item went in one line: a path or an address")
	case strings.HasSuffix(where, "...") || strings.HasSuffix(where, "…"):
		return "", api.Errorf(api.CodeUsage, "%s is cut short, so nobody could open it, and nothing was recorded", quote(where)).
			Hint("give the whole address, as the tool shows it")
	case utf8.RuneCountInString(where) > MaxPointer:
		return "", api.Errorf(api.CodeUsage, "--placed is longer than %d characters: it is a path or an address, not the item", MaxPointer)
	}
	return where, nil
}

// gonePlaced is gone for an item that is to be recorded as placed: at another address than
// before is a contradiction too.
func (l *Loop) gonePlaced(it buffer.Item, where string) (Result, error) {
	if it.Outcome == buffer.Placed && it.Pointer != where {
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, l.left(it)).
			Hint("if that address is wrong, take it back and record the right one: %s", brand.Cmd("sort", it.Ref, "--undo")).
			Hint("%s lists what is still in the buffer", brand.Cmd("sort"))
	}
	return l.gone(it, buffer.Placed)
}

// placedFile checks a pointer that names a file of the repository: the file has to be
// there. Whatever is no relative path (an address, a path elsewhere) is taken at its word, but
// for the short number of an entry, which says nothing without the tool it belongs to.
func (l *Loop) placedFile(it buffer.Item, where string) error {
	if strings.HasPrefix(where, "#") && shortNumber.MatchString(where) {
		return notAnAddress(it, where)
	}
	file, ok := l.repositoryFile(where)
	if !ok {
		return nil
	}
	_, err := os.Stat(filepath.Join(l.Rules.Root, filepath.FromSlash(file)))
	if errors.Is(err, fs.ErrNotExist) {
		if shortNumber.MatchString(where) {
			return notAnAddress(it, where)
		}
		return api.Errorf(api.CodeNotFound, "there is no file %s in the repository, so the item cannot have gone there", file).
			Hint("put the item in its place first, then record the path of that file, relative to the repository root")
	}
	return nil
}

// shortNumber is how trackers call an entry among themselves: BYC-3, #12, 12, owner/name#12.
var shortNumber = regexp.MustCompile(`^(?:[A-Za-z][A-Za-z0-9_]*-|(?:[\w.-]+/[\w.-]+)?#)?\d+$`)

// notAnAddress is the error for such a number. Some tools answer with nothing else when an entry
// is made, but nobody can open it, and a change could not name the entry in the tool's own form.
func notAnAddress(it buffer.Item, where string) error {
	return api.Errorf(api.CodeUsage, "%s is the number of an entry and not its address, so %s stays in the buffer", where, it.Ref).
		Hint("give the web address of the entry, https://..., which the tool shows when you read %s there; for a file, give its path in the repository", where)
}

// lineOf is the line in a pointer such as docs/ideas.md:12.
var lineOf = regexp.MustCompile(`:\d+$`)

// repositoryFile is the file of the repository that a pointer names, if it names one.
func (l *Loop) repositoryFile(where string) (file string, ok bool) {
	file, _, _ = strings.Cut(where, "#")
	file = lineOf.ReplaceAllString(file, "")
	if strings.Contains(file, "://") || filepath.IsAbs(file) || home.CheckPath(file) != "" || l.Rules.Root == "" {
		return "", false
	}
	return file, true
}

// Answer records what a person answered to an item that waits for one. The item is in
// the buffer as a leftover again, with the answer on it and no kind: the next session
// reads the answer in its brief and sorts it, as the decision or the fact it has become.
func (l *Loop) Answer(ctx context.Context, id int64, answer, by string) (Result, error) {
	answer, err := text("answer", answer, MaxAnswer)
	if err != nil {
		return Result{}, err
	}
	if answer == "" {
		return Result{}, api.Errorf(api.CodeUsage, "the answer is empty")
	}
	by, err = oneLine("owner", by, MaxOwner)
	if err != nil {
		return Result{}, err
	}
	it, getErr := l.get(ctx, id)
	if getErr != nil {
		return Result{}, getErr
	}
	switch {
	case !it.Open():
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", it.Ref, l.left(it)).
			Hint("%s lists what is still in the buffer", brand.Cmd("sort"))
	case !it.Waits:
		return Result{}, api.Errorf(api.CodeUsage, "%s does not wait for an answer: it is a leftover to sort", it.Ref).
			Hint("%s lists the items that wait for a person", brand.Cmd("sort"))
	}
	if err := readable(it); err != nil {
		return Result{}, err
	}
	if by == "" {
		if l.Who.Kind != api.KindPerson {
			// An answer is a person's. A session that passes one on says whose it is.
			return Result{}, refuse(it, ", and the answer has to be a person's")
		}
		by = l.Who.Actor
	}
	none, no := "", false
	ch := buffer.Change{Answer: &answer, Owner: &by, Kind: &none, Waits: &no, Unask: true, Holder: l.ownHold()}
	if it.Prepared {
		ch.Prepared = &no
	}
	it, upErr := l.Buffer.Update(ctx, id, ch)
	if upErr != nil {
		return Result{}, l.changedSince(upErr)
	}
	return Result{Item: it}, nil
}

// Ask is what a session is asked at the end of a turn.
type Ask struct {
	// Sort are the items the session noted and has to sort; Waiting the ones it noted
	// that wait for a person, which it can only pass on.
	Sort    []Entry `json:"sort"`
	Waiting []Entry `json:"waiting"`

	// Proposed are the ones it prepared, which wait for a person's yes.
	Proposed []Entry `json:"proposed,omitempty"`

	// Undecided are the kinds without a home that Sort has items of: a session is told once
	// to put that to the person.
	Undecided []Undecided `json:"undecided,omitempty"`
}

// Empty reports whether there is nothing to ask.
func (a Ask) Empty() bool { return len(a.Sort)+len(a.Waiting)+len(a.Proposed) == 0 }

// Stop is the end of a turn: it returns the items the session noted and has not been
// asked about, and marks them as asked, so that no item is asked about twice. An item whose
// kind has no home is left out when the session was told of that kind before: until the
// person has chosen there is nothing new to say, and the brief lists it.
func (l *Loop) Stop(ctx context.Context) (Ask, error) {
	items, err := l.Buffer.Ask(ctx, l.Who.Session, l.Rules.AskAfter, l.Now)
	if err != nil {
		return Ask{}, err
	}
	raised, err := l.raised(ctx, items)
	if err != nil {
		return Ask{}, err
	}
	ask := Ask{Sort: []Entry{}, Waiting: []Entry{}}
	for _, it := range items {
		if t, ok := l.undecidedOf(it.Kind); ok && raised[t.Words] {
			continue
		}
		switch {
		case it.Proposed():
			ask.Proposed = append(ask.Proposed, l.entry(it))
		case it.Waits:
			ask.Waiting = append(ask.Waiting, l.entry(it))
		default:
			ask.Sort = append(ask.Sort, l.entry(it))
		}
	}
	ask.Undecided = l.undecidedIn(ask.Sort)
	return ask, nil
}

// Shown marks what the caller's session noted as asked about, because the session has just read the
// list by itself. The end of the turn has nothing new to say of it then.
func (l *Loop) Shown(ctx context.Context) error {
	_, err := l.Buffer.Ask(ctx, l.Who.Session, 1, l.Now)
	return err
}

// Mine is what the caller's session noted and what is still there, whether or not it was asked
// about it. It marks nothing.
func (l *Loop) Mine(ctx context.Context) (Ask, error) {
	s, err := l.State(ctx)
	if err != nil {
		return Ask{}, err
	}
	own := func(entries []Entry) []Entry {
		mine := []Entry{}
		for _, e := range entries {
			if e.Session == l.Who.Session {
				mine = append(mine, e)
			}
		}
		// In the order they were noted, as the end of a turn lists them.
		slices.SortFunc(mine, func(a, b Entry) int { return cmp.Compare(a.ID, b.ID) })
		return mine
	}
	ask := Ask{Sort: own(s.Unsorted), Waiting: own(s.Waiting), Proposed: own(s.Proposed)}
	ask.Undecided = l.undecidedIn(ask.Sort)
	return ask, nil
}

// SessionEnd records that the caller's session closed, with what it left in the buffer.
func (l *Loop) SessionEnd(ctx context.Context, reason string) (buffer.End, error) {
	return l.Buffer.EndSession(ctx, buffer.End{Session: l.Who.Session, Actor: l.Who.Actor, Reason: flat(reason), At: l.Now})
}

// oneLine checks a value that is one line by definition.
func oneLine(what, s string, max int) (string, *api.Error) {
	s = strings.TrimSpace(s)
	switch {
	case !utf8.ValidString(s):
		return "", api.Errorf(api.CodeUsage, "the %s is not valid UTF-8 text", what)
	case strings.ContainsAny(s, "\r\n"):
		return "", api.Errorf(api.CodeUsage, "the %s runs over several lines; it is one line", what)
	case utf8.RuneCountInString(s) > max:
		return "", api.Errorf(api.CodeUsage, "the %s is %d characters long; the most is %d", what, utf8.RuneCountInString(s), max)
	}
	return s, nil
}

// text checks a value that may run over several lines.
func text(what, s string, max int) (string, *api.Error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	switch {
	case !utf8.ValidString(s):
		return "", api.Errorf(api.CodeUsage, "the %s is not valid UTF-8 text", what)
	case utf8.RuneCountInString(s) > max:
		return "", api.Errorf(api.CodeUsage, "the %s is %d characters long; the most is %d: the buffer holds leftovers, and a document belongs in a file", what, utf8.RuneCountInString(s), max)
	}
	return s, nil
}

// flat puts a text on one line.
func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

// quote spells a value a caller gave, on one line.
func quote(s string) string { return fmt.Sprintf("%q", s) }

// shellQuote spells a value as an argument of a command line in a hint.
func shellQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", "$", `\$`).Replace(s) + `"`
}

// inCommand spells a value as an argument of a command line that an agent or a person runs. One that
// some shell would read differently is left out, and the word instead stands for it.
func inCommand(s, instead string) string {
	switch {
	case plainWord.MatchString(s):
		return s
	case sameInEveryShell(s):
		return shellQuote(s)
	}
	return instead
}

// plainWord is a value that needs no quotes in any shell.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./#:][A-Za-z0-9_./#:-]*$`)

// list joins words into a phrase: "a", "a and b", "a, b and c".
func list(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}
