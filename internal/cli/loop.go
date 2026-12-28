package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/watch"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A leftover is noted in a buffer on this machine and sorted from there (see package loop).
// With a server configured the buffer is the one on that server (package inbox), and only what
// has not reached it lies here.
//
// A repository is on the loop while the rules file is in its root, next to the project
// file.

// Loop returns the loop of the repository the command runs in, or nil when it is not
// on the loop. A configuration that does not resolve also gives nil: the command then
// goes its usual way and reports that in its own words and its own order.
func (c *Context) Loop() (*loop.Loop, error) {
	cfg, err := c.Config()
	if err != nil {
		return nil, nil
	}
	return c.LoopAt(cfg)
}

// LoopAt is Loop for a configuration of the caller's own making: the harness hook, which
// is told its directory and its session on stdin.
//
// The same rule lets a repository use the inbox as the store, here and on a server
// (project.Allowed). Where nobody has let it in, a note still finds a place to wait. Nothing is
// opened yet: the buffer opens its file when a call first needs it, and only a note creates it.
func (c *Context) LoopAt(cfg *project.Config) (*loop.Loop, error) {
	if cfg == nil || cfg.Server == "" && cfg.DataDir == "" {
		return nil, nil
	}
	r, err := rulesFor(cfg)
	if err != nil || r == nil {
		return nil, err
	}
	buf, err := c.loopBuffer(cfg)
	if refused(err) && c.Cmd.Name == "add" && !cfg.Off() {
		if dir, dirErr := heldDir(cfg); dirErr == nil && dir != "" {
			buf, err = inbox.Held(dir, err), nil
		}
	}
	if err != nil {
		return nil, err
	}
	c.buffers = append(c.buffers, buf)
	return &loop.Loop{Rules: r, Buffer: buf, Homes: c.app.homes(r), Files: watch.Files{Root: r.Root}, Who: cfg.Meta, Now: c.Now(), Zone: c.zone()}, nil
}

// inboxTimeout bounds one call to the inbox on a server: a session waits for a line of text.
const inboxTimeout = 15 * time.Second

// loopBuffer is the buffer that a configuration names: on a server, or in a file here.
func (c *Context) loopBuffer(cfg *project.Config) (buffer.Buffer, error) {
	if cfg.Server == "" {
		if err := cfg.Allowed(); err != nil {
			return nil, api.AsError(err)
		}
		return buffer.Open(loopBufferPath(cfg)), nil
	}
	line, err := c.Client(cfg)
	if err != nil {
		return nil, err
	}
	if h, ok := line.(*client.HTTP); ok {
		h.SetTimeout(inboxTimeout)
	}
	dir := "" // no place on this machine for a note that has to wait: then it fails instead
	if cfg.DataDir != "" {
		dir = inbox.Dir(project.StoreDir(cfg.DataDir, cfg.Project), cfg.Server)
	}
	return inbox.Shared(line, dir), nil
}

// loopBufferPath is where a project's buffer lies: beside its store.
func loopBufferPath(cfg *project.Config) string {
	return buffer.Path(project.StoreDir(cfg.DataDir, cfg.Project))
}

// loopTally is the count of what went home from this machine, beside the store of the project.
// Without a place on this machine it counts nothing.
func loopTally(cfg *project.Config) loop.Tally {
	if cfg == nil || cfg.DataDir == "" {
		return loop.Tally{}
	}
	return loop.Tally{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "groom.log")}
}

// loopAsked is the list of the sessions on this machine that were asked what they told the person.
func loopAsked(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "asked.log")}
}

// loopReminded remembers how large the record of a session was when it was reminded last (hook_remind.go).
func loopReminded(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "reminded.log")}
}

// loopOldTasks is the list of the old tasks that sessions on this machine were given to check.
func loopOldTasks(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "old-tasks.log")}
}

// loopHanded remembers when a session got the question about what would be lost, and how large its record was
// then (hook_hand.go).
func loopHanded(cfg *project.Config) loop.Asked {
	return loop.Asked{File: filepath.Join(project.StoreDir(cfg.DataDir, cfg.Project), "handed.log")}
}

// closeBuffers releases every buffer the command opened.
func (c *Context) closeBuffers() {
	fmt.Fprint(c.Stderr, c.loopCopied())
	for _, b := range c.buffers {
		b.Close()
	}
	c.buffers = nil
}

