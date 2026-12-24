package loop

import (
	"bufio"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/rules"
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
)

// Tallied is what a tally says.
type Tallied struct {
	Items   int       // went home since the last grooming, or since it was put off
	Since   time.Time // zero where neither has happened
	Offered time.Time
}

// Home notes an item that went home, Groomed a grooming, Later that a person put it off, and
// Offered that a session was told.
func (t Tally) Home(now time.Time)    { t.add(tallyHome, now, false) }
func (t Tally) Groomed(now time.Time) { t.add(tallyGroomed, now, true) }
func (t Tally) Later(now time.Time)   { t.add(tallyLater, now, true) }
func (t Tally) Offered(now time.Time) { t.add(tallyOffered, now, false) }

func (t Tally) add(what string, now time.Time, anew bool) {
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
	f.WriteString(what + " " + now.UTC().Format(time.RFC3339) + "\n")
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
		at, err := time.Parse(time.RFC3339, when)
		if err != nil {
			continue
		}
		switch what {
		case tallyHome:
			out.Items++
		case tallyGroomed, tallyLater:
			out.Items, out.Since = 0, at
		case tallyOffered:
			out.Offered = at
		}
	}
	return out
}

// GroomDue is why a grooming is worth offering.
type GroomDue struct {
	Items int       `json:"items"`           // went home from this machine, or stand at Place
	Since time.Time `json:"since,omitzero"`  // zero where nothing was groomed yet
	Place string    `json:"place,omitempty"` // a place on this machine that holds them and was never groomed
}

// GroomDue says whether a grooming is worth offering. It counts what went home from this machine,
// whatever the home. Where nothing was groomed yet it also looks at the places in files here,
// because a project can come with a long list. Nothing goes over the network.
func (l *Loop) GroomDue(ctx context.Context, t Tallied) *GroomDue {
	most := l.Rules.OfferAfter
	switch {
	case most <= 0:
		return nil
	case t.Items >= most:
		return &GroomDue{Items: t.Items, Since: t.Since}
	case !t.Since.IsZero() || l.Homes == nil:
		return nil
	}
	for _, k := range l.adapters() {
		if a := k.Adapter(); a.Program != nil || a.Network {
			continue
		}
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
	return nil
}
