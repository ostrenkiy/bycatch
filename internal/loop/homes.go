package loop

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Two kinds of home are not an adapter's. A home that the agent reaches with its own tools
// gets the item from the agent: the loop says what goes where and is told the address. And
// where nobody has chosen a home yet, the item stays in the buffer, which is no failure: what
// is missing is a person's word, so the loop says what to ask and how to record the answer.

// Handoff is what an agent needs to put an item into its home. The item itself, with its
// owner and its done-when, is beside it in the Result.
type Handoff struct {
	Place  string `json:"place"`  // the tool, in the words of the rules file
	Record string `json:"record"` // the command that records where the item went

	// With is what else the entry is to have there, by the rules file: a type, a label.
	With string `json:"with,omitempty"`

	// How is a way to set that.
	How string `json:"how,omitempty"`

	// Check says that the rules are a person's own for every repository, and that the place is one
	// that every repository has: a clone of somebody else's project is not to get their notes.
	Check bool `json:"check,omitempty"`

	// PartOf is the larger item that the entry is to name.
	PartOf string `json:"part_of,omitempty"`

	// Noticed is the line that says where the item was noticed, to stand in the entry too.
	Noticed string `json:"noticed,omitempty"`

	// Mark says that the entry has to be marked as what it is: an idea among tasks looks like
	// work that somebody has promised.
	Mark string `json:"mark,omitempty"`

	// Decided is the day that the entry of a decision has to say, and Names the earlier days that
	// its own words name. Where there are any, the agent finds out which day it was.
	Decided string   `json:"decided,omitempty"`
	Names   []string `json:"names_days,omitempty"`

	// Add is the item as one line, for an entry about the same work that is there already. It is
	// empty for what goes into a file of the repository, such as a rule.
	Add string `json:"add,omitempty"`

	// Line is what to add at the place, for a detail.
	Line string `json:"line,omitempty"`
}

// Undecided says that kinds have no home yet.
type Undecided struct {
	Kinds    []string `json:"kinds"`
	Words    string   `json:"words"`         // the kinds in a sentence
	Question string   `json:"question"`      // what to ask a person
	Record   string   `json:"record"`        // the command that records the answer
	All      string   `json:"all,omitempty"` // the command that records it for all projects of a person's computer
	Look     string   `json:"-"`             // the command that says what the project uses already
	Then     string   `json:"then,omitempty"`
}

func (l *Loop) undecided(t rules.Topic) Undecided {
	return Undecided{Kinds: t.Kinds, Words: t.Words, Question: t.Question(), Record: l.Rules.Record(t), All: l.Rules.RecordForAll(t), Look: brand.Cmd("homes")}
}

// undecidedOf returns the topic of a kind that has no home yet.
func (l *Loop) undecidedOf(kind string) (rules.Topic, bool) {
	if k, ok := l.Rules.Kind(kind); !ok || k.Home != rules.HomeUndecided {
		return rules.Topic{}, false
	}
	for _, t := range l.Rules.Undecided() {
		for _, name := range t.Kinds {
			if name == kind {
				return t, true
			}
		}
	}
	return rules.Topic{}, false
}

// undecidedIn returns the topics without a home that the items are about, each once.
func (l *Loop) undecidedIn(items []Entry) []Undecided {
	var out []Undecided
	seen := map[string]bool{}
	for _, e := range items {
		if t, ok := l.undecidedOf(e.Kind); ok && !seen[t.Words] {
			seen[t.Words] = true
			out = append(out, l.undecided(t))
		}
	}
	return out
}

// stays is the answer to sending an item whose kind has no home yet. What was said about the
// item is kept with it, so the send that follows the choice says only what is missing.
func (l *Loop) stays(it buffer.Item, k rules.Kind) Result {
	t, _ := l.undecidedOf(k.Name)
	u := l.undecided(t)
	then := []string{"sort", it.Ref, "--send"}
	if it.Owner == "" {
		then = append(then, "--owner", "NAME")
	}
	if k.NeedsDoneWhen() && it.DoneWhen == "" {
		then = append(then, "--done-when", "TEXT")
	}
	u.Then = brand.Cmd(then...)
	return Result{Item: it, Undecided: &u}
}

// handoff is the answer to sending an item that the agent puts into its home itself.
func (l *Loop) handoff(it buffer.Item, k rules.Kind, partOf string, a SendArgs) Result {
	place := rules.Shown(k.Place)
	if place == "" {
		place = "the place where " + home.WithArticle(k.Name) + " belongs"
	}
	record := []string{"sort", it.Ref, "--placed", "ADDRESS"}
	// The item has both already. They are repeated because this command is taken as the pattern
	// for the next item, which may have neither.
	if sameInEveryShell(it.Owner) {
		record = append(record, "--owner", shellQuote(it.Owner))
	}
	if k.NeedsDoneWhen() && sameInEveryShell(it.DoneWhen) {
		record = append(record, "--done-when", shellQuote(it.DoneWhen))
	}
	if partOf != "" {
		record = append(record, "--part-of", inCommand(partOf, "PLACE"))
	}
	it.Why = withoutAdvice(it.Why) // the agent copies it word for word
	h := &Handoff{Place: place, With: rules.Shown(k.With), How: k.How, Check: l.Rules.Personal && homes.Each(k.Place), PartOf: partOf, Noticed: Noticed(it), Record: brand.Cmd(record...)}
	if rules.TopicOf(k.Name).Flag != "" {
		h.Add = l.addition(it, a.Date)
		if k.Name == "idea" && !strings.Contains(strings.ToLower(h.With), k.Name) { // it can be in With: a type of that name
			h.Mark = k.Name
		}
	}
	if k.Name == "decision" {
		h.Decided, h.Names = l.dayOf(a.Date).Format(time.DateOnly), l.otherDays(it, k, a)
	}
	return Result{Item: it, Handoff: h}
}