// homes returns the adapters for a repository's rules.
func (a *App) homes(r *rules.Rules) loop.Homes {
	if a.Homes != nil {
		return a.Homes(r)
	}
	return func(k rules.Kind) (home.Home, error) {
		if adapter := k.Adapter(); adapter != nil {
			return adapter.New(home.Place{Root: r.Root, Set: k.Set}), nil
		}
		return nil, api.Errorf(api.CodeInternal, "the home %s has no adapter", k.Home).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
}

// Today is the calendar day of this invocation where the session runs: the day a person
// there would write. It is the date an item gets when it is sent home. Every time the
// command line prints is UTC and says so; a bare date in a doc says nothing of the kind,
// and for somebody working past midnight east of Greenwich the UTC day is yesterday.
// The value is that day at midnight UTC, which a home prints as the day alone.
func (c *Context) Today() time.Time {
	y, m, d := c.Now().In(c.zone()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Day is the calendar day of a moment where the session runs, for a day that is written
// without a time.
func (c *Context) Day(at time.Time) string { return at.In(c.zone()).Format(time.DateOnly) }

func (c *Context) zone() *time.Location {
	if c.app.Zone != nil {
		return c.app.Zone
	}
	return time.Local
}

// ---------------------------------------------------------------------------------------
// Text shapes
// ---------------------------------------------------------------------------------------

// loopAge is how long an item has been in the buffer, in its largest unit.
func loopAge(e loop.Entry) string { return age(time.Unix(e.AgeSeconds, 0), time.Unix(0, 0)) }

// loopKind is an item's kind in a list, or the words that say it has none yet.
func loopKind(it buffer.Item) string {
	if it.Kind == "" {
		return "no kind yet"
	}
	return loopKindName(it.Kind)
}

// loopKindName is a kind as an item says it. That is a word of the rules file when Bycatch wrote
// it; in a shared inbox others write too, so it cannot run on.
func loopKindName(kind string) string { return cut(readPlain(kind), 30) }

// loopCells is one item as the cells of one line: `B-3  5d  task  "title"`, with what
// else is to be said about it at the end.
func loopCells(e loop.Entry, more ...string) []string {
	cells := []string{e.Ref, loopAge(e), loopKind(e.Item), title(e.Title)}
	if tail := facts(more...); tail != "" {
		cells = append(cells, tail)
	}
	return cells
}

// loopFacts is what a list says about an item beyond its line: that it is past the age
// limit, and that a send of it failed.
func loopFacts(e loop.Entry, limit time.Duration) []string {
	var out []string
	if e.Stale {
		out = append(out, "past the limit of "+span(limit))
	}
	if e.Failure != "" {
		out = append(out, "send failed")
	}
	if e.Answer != "" {
		out = append(out, "answered")
	}
	if e.Approved != "" {
		out = append(out, "approved by "+cut(readPlain(e.Approved), 30)+", to be sent")
	}
	if e.Back != "" {
		out = append(out, "came back")
	}
	if n := nightLeft(e.Item); n != "" {
		out = append(out, cut(n, 90))
	}
	if a := adviceFact(e); a != "" {
		out = append(out, a)
	}
	return out
}

// loopHeader is the first line of every list of the buffer: what it is, and the counts.
func loopHeader(s loop.State) string {
	unsorted := fmt.Sprintf("%d unsorted", len(s.Unsorted))
	if s.Stale > 0 {
		unsorted += fmt.Sprintf(", %d past the limit of %s", s.Stale, span(s.AgeLimit()))
	}
	parts := []string{brand.Title + " leftovers", unsorted, fmt.Sprintf("%d waiting for a person", len(s.Waiting)+len(s.Proposed))}
	if s.Asleep > 0 {
		parts = append(parts, loopAsleep(s.Asleep))
	}
	return facts(parts...)
}

// loopAsleep says how many items a list left out, so that a short list does not look like a tidy
// inbox.
func loopAsleep(n int) string {
	return fmt.Sprintf("%d older asleep, not listed here (%s)", n, brand.Cmd("sort", "--all"))
}

// loopAmongAll sends an agent that is asked what comes first to the sleeping items as well. In a trial
// agents that saw the notes in view alone named the worst fault in none of four answers, and with all
// notes read in three of three. It stands where they look: said in the overview alone, none of nine read it.
func loopAmongAll(asleep int) string {
	if asleep == 0 {
		return ""
	}
	return fmt.Sprintf("Asked what comes first, what matters most or what to settle, do not choose from this list alone: the most serious one can be among the %d that sleep. ", asleep) +
		"Go through the titles of all of them first, not only the start of the output: " + brand.Cmd("sort", "--all") + "\n"
}

// loopInView is what a list shows of the inbox. A prepared clean-up stays in view: no other one is
// prepared before a person has settled it.
func loopInView(l *loop.Loop, cfg *project.Config, s loop.State) loop.State {
	return l.InView(s, loopTally(cfg).Read().Proposal)
}

// loopLeft says how a sorted item left the buffer: "sent to https://…".
func loopLeft(it buffer.Item) string {
	switch it.Outcome {
	case buffer.Sent:
		return "sent to " + flat(it.Pointer)
	case buffer.Placed:
		return "placed in " + flat(it.Pointer)
	case buffer.Dropped:
		if it.Pointer != "" {
			return "dropped, " + readPlain(it.Pointer)
		}
		return it.Outcome
	case buffer.Done:
		if proof := loop.Proof(it); proof != "" {
			return "done, solved: " + readPlain(proof)
		}
		return it.Outcome
	default:
		return it.Outcome
	}
}

// loopGoes says where a kind's items go, for a person or a session choosing a kind.
func loopGoes(k rules.Kind) string {
	if a := k.Adapter(); a != nil {
		set := home.Settings{}
		for key, v := range k.Set {
			set[key] = rules.Shown(v)
		}
		return flat(a.Goes(set))
	}
	switch k.Home {
	case rules.HomeBuffer:
		return "stays here until a person answers"
	case rules.HomeUndecided:
		return "no home chosen yet, so it stays here"
	default:
		if k.Place != "" {
			return flat(rules.Shown(k.Place)) + " (the agent puts it there)"
		}
		return "the agent puts it in its place"
	}
}

// loopFirst says that a person is asked before an item of the kind goes there, or nothing.
func loopFirst(k rules.Kind) string {
	if !k.AskFirst {
		return ""
	}
	return "after a person's yes"
}

// loopAsk says how a choice of homes gets made: what to ask, and the command that records
// the answer.
func loopAsk(u loop.Undecided) string {
	return "Ask the person: " + u.Question + "\n" +
		"Record the answer: " + u.Record + "\n" + loopForAll(u) +
		"  " + rules.HomeWords() + "\n"
}

// loopForAll is what records the answer for all projects at once, so that nobody is asked in each.
func loopForAll(u loop.Undecided) string {
	if u.All == "" {
		return ""
	}
	return "If they want it so in all their projects, ones without a choice of their own: " + u.All + "\n"
}

// loopKinds is the table of kinds: the name, then what it is and where it goes.
func loopKinds(r *rules.Rules) string {
	var t table
	for _, k := range r.Kinds {
		t.add(k.Name, facts(flat(rules.Shown(k.Is)), loopGoes(k), loopFirst(k)))
	}
	return t.String()
}

// loopIndent sets every line of a block in by a prefix.
func loopIndent(block, prefix string) string {
	if block == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(block, "\n"), "\n")
	return prefix + strings.Join(lines, "\n"+prefix) + "\n"
}

// loopCopied says, once, where the inbox lies as it was before this command changed how it is
// stored. It goes to stderr when the command ends, but for a hook, of which only the text is read.
func (c *Context) loopCopied() string {
	text := ""
	for _, b := range c.buffers {
		if b, ok := b.(interface{ Copied() string }); ok {
			if at := b.Copied(); at != "" {
				text += "this version of " + brand.Title + " stores the inbox in a new way; a copy from before is in " + readPlain(at) + "\n"
			}
		}
	}
	return text
}

// loopUnsent says that notes of this machine are not in the list, or nothing. A server that
// is out of reach is reported as that; what is left here then was refused by it.
func loopUnsent(s loop.State) string {
	if s.Unsent == 0 {
		return ""
	}
	return plural(s.Unsent, "note", "notes") + " of this machine not listed: the server did not take what was sent\n"
}
