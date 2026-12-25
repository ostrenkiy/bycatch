package loop

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Tally counts, for one project on this machine, what went home since its places were last
// groomed. It is a list of lines that only grows, so that sessions side by side lose no count,
// and it is started anew by a grooming. No title and no address is in it. A tally that cannot be
// read or written counts nothing: it only ever leads to an offer.
type Tally struct{ File string }

// What a line of the tally says, before its time.
const (
	tallyHome    = "home"    // an item went home
	tallyGroomed = "groomed" // the places were groomed, and it added up
	tallyLater   = "later"   // a person put it off
	tallyOffered = "offered" // a session was told to offer it
	tallyRan     = "ran"     // a scheduled run asked whether there is something to do

	tallyAsleep   = "asleep"   // follows the time of an offer that was about sleeping notes
	tallyPrepared = "prepared" // a proposal waits in the inbox; its item follows the time
)

// Tallied is what a tally says.
type Tallied struct {
	Items   int       // went home since the last grooming, or since it was put off
	Since   time.Time // zero where neither has happened
	Offered time.Time
	Offers  int // on how many days it was offered since

	// Asleep is the first of the offers to clean up the notes that sleep, in the round that is on,
	// and AsleepOffers on how many days it was made in that round.
	Asleep       time.Time
	AsleepOffers int

	Ran      time.Time
	Prepared time.Time // the last proposal, and the item that asks a person about it
	Proposal string
}

// Home notes an item that went home, Groomed a grooming, Later that a person put it off, and
// Offered that a session was told.
func (t Tally) Home(now time.Time)    { t.add(tallyHome, now, false) }
func (t Tally) Groomed(now time.Time) { t.add(tallyGroomed, now, true) }
func (t Tally) Later(now time.Time)   { t.add(tallyLater, now, false) } // a proposal still waits
func (t Tally) Offered(now time.Time) { t.add(tallyOffered, now, false) }

// AsleepOffered is Offered, for the notes that sleep.
func (t Tally) AsleepOffered(now time.Time) { t.line(tallyOffered, now, " "+tallyAsleep, false) }

// Ran notes that a scheduled run asked, and Prepared the item of a proposal.
func (t Tally) Ran(now time.Time) { t.add(tallyRan, now, false) }
func (t Tally) Prepared(now time.Time, ref string) {
	t.line(tallyPrepared, now, " "+ref, false)
}

func (t Tally) add(what string, now time.Time, anew bool) { t.line(what, now, "", anew) }

