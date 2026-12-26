package cli

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// healthRead is a backlog with what the reader of the report has to know about the reading.
type healthRead struct {
	health.Backlog
	notes []string
}

// healthLoad reads the backlog that a command line names: a list that was brought, the tasks of a
// repository on the loop where its rules file says they are, or a store.
func healthLoad(c *Context, dir, store string) (*healthRead, error) {
	if c.Has("from") {
		if store != "" {
			return nil, usagef("--from brings the list itself, and does not go with --store")
		}
		told, err := healthBrought(c, c.Str("from"))
		if err != nil {
			return nil, err
		}
		// A change that is ready to merge is no item of the backlog: the list is the one that the
		// overview takes too.
		told = slices.DeleteFunc(told, func(t home.Told) bool { return t.Merge })
		return &healthRead{Backlog: *health.FromHome(healthList, c.Str("from"), told, healthNoEnd)}, nil
	}
	// What the repository itself says comes first, then a backlog that lies there, then the rules of
	// the whole computer.
	cfg, cfgErr := c.ConfigAt(dir)
	rules := cfgErr == nil && store == "" && hasRules(cfg)
	if rules && !cfg.Derived {
		return healthHomes(c, cfg)
	}
	adapter, at, err := healthFind(dir, store)
	if err != nil {
		if rules {
			return healthHomes(c, cfg)
		}
		return nil, err
	}
	b, err := adapter.Load(c.Context(), at)
	if err != nil {
		return nil, healthError(err)
	}
	return &healthRead{Backlog: *b}, nil
}

// healthList is what a report calls the store of a list that was brought.
const healthList = "a list"

// healthNoEnd reports whether an item of a list is one that is not asked when it is done: an idea,
// by its kind or by what the tool calls it.
func healthNoEnd(t home.Told) bool {
	return strings.EqualFold(t.Kind, "idea") || strings.EqualFold(t.Type, "idea")
}

// healthHomes reads the kinds that say when they are done: the tasks. What is kept for good, such
// as a decision, is not untouched work. A place that cannot be read gets no score, because a
// score of the rest would read as one of all.
func healthHomes(c *Context, cfg *project.Config) (*healthRead, error) {
	r, err := rulesFor(cfg)
	if err != nil {
		return nil, err
	}
	noEnd := func(t home.Told) bool {
		for _, k := range r.Kinds {
			if !k.NeedsDoneWhen() && t.Kind == k.Name {
				return true
			}
		}
		return false
	}
	var told []home.Told
	var stores, places, notes, seen []string
	for _, k := range r.Kinds {
		spot := k.Home + "\x00" + k.Spot()
		if !k.NeedsDoneWhen() || slices.Contains(seen, spot) {
			continue
		}
		seen = append(seen, spot)
		goes := loopGoes(k)
		a := k.Adapter()
		if a == nil {
			e := api.Errorf(api.CodeConflict, "no score: %s cannot read where a %s goes (%s)", brand.Title, k.Name, goes)
			if k.Home == rules.HomeUndecided {
				return nil, healthBring(e).Hint("%s says how to choose a place for good; the check does not need it", brand.Cmd("init"))
			}
			return nil, healthBring(e)
		}
		h, err := c.app.homes(r)(k)
		if err != nil {
			return nil, healthError(err)
		}
		t, ok := h.(home.Teller)
		if !ok {
			return nil, healthBring(api.Errorf(api.CodeConflict, "no score: %s cannot read %s back", brand.Title, goes))
		}
		items, more, err := t.Tell(c.Context())
		if err != nil {
			e := home.AsError(err)
			out := api.Errorf(api.CodeUnavailable, "no score: %s", flat(e.Message))
			for _, hint := range e.Hints {
				out = out.Hint("%s", hint)
			}
			return nil, healthBring(out)
		}
		told, notes = append(told, items...), append(notes, more...)
		stores, places = append(stores, k.Home), append(places, goes)
	}
	if len(stores) == 0 {
		return nil, healthBring(api.Errorf(api.CodeConflict, "no score: no kind in %s is asked when it is done, so there are no tasks to check", brand.RulesFile()))
	}
	if len(told) == 0 {
		notes = append(notes, "no open item was found there, so the score says nothing")
	}
	return &healthRead{*health.FromHome(strings.Join(stores, ", "), strings.Join(places, ", "), told, noEnd), notes}, nil
}

