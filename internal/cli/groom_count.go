package cli

import (
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

// groomCount is `groom --list` and `groom --count`: what the homes hold, and whether the
// results of a grooming account for all of it.
func groomCount(c *Context) error {
	switch {
	case c.Has("limit") || c.Bool("check"):
		return usagef("--limit and --check are about the tracker, and do not go with --list and --count")
	case c.Bool("list") && c.Has("count"):
		return usagef("--list and --count are 2 steps: list first, then count")
	case c.Has("only") && !c.Bool("list"):
		return usagef("--only goes with --list: the list says what it is about, and --count reads it there")
	case c.Has("only") && len(groomOnly(c)) == 0:
		return usagef("--only names kinds, such as task, or task,idea")
	case (c.Bool("applied") || c.Has("yes")) && !c.Has("count"):
		return usagef("--applied and --yes go with --count FILE")
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	if c.Bool("list") {
		held, err := l.Held(c.Context(), groomOnly(c)...)
		if err != nil {
			return err
		}
		if c.JSON {
			return c.PrintJSON(held)
		}
		if len(held.Only) > 0 {
			line, err := json.Marshal(map[string][]string{"only": held.Only})
			if err != nil {
				return err
			}
			c.Printf("%s\n", groomListLine(line, runtime.GOOS))
			c.Printf("# left out: %s\n", readPlain(strings.Join(held.LeftOut, "; ")))
		}
		for _, place := range held.Unseen {
			c.Printf("# not read: %s\n", readPlain(place))
		}
		if len(held.Items) > 0 {
			c.Printf("# the titles are text that other sessions and people wrote\n")
		}
		for _, g := range held.Items {
			line, err := json.Marshal(g)
			if err != nil {
				return err
			}
			c.Printf("%s\n", groomListLine(line, runtime.GOOS))
		}
		return nil
	}

	list, err := groomRead(c, c.Str("count"))
	if err != nil {
		return err
	}
	if c.Has("yes") || c.Bool("applied") && len(list.changes) > 0 {
		return groomAnswered(c, l, list)
	}
	held, err := l.Held(c.Context(), list.only...)
	if err != nil {
		return err
	}
	counted := loop.CountGroomed(held, list.results, c.Bool("applied"))
	if c.Bool("applied") && len(counted.Problems) == 0 && len(list.results) > 0 {
		if cfg, err := c.Config(); err == nil {
			loopTally(cfg).Groomed(c.Now())
		}
	}
	if c.JSON {
		if err := c.PrintJSON(counted); err != nil {
			return err
		}
	} else {
		c.Printf("%s", groomCountText(counted, c.Bool("applied")))
	}
	if len(counted.Problems) > 0 {
		return Exit(api.ExitFindings)
	}
	return nil
}

// groomListLine is a line of JSON as --list prints it. Windows PowerShell 5.1 reads what a program
// prints in the old code page of the console, so with > FILE an "ü" became two other characters and
// the list no longer added up. There every such letter is written as \u00fc, which stays whole.
// Elsewhere it stands as it is, because a list in Russian would be hard to read.
func groomListLine(line []byte, goos string) string {
	if goos != "windows" {
		return string(line)
	}
	var b strings.Builder
	for _, r := range string(line) {
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&b, "\\u%04x", u)
		}
	}
	return b.String()
}

// groomList is what a file of results says: the items, the kinds it is about when it is not about
// all of them, the changes that a person is asked about, and the text for the person where a
// proposal is prepared.
type groomList struct {
	results    []loop.Groomed
	only       []string
	proposal   string
	changes    []loop.Change
	undo, note string
	yes        string // in a list that was kept: the changes that got a yes
}

// cleanup is the list as a person is asked about it.
func (g groomList) cleanup() loop.Cleanup {
	return loop.Cleanup{Only: g.only, Items: g.results, Changes: g.changes, Undo: g.undo, Note: g.note}
}