// addition is an item as one line that says all an entry of its own would say.
func (l *Loop) addition(it buffer.Item, date time.Time) string {
	if date.IsZero() {
		date = l.Now
	}
	why := it.Why
	if it.Answer != "" {
		why += " Answer: " + it.Answer
	}
	if it.DoneWhen != "" {
		why += " Done when: " + strings.TrimRight(it.DoneWhen, ". \n") + "."
	}
	return home.MakeDetail(it.Title, why+" Owner: "+it.Owner, date).Line()
}

// sameInEveryShell reports whether a text between double quotes arrives as it is, in PowerShell
// too. One that does not would replace what was said about the item with something else.
func sameInEveryShell(s string) bool {
	return s != "" && !strings.ContainsAny(s, "\"\\`$\r\n“”„")
}

// Reach is a place that the agent reaches with its own tools, and the kinds that go there.
type Reach struct {
	Kinds []string `json:"kinds"`
	Place string   `json:"place,omitempty"`
}

// byAgent returns the places where the agent makes the entries for these items, in the order
// of the kinds. An item that has no kind yet can still become any of the usual ones.
func (l *Loop) byAgent(items []Entry) []Reach {
	has := map[string]bool{}
	for _, e := range items {
		has[e.Kind] = true
	}
	if has[""] {
		for _, t := range rules.Topics {
			for _, name := range t.Kinds {
				has[name] = true
			}
		}
	}
	var out []Reach
	at := map[string]int{}
	for _, k := range l.Rules.Kinds {
		if k.Home != rules.HomeAgent || !has[k.Name] {
			continue
		}
		place := rules.Shown(k.Place)
		i, ok := at[place]
		if !ok {
			i = len(out)
			at[place] = i
			out = append(out, Reach{Place: place})
		}
		out[i].Kinds = append(out[i].Kinds, k.Name)
	}
	return out
}

// toRead reports whether an agent has to have read what an entry says before its address is
// recorded: in a tool that it fills itself, and not in a file of the repository, where an entry
// has a form of its own. A person knows what they wrote.
func (l *Loop) toRead(k rules.Kind, where string) bool {
	if l.person() || k.Home != rules.HomeAgent || rules.TopicOf(k.Name).Flag == "" {
		return false
	}
	_, file := l.repositoryFile(where)
	return !file || shortNumber.MatchString(where)
}

// unread reports whether an item was not handed to this session, or so long ago that the
// session's hold on it has run out. It is then handed over, so the next call finds it read.
func (l *Loop) unread(ctx context.Context, id int64) (bool, error) {
	probe := newKey()
	_, err := l.Buffer.Reserve(ctx, id, probe, reserveFor)
	var held *buffer.ReservedError
	free := err == nil
	if free {
		err = l.Buffer.Release(ctx, id, probe)
	} else if errors.As(err, &held) {
		err = nil // by this session or by another, which the next line tells apart
	}
	if err == nil {
		_, err = l.Buffer.Reserve(ctx, id, l.ownHold(), handoffFor)
	}
	if err != nil {
		return false, changedSince(err)
	}
	return free, nil
}

// untold returns what was first said about an item with the address of its entry. The agent
// made the entry before that, so it may lack it. In a file of the repository, such as the one
// with the rules, an entry has a form of its own.
func untold(before, now buffer.Item, k rules.Kind, where string) []string {
	if k.Home != rules.HomeAgent || !strings.Contains(where, "://") {
		return nil
	}
	var out []string
	if before.Owner == "" && now.Owner != "" {
		out = append(out, "owner: "+now.Owner)
	}
	if before.DoneWhen == "" && now.DoneWhen != "" {
		out = append(out, "done when: "+now.DoneWhen)
	}
	return out
}

// raised returns the topics that the caller's session was asked to put to a person before:
// one of its items that waits for a home was listed at the end of an earlier turn. now are
// the items that are being listed.
func (l *Loop) raised(ctx context.Context, now []buffer.Item) (map[string]bool, error) {
	listed := map[int64]bool{}
	ask := false
	for _, it := range now {
		listed[it.ID] = true
		_, ok := l.undecidedOf(it.Kind)
		ask = ask || ok
	}
	if !ask {
		return nil, nil
	}
	items, err := l.Buffer.List(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, it := range items {
		if it.Session != l.Who.Session || it.AskedAt.IsZero() || listed[it.ID] {
			continue
		}
		if t, ok := l.undecidedOf(it.Kind); ok {
			out[t.Words] = true
		}
	}
	return out, nil
}