// healthBring says how to get a result where Bycatch cannot read the tasks itself. Sessions that saw
// only the error gave the check up, though they had the list at hand.
func healthBring(e *api.Error) *api.Error {
	return e.Hint("bring the list that you can read, and run %s: a line of JSON for each open item, such as", brand.Cmd("health", "--from", "FILE")).
		Hint(`  {"place":"#12","title":"…","text":"…","created":"2026-01-31","updated":"2026-02-14","active":true}`)
}

// healthBrought reads a list of open items, a line of JSON for each, as `groom --list` prints them
// and with more about each where the tool it comes from knows it.
func healthBrought(c *Context, name string) ([]home.Told, error) {
	text, err := listText(c, name, "list", "a line of JSON for each item: "+brand.Cmd("health", "--help"))
	if err != nil {
		return nil, err
	}
	out := []home.Told{}
	seen := map[home.Pointer]bool{}
	for i, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		var t struct {
			home.Told
			Place   home.Pointer `json:"place"`
			LookOn  listTime     `json:"look_on"`
			Created listTime     `json:"created"`
			Updated listTime     `json:"updated"`
		}
		if err := json.Unmarshal([]byte(line), &t); err != nil {
			return nil, usagef("line %d is no item: %v", i+1, err).Hint("a date is written as 2026-12-24 or 2026-12-24T09:30:00Z; the form is in %s", brand.Cmd("health", "--help"))
		}
		if t.Place != "" {
			t.Pointer = t.Place
		}
		if t.Pointer == "" || strings.TrimSpace(t.Title) == "" {
			return nil, usagef("line %d has no place or no title", i+1)
		}
		if seen[t.Pointer] {
			return nil, usagef("line %d has the place of an earlier line, %s", i+1, quote(string(t.Pointer)))
		}
		seen[t.Pointer] = true
		t.Told.LookOn, t.Told.Created, t.Told.Updated = t.LookOn.Time, t.Created.Time, t.Updated.Time
		out = append(out, t.Told)
	}
	return out, nil
}

// listTime is a time in a list that an agent brings. Trackers write a day alone where a person set
// only that.
type listTime struct{ time.Time }

func (t *listTime) UnmarshalJSON(b []byte) error {
	if day, err := time.Parse(`"`+time.DateOnly+`"`, string(b)); err == nil {
		t.Time = day
		return nil
	}
	return t.Time.UnmarshalJSON(b)
}

// listText reads a file that an agent wrote, or stdin.
func listText(c *Context, name, what, hint string) (string, error) {
	if name == "-" {
		text := c.stdinText(what)
		return text, c.Err()
	}
	info, err := os.Stat(c.Path(name))
	switch {
	case os.IsNotExist(err):
		return "", api.Errorf(api.CodeNotFound, "there is no file %s", quote(name)).Hint("%s", hint)
	case err != nil || !info.Mode().IsRegular() || info.Size() > listFileMost:
		return "", usagef("%s is no file that can be read as a %s", quote(name), what)
	}
	b, err := os.ReadFile(c.Path(name))
	if err != nil {
		return "", usagef("%s cannot be read: %v", quote(name), err)
	}
	text := strings.TrimPrefix(utf8Text(b), "\ufeff")
	if !utf8.ValidString(text) {
		// Set-Content of Windows PowerShell 5.1 writes the old code page of Windows, and a person
		// would read "Gr\ufffdner".
		at := 1
		for _, line := range strings.Split(text, "\n") {
			if !utf8.ValidString(line) {
				break
			}
			at++
		}
		return "", usagef("%s is not UTF-8 text: line %d has letters in another encoding", quote(name), at).
			Hint("write the file again as UTF-8; in PowerShell with -Encoding utf8, such as Set-Content -Encoding utf8 FILE")
	}
	return text, nil
}

// utf8Text reads UTF-16 too, by the mark at its start: that is what > writes in the PowerShell
// that comes with Windows.
func utf8Text(b []byte) string {
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	default:
		return string(b)
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = order.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units))
}

// listFileMost is the largest list that is read: about 40,000 items.
const listFileMost = 16 << 20
