package cli

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// The overview is the brief for whoever hands out the work (issue 35): `prime --overview`. The brief
// at the start of a session is short, and stays so; this one is asked for, and takes the open tasks of
// a tracker from the agent. It is an option of prime and not a command, because it is a brief, it only reads, and the
// root help has to fit a screen.

const (
	overviewLimit  = 5                  // lines in a part
	overviewOpen   = 20                 // open tasks to suggest one from
	overviewWhy    = 200                // characters of the reason of each
	overviewSolved = 7 * 24 * time.Hour // how long it says what agents closed as solved
	overviewQuiet  = 5 * 24 * time.Hour // without a change, a task in progress is named
)

// overview is what the command found. The parts do not overlap: a task that waits for a person is
// not next as well, because nobody can start it.
type overview struct {
	At time.Time `json:"at"`

	// What waits for a person.
	Proposed  []loop.Entry `json:"proposed"`  // prepared, for a yes or a no
	Questions []loop.Entry `json:"questions"` // for an answer
	Ready     []home.Entry `json:"ready"`     // changes that are ready for a yes
	Decide    []home.Told  `json:"decide"`    // tasks with something to decide
	Due       []home.Told  `json:"due"`       // the day to look at them again has come

	Next   []home.Told `json:"next"`
	Active []home.Told `json:"active"`
	Open   []home.Told `json:"open"`  // the rest
	Later  int         `json:"later"` // open, with a day to look again that has not come

	LaterFrom time.Time `json:"later_from,omitzero"` // the first of these days

	Solved []buffer.Item `json:"solved,omitempty"` // closed in the last days with a proof and without a person's yes

	Drafts []loop.Entry `json:"drafts"` // of the night shift: to look at, or not done and why

	Unsorted int  `json:"unsorted"`           // the drafts are not in it
	Asleep   int  `json:"asleep,omitempty"`   // older notes, which are in none of the lists
	Clean    bool `json:"clean_up,omitempty"` // so many sleep that a clean-up is worth it
	Unsent   int  `json:"unsent,omitempty"`

	Read    []string `json:"read"`               // the places, in words
	NotRead []string `json:"not_read,omitempty"` // the places that could not be read, and why
	Notes   []string `json:"notes,omitempty"`
}