func (t Tally) line(what string, now time.Time, more string, anew bool) {
	if t.File == "" {
		return
	}
	flags := os.O_WRONLY | os.O_CREATE | os.O_APPEND
	if anew {
		flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	}
	if os.MkdirAll(filepath.Dir(t.File), 0o700) != nil {
		return
	}
	f, err := os.OpenFile(t.File, flags, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.WriteString(what + " " + now.UTC().Format(time.RFC3339) + more + "\n")
}

// Read adds the lines up.
func (t Tally) Read() (out Tallied) {
	if t.File == "" {
		return out
	}
	f, err := os.Open(t.File)
	if err != nil {
		return out
	}
	defer f.Close()
	for lines := bufio.NewScanner(f); lines.Scan(); {
		what, when, _ := strings.Cut(lines.Text(), " ")
		when, more, _ := strings.Cut(when, " ")
		at, err := time.Parse(time.RFC3339, when)
		if err != nil {
			continue
		}
		switch what {
		case tallyHome:
			out.Items++
		case tallyGroomed, tallyLater:
			out.Items, out.Since, out.Offered, out.Offers = 0, at, time.Time{}, 0
		case tallyOffered:
			out.Offered = at
			switch {
			case more != tallyAsleep:
				out.Offers++
			case at.Sub(out.Asleep) >= asleepRest:
				out.Asleep, out.AsleepOffers = at, 1
			default:
				out.AsleepOffers++
			}
		case tallyRan:
			out.Ran = at
		case tallyPrepared:
			out.Prepared, out.Proposal = at, more
		}
	}
	return out
}

// Notes that sleep ask for nothing, so a full inbox looks tidy. The offer to clean it up is what
// brings it up again: on asleepDays days at most, and then not for asleepRest. A clean-up and a
// person's "later" start the rest too.
const (
	asleepDays = 2
	asleepRest = 14 * 24 * time.Hour
)

// AsleepDue reports whether that many sleeping notes are worth a clean-up at all. The number is the
// one of the rules file for items that went home.
func (l *Loop) AsleepDue(asleep int) bool {
	return l.Rules.OfferAfter > 0 && asleep >= l.Rules.OfferAfter
}

func (l *Loop) asleepDue(t Tallied, asleep int) bool {
	return l.AsleepDue(asleep) && l.Now.Sub(t.Since) >= asleepRest &&
		(l.Now.Sub(t.Asleep) >= asleepRest || t.AsleepOffers < asleepDays)
}

// GroomDue is why a grooming is worth offering.
type GroomDue struct {
	Items  int       `json:"items"`            // went home from this machine, or stand at Place
	Since  time.Time `json:"since,omitzero"`   // zero where nothing was groomed yet
	Asleep int       `json:"asleep,omitempty"` // so many notes sleep in the inbox; nothing else is set then
	Place  string    `json:"place,omitempty"`  // a place on this machine that holds them and was never groomed

	// Look is a place that only the agent can read, such as a tracker, and that was never groomed.
	// How much stands there is not known, so the agent counts first: From is how many are worth it.
	Look string `json:"look,omitempty"`
	From int    `json:"from,omitempty"`
}

// lookMost is on how many days a session is asked to count what stands in a place that only an
// agent can read. Where it cannot, or does not do it, more asking does not help.
const lookMost = 3

// GroomDue says whether a grooming is worth offering. It counts what went home from this machine,
// whatever the home. Where nothing was groomed yet it also looks at the places in files here,
// because a project can come with a long list; for tasks in a tool that only the agent reads, it
// asks the agent to count. Notes that sleep in the inbox come first: nothing else speaks for them.
// asleep is how many do. Nothing goes over the network from here.
func (l *Loop) GroomDue(ctx context.Context, t Tallied, asleep int) *GroomDue {
	// Where a scheduled run comes by, nobody needs to offer it. When it has not come for twice
	// its period, the schedule is gone or its machine is off, and the offer is back.
	if l.Rules.Every > 0 && l.Now.Sub(t.Ran) < 2*l.Rules.Every {
		return nil
	}
	if l.asleepDue(t, asleep) {
		return &GroomDue{Asleep: asleep}
	}
	due := l.groomDue(ctx, t, l.Rules.OfferAfter)
	if due != nil && due.Look != "" && t.Offers >= lookMost {
		return nil
	}
	return due
}

func (l *Loop) groomDue(ctx context.Context, t Tallied, most int) *GroomDue {
	switch {
	case most <= 0:
		return nil
	case t.Items >= most:
		return &GroomDue{Items: t.Items, Since: t.Since}
	case !t.Since.IsZero() || l.Homes == nil:
		return nil
	}
	for _, k := range l.adapters() {
		h, err := l.Homes(k)
		if err != nil {
			continue
		}
		r, ok := h.(home.Reader)
		if !ok {
			continue
		}
		if entries, err := r.Entries(ctx); err == nil && len(entries) >= most {
			set := home.Settings{}
			for key, v := range k.Set {
				set[key] = rules.Shown(v)
			}
			return &GroomDue{Items: len(entries), Place: flat(k.Adapter().Goes(set))}
		}
	}
	// The tasks of most teams stand in a tracker. Only they are asked about: a long list of
	// decisions is no sign that something is to be cleaned up.
	for _, k := range l.Rules.Kinds {
		if k.NeedsDoneWhen() && k.Home == rules.HomeAgent && k.Place != "" {
			return &GroomDue{Look: flat(k.Place), From: most}
		}
	}
	return nil
}

// scheduledAfter is after how many items a scheduled run prepares a grooming, where the rules
// file offers none: a run that finds little to do costs more than it brings.
const scheduledAfter = 20

// Skip says why a scheduled run has nothing to do, or "" when it is to prepare a grooming.
func (l *Loop) Skip(ctx context.Context, t Tallied) (string, error) {
	every := l.Rules.Every
	if every <= 0 {
		return "a grooming on a schedule is switched off in this project; the schedule in the app can go", nil
	}
	if t.Proposal != "" {
		items, err := l.Buffer.List(ctx)
		if err != nil {
			return "", err
		}
		for _, it := range items {
			if it.Ref == t.Proposal {
				return "the proposal of " + t.Prepared.Format(time.DateOnly) + " (" + it.Ref + ") is not settled yet", nil
			}
		}
	}
	last := t.Since
	if t.Prepared.After(last) {
		last = t.Prepared
	}
	// An app starts its run at the same hour, and the last one took some minutes. Without some
	// slack a run every week would find six days and 23 hours, and only work every other time.
	slack := min(every/4, 24*time.Hour)
	if since := l.Now.Sub(last); !last.IsZero() && since < every-slack {
		return "the last one was on " + last.Format(time.DateOnly) + ", and the next is due on " + last.Add(every).Format(time.DateOnly), nil
	}
	most := l.Rules.OfferAfter
	if most <= 0 {
		most = scheduledAfter
	}
	if l.groomDue(ctx, t, most) == nil {
		// What sleeps is a reason too. The run has nobody to nag: it prepares one proposal.
		s, err := l.State(ctx)
		if err != nil {
			return "", err
		}
		if l.InView(s).Asleep >= most {
			return "", nil
		}
		return "fewer than " + strconv.Itoa(most) + " items came in since the last one", nil
	}
	return "", nil
}

// Prepare leaves a proposal in the inbox as a question for a person. Nothing else happens until
// they answer.
func (l *Loop) Prepare(ctx context.Context, title, proposal string) (Noted, error) {
	for _, k := range l.Rules.Kinds {
		if k.Home == rules.HomeBuffer {
			return l.Note(ctx, NoteArgs{Title: title, Why: proposal, Kind: k.Name})
		}
	}
	return Noted{}, api.Errorf(api.CodeConflict, "no kind in %s waits for a person, so a proposal has no place to wait", brand.RulesFile()).
		Hint("give a kind home = %q, as [kinds.question] has it in a new project", rules.HomeBuffer)
}