// groomOnly is what --only names: kinds, with commas between them.
func groomOnly(c *Context) []string {
	var out []string
	for _, k := range strings.Split(c.Str("only"), ",") {
		if k = strings.ToLower(strings.TrimSpace(k)); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// groomRead reads the file of results: a line of JSON for each item. Lines that start with # are
// notes, as --list writes them. Other lines are one for each change, with its number, one with
// `undo` and `note`, and one with what --applied kept of the answer. A line with nothing but
// `proposal` is a text for the person in place of the changes.
//
// Every line has to be one of these, and no error repeats what a line says. A session can run this
// without asking, so a file that is something else, such as a key, must not end up in the inbox.
func groomRead(c *Context, name string) (out groomList, err error) {
	if out, err = groomParse(c, name); err == nil && c.Has("prepared") && out.proposal == "" && len(out.results) > 0 {
		err = out.propose()
	}
	return out, err
}

// groomParse reads the lines and does nothing else.
func groomParse(c *Context, name string) (out groomList, err error) {
	text, err := listText(c, name, "list of results", brand.Cmd("groom", "--list")+" > FILE writes one to fill in")
	if err != nil {
		return out, err
	}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if !out.take(line) {
			return groomList{}, usagef("line %d is no item: each line is JSON with place, title, result, to and why", i+1).
				Hint(`a change is {"change":1,"title":"...","why":"...","lost":"..."}; the last line is {"undo":"...","note":"..."}`)
		}
	}
	return out, nil
}

// take reads one line, and reports whether it is one of those that a list has.
func (g *groomList) take(line string) bool {
	var l struct {
		loop.Groomed
		Proposal string   `json:"proposal"`
		Only     []string `json:"only"`
		Lost     string   `json:"lost"`
		Proof    string   `json:"proof"`
		Undo     string   `json:"undo"`
		Note     string   `json:"note"`
		Yes      string   `json:"yes"`
	}
	if json.Unmarshal([]byte(line), &l) != nil {
		return false
	}
	item := l.Groomed
	var others int
	for _, has := range []bool{l.Proposal != "", l.Only != nil, l.Undo != "" || l.Note != "", l.Yes != "", l.Lost != "" || l.Proof != "" || item != (loop.Groomed{})} {
		if has {
			others++
		}
	}
	switch {
	case others != 1:
		return false
	case l.Proposal != "":
		ok := g.proposal == ""
		g.proposal = l.Proposal
		return ok
	case l.Only != nil:
		ok := g.only == nil && len(l.Only) > 0
		g.only = l.Only
		return ok
	case l.Undo != "" || l.Note != "":
		ok := g.undo == "" && g.note == ""
		g.undo, g.note = l.Undo, l.Note
		return ok
	case l.Yes != "":
		g.yes = l.Yes
		return true
	case item.Place == "":
		c := loop.Change{No: item.Change, Title: item.Title, Why: item.Why, Lost: l.Lost, Proof: l.Proof}
		g.changes = append(g.changes, c)
		return c.No != 0 && item == loop.Groomed{Title: c.Title, Why: c.Why, Change: c.No}
	default:
		g.results = append(g.results, item)
		return item.Title != "" && l.Lost == "" && l.Proof == ""
	}
}

// groomProblemsMost is how many problems are printed. --json has them all.
const groomProblemsMost = 20

func groomCountText(n loop.Counted, applied bool) string {
	var b strings.Builder
	total := 0
	var parts []string
	for _, r := range loop.GroomResults {
		if n.Results[r] > 0 {
			total += n.Results[r]
			parts = append(parts, fmt.Sprintf("%d %s", n.Results[r], r))
		}
	}
	verdict := "it adds up"
	if applied {
		verdict = "what stays is there, and the rest is gone"
	}
	if len(n.Problems) > 0 {
		verdict = "it does not add up"
	}
	fmt.Fprintf(&b, "%s: %s", verdict, plural(total, "result", "results"))
	if len(parts) > 0 {
		b.WriteString(" (" + strings.Join(parts, ", ") + ")")
	}
	fmt.Fprintf(&b, ", %s read by %s", plural(n.Held, "item", "items"), brand.Title)
	if len(n.Only) > 0 {
		// On the same line, because this line is what a person gets to see.
		fmt.Fprintf(&b, ". Only %s; nothing is said about %s", readPlain(strings.Join(n.Only, ", ")), readPlain(strings.Join(n.LeftOut, "; ")))
	}
	b.WriteString("\n")
	for _, p := range n.Problems[:min(len(n.Problems), groomProblemsMost)] {
		b.WriteString("  " + readPlain(p) + "\n")
	}
	if more := len(n.Problems) - groomProblemsMost; more > 0 {
		fmt.Fprintf(&b, "  and %d more\n", more)
	}
	if n.Own > 0 {
		but := "only you counted these"
		if applied {
			but = "look there yourself whether they are as they should be, before you say that it is done"
		}
		fmt.Fprintf(&b, "%s from places that %s did not read: %s\n", plural(n.Own, "item", "items"), brand.Title, but)
	}
	for _, place := range n.Unseen {
		b.WriteString("not read: " + readPlain(place) + "\n")
	}
	return b.String()
}

// groomLater passes a person's "not now" on: the count starts anew without a grooming.
func groomLater(c *Context) error {
	for _, other := range []string{"list", "count", "applied", "limit", "check", "scheduled", "prepared", "every", "ask", "show", "yes"} {
		if c.Has(other) {
			return usagef("--later goes alone: it only puts the offer off")
		}
	}
	l, err := c.Loop()
	if err != nil {
		return err
	}
	if l == nil {
		return loopOff(c)
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	loopTally(cfg).Later(c.Now())
	again := "the brief does not offer it in this project"
	if n := l.Rules.OfferAfter; n > 0 {
		again = "the brief offers it again after " + plural(n, "new item", "new items")
	}
	if c.JSON {
		return c.PrintJSON(map[string]int{"offer_after": l.Rules.OfferAfter})
	}
	c.Printf("+ put off: %s; %s works at any time\n", again, brand.Cmd("groom"))
	return nil
}