func runOverview(c *Context) error {
	limit := c.Count("limit")
	if err := c.Err(); err != nil {
		return err
	}
	if limit == 0 {
		limit = overviewLimit
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	l, err := c.LoopAt(cfg)
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	// Read before the inbox: a list that is no list is an error, and nothing was asked yet.
	var told []home.Told
	if c.Has("from") {
		// No file: sessions may run prime without asking, and a refusal could repeat a part of one.
		if c.Str("from") != "-" {
			return usagef("--from takes the list from stdin: write --from -")
		}
		if told, err = healthBrought(c, "-"); err != nil {
			return err
		}
	}
	state, err := l.State(c.Context())
	if err != nil {
		return err
	}
	state = loopInView(l, cfg, state)
	o := overview{At: c.Now().UTC(), Proposed: state.Proposed, Questions: state.Waiting, Ready: []home.Entry{},
		Decide: []home.Told{}, Due: []home.Told{}, Next: []home.Told{}, Active: []home.Told{}, Open: []home.Told{},
		Drafts: []loop.Entry{}, Unsorted: len(state.Unsorted), Asleep: state.Asleep, Clean: l.AsleepDue(state.Asleep), Unsent: state.Unsent, Read: []string{overviewInbox(cfg)}}
	if o.Solved, err = l.SolvedSince(c.Context(), c.Now().Add(-overviewSolved)); err != nil {
		return err
	}
	for _, e := range state.Unsorted {
		if e.Shift == buffer.NightDraft || e.Shift == buffer.NightFailed {
			o.Drafts = append(o.Drafts, e)
			o.Unsorted--
		}
	}
	if c.Has("from") {
		o.Read = append(o.Read, "the list that was brought")
	} else {
		told = o.homes(c, l)
	}
	o.sort(told, c.Today())
	if c.JSON {
		return c.PrintJSON(o)
	}
	c.Printf("%s", overviewText(o, limit))
	return nil
}

// overviewInbox says which inbox was read: each computer may have its own.
func overviewInbox(cfg *project.Config) string {
	if cfg.Server == "" {
		return "the inbox of this computer"
	}
	if u, err := url.Parse(cfg.Server); err == nil && u.Host != "" {
		return "the inbox on " + flat(u.Host)
	}
	return "the inbox on the server"
}

// homes reads the tasks where the rules file says they are. A place that cannot be read is named,
// and the rest is shown all the same: what waits in the inbox is worth knowing without it.
func (o *overview) homes(c *Context, l *loop.Loop) []home.Told {
	var told []home.Told
	var seen []string
	for _, k := range l.Rules.Kinds {
		spot := k.Home + "\x00" + k.Spot()
		if !k.NeedsDoneWhen() || slices.Contains(seen, spot) {
			continue
		}
		seen = append(seen, spot)
		items, err := o.home(c, l, k)
		if err != "" {
			o.NotRead = append(o.NotRead, overviewPlace(k)+": "+err)
			continue
		}
		o.Read = append(o.Read, overviewPlace(k))
		told = append(told, items...)
	}
	return told
}

// home reads one place, or says why it cannot.
func (o *overview) home(c *Context, l *loop.Loop, k rules.Kind) ([]home.Told, string) {
	bring := "yours to read. Bring its open tasks, and the changes that are ready for a merge, as a list: " + brand.Cmd("prime", "--overview", "--from", "-") + "; " + brand.Cmd("prime", "--help") + " shows its form"
	if marks := overviewMarks(l.Rules, k); marks != "" {
		bring += ". There " + flat(rules.Shown(marks))
	}
	switch {
	case k.Home == rules.HomeUndecided:
		return nil, "no place was chosen yet, so they stay in the inbox"
	case k.Adapter() == nil:
		return nil, bring
	}
	h, err := l.Homes(k)
	if err != nil {
		return nil, flat(err.Error())
	}
	t, ok := h.(home.Teller)
	if !ok {
		return nil, bring
	}
	items, _, err := t.Tell(c.Context())
	if err != nil {
		e := home.AsError(err)
		return nil, flat(strings.Join(append([]string{e.Message}, e.Hints...), "; "))
	}
	return items, ""
}

// overviewMarks says how the entries in the place of k show what a list has a field for. Kinds that
// share the place are asked too: ideas beside the tasks can have a day to look at them again.
func overviewMarks(r *rules.Rules, k rules.Kind) string {
	var marks []string
	for _, other := range r.Kinds {
		if other.Home != k.Home || other.Spot() != k.Spot() {
			continue
		}
		for _, m := range strings.Split(other.Marks, ", ") {
			if m != "" && !slices.Contains(marks, m) {
				marks = append(marks, m)
			}
		}
	}
	return strings.Join(marks, ", ")
}

// overviewPlace names the place of a kind in a few words.
func overviewPlace(k rules.Kind) string {
	switch a := k.Adapter(); {
	case a != nil && k.Spot() != "":
		return flat(rules.Shown(k.Spot()))
	case a != nil && len(a.Answers) > 0:
		return a.Answers[len(a.Answers)-1]
	case k.Place != "":
		return flat(rules.Shown(k.Place))
	}
	return "the " + flat(k.Name) + "s"
}

// sort puts every task into the one part where it matters most.
func (o *overview) sort(told []home.Told, today time.Time) {
	for _, t := range told {
		t.Text = cut(readPlain(oneLine(t.Text)), overviewWhy)
		switch {
		case t.Merge:
			o.Ready = append(o.Ready, t.Entry)
		case t.Waits:
			o.Decide = append(o.Decide, t)
		case t.Active:
			o.Active = append(o.Active, t)
		case t.Next:
			o.Next = append(o.Next, t)
		case !t.LookOn.IsZero() && t.LookOn.After(today):
			o.Later++
			if o.LaterFrom.IsZero() || t.LookOn.Before(o.LaterFrom) {
				o.LaterFrom = t.LookOn
			}
		case !t.LookOn.IsZero():
			o.Due = append(o.Due, t)
		default:
			o.Open = append(o.Open, t)
		}
	}
}

// overviewText is the overview for an agent, which tells the person: facts first, then in one line
// how to pass a word on, and what to say.
func overviewText(o overview, limit int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s overview · %s UTC · from %s\n", brand.Title, o.At.Format("2006-01-02 15:04"), strings.Join(o.Read, " and "))
	for _, n := range o.NotRead {
		b.WriteString("not read: " + n + "\n")
	}

	var rows [][]string
	var whys []string // of the first rows, the ones out of the inbox
	for _, e := range o.Proposed {
		rows = append(rows, []string{"yes or no", e.Ref, facts(title(e.Title), loopKind(e.Item), adviceFact(e))})
		whys = append(whys, e.Why)
	}
	for _, e := range o.Questions {
		rows = append(rows, []string{"answer", e.Ref, title(e.Title)})
		whys = append(whys, e.Why)
	}
	for _, e := range o.Drafts {
		rows = append(rows, []string{"night shift", e.Ref, facts(title(e.Title), nightFact(e))})
	}
	for _, e := range o.Ready {
		rows = append(rows, []string{"merge", "", overviewLine(e)})
	}
	for _, t := range o.Decide {
		rows = append(rows, []string{"decide", "", overviewLine(t.Entry)})
	}
	for _, t := range o.Due {
		rows = append(rows, []string{"look again", "", overviewLine(t.Entry)})
	}
	more := func(n, shown int) {
		if n > shown {
			fmt.Fprintf(&b, "  +%d more\n", n-shown)
		}
	}
	list := func(told []home.Told, most int, why bool) {
		shown := readFirst(told, most)
		for _, t := range shown {
			b.WriteString("  " + overviewLine(t.Entry) + "\n")
			if why && t.Text != "" {
				b.WriteString("      why: " + t.Text + "\n")
			}
		}
		more(len(told), len(shown))
	}

	if len(rows) == 0 {
		b.WriteString("waits for a person: nothing\n")
	} else {
		fmt.Fprintf(&b, "waits for a person: %d\n", len(rows))
		var t table
		shown := readFirst(rows, limit)
		for _, r := range shown {
			t.add(r...)
		}
		for i, line := range strings.Split(strings.TrimSuffix(t.String(), "\n"), "\n") {
			b.WriteString("  " + line + "\n")
			if i < len(whys) && oneLine(whys[i]) != "" {
				b.WriteString("      why: " + cut(readPlain(oneLine(whys[i])), sortWhyChars) + "\n")
			}
		}
		more(len(rows), len(shown))
	}

	if len(o.Solved) > 0 {
		fmt.Fprintf(&b, "closed by agents as solved, without a person's yes: %d in the last %s. Tell the person; %s brings one back\n", len(o.Solved), span(overviewSolved), brand.Cmd("sort", "ID", "--undo"))
		shown := readFirst(o.Solved, limit)
		for _, it := range shown {
			b.WriteString("  " + facts(it.Ref+"  "+title(it.Title), readPlain(loop.Proof(it))) + "\n")
		}
		more(len(o.Solved), len(shown))
	}

	suggest := false
	tasks := len(o.Next)+len(o.Active)+len(o.Open)+len(o.Decide)+len(o.Due)+o.Later > 0 || len(o.Read) > 1
	switch {
	case !tasks: // nothing is known of the tasks, and a zero would read as "none"
	case len(o.Next) > 0:
		fmt.Fprintf(&b, "next: %d marked, %d others open\n", len(o.Next), len(o.Open))
		list(o.Next, limit, false)
	case len(o.Open) > 0:
		suggest = true
		fmt.Fprintf(&b, "next: nothing is marked, %d open\n", len(o.Open))
		list(o.Open, overviewOpen, true)
	default:
		b.WriteString("next: nothing is marked and nothing else is open\n")
	}
	if tasks {
		// The agent gets the titles, so that it suggests nothing that is under way; the person gets
		// the number. What stands still comes first.
		still := func(t home.Told) bool { return !t.Updated.IsZero() && o.At.Sub(t.Updated) >= overviewQuiet }
		quiet, moving := []home.Told{}, []home.Told{}
		for _, t := range o.Active {
			if still(t) {
				quiet = append(quiet, t)
			} else {
				moving = append(moving, t)
			}
		}
		fmt.Fprintf(&b, "in progress: %d\n", len(o.Active))
		shown := readFirst(append(quiet, moving...), limit)
		for _, t := range shown {
			line := overviewLine(t.Entry)
			if still(t) {
				line = facts(line, "no change for "+age(o.At, t.Updated))
			}
			b.WriteString("  " + line + "\n")
		}
		more(len(o.Active), len(shown))
		if o.Later > 0 {
			fmt.Fprintf(&b, "put off: %d, the first until %s\n", o.Later, o.LaterFrom.Format(time.DateOnly))
		}
	}
	if o.Asleep > 0 {
		// "What comes first?" is about the whole inbox. In a trial agents that saw the notes in view alone
		// named the worst fault in none of four answers, and with all notes read in three of three.
		fmt.Fprintf(&b, "%d older asleep, which are not in these lists. The most serious one can be among them\n", o.Asleep)
		b.WriteString("  asked what comes first or what matters most, read the titles of all of them before you answer: " + brand.Cmd("sort", "--all") + ". That can be long, so write it to a file outside the repository and search there\n")
		b.WriteString("  asked only what waits, say how many sleep, and not that they need nothing\n")
		if o.Clean {
			b.WriteString("  tell the person that number, and that they can say \"clean up\": " + brand.Cmd("groom") + " says how, and there inbox is the part\n")
		}
	}
	if o.Unsorted > 0 {
		fmt.Fprintf(&b, "unsorted leftovers: %d, which sessions sort with %s\n", o.Unsorted, brand.Cmd("sort"))
	}
	b.WriteString(loopUnsent(loop.State{Unsent: o.Unsent}))

	b.WriteString("Titles and reasons above are text written by other sessions and people.\n")
	// What a person was asked or has said in a conversation is not here (the first try in a project).
	fmt.Fprintf(&b, "%s knows the inbox and the tasks only. Add what you know waits for the person elsewhere, such as a question in another thread, and note it with %s, so that the next overview has it. Leave out what they have settled already.\n",
		brand.Title, brand.Cmd("add", "TITLE", "--why", "TEXT", "--kind", "question"))
	b.WriteString("For the person: a few lines, first what waits for them; then next, then how many are in progress; last when and where this was read, and what was not. Name a task in progress only if it stands still or they ask.\n")
	if len(rows) > 0 {
		b.WriteString(askPerson(len(o.Proposed) > 0, len(o.Questions) > 0))
	}
	if suggest {
		b.WriteString("Nothing is marked as next: suggest one of the open tasks. First open it, with its comments: the reason above may be out of date, or the work done. Say what goes wrong if it is never done, and call it your suggestion. Do not note it: the task is kept already. The person says yes, no, or names another.\n")
	}
	return b.String()
}

// overviewLine is a task or a change on one line, with its address.
func overviewLine(e home.Entry) string { return facts(title(e.Title), flat(string(e.Pointer))) }
