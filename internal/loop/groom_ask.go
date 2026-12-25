package loop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// A clean-up is shown to a person as one message in the chat, which has to fit a phone, and is
// answered there in free words (issue 136). The agent finds the changes and words their reasons.
// The message itself, its numbers, and what a "yes to all but 3" lets happen come from here,
// because an agent that wrote the message as it liked made it long, and one that counts by itself
// gets it wrong now and then.

// What a message holds at most. All of it at the limit is about two screens of a phone.
const (
	AskChanges = 7
	askTitle   = 50
	askWhy     = 130
	askLost    = 60
	askNote    = 220
	askUndo    = 90
)

// nothingLost is what `lost` says of a change that loses nothing.
const nothingLost = "nothing"

// Change is one numbered change: the items that carry its number go or change together.
type Change struct {
	No    int    `json:"change"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Lost  string `json:"lost"` // what is nowhere afterwards, or "nothing"
}

// Cleanup is a clean-up as a person is asked about it.
type Cleanup struct {
	Only    []string
	Items   []Groomed
	Changes []Change
	Undo    string // how it is taken back
	Note    string // what is urgent, what was not checked
}

// goes reports whether an item leaves the list it stands on.
func (g Groomed) goes() bool {
	return g.Result != GroomStays && g.Result != GroomChanges && g.Result != GroomSleeps
}

// of lists the items of a change. One that stays is no part of it, whatever number it has: so an
// item is taken out of a change by saying that it stays.
func (p Cleanup) of(no int) []Groomed {
	var out []Groomed
	for _, g := range p.Items {
		if g.Change == no && g.Result != GroomStays {
			out = append(out, g)
		}
	}
	return out
}

// Problems says why a clean-up cannot be put to a person yet. With asked it was put to one
// already: then a change may have lost its last item, because the person kept it.
func (p Cleanup) Problems(asked bool) []string {
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	fits := func(what, text string, most int, needed string) {
		switch n := utf8.RuneCountInString(text); {
		case strings.TrimSpace(text) == "" && needed != "":
			say("%s is missing: %s", what, needed)
		case n > most:
			say("%s has %d characters, and %d fit", what, n, most)
		}
	}
	if len(p.Changes) > AskChanges {
		say("%d changes, and a person is asked about %d at most: join some, or leave the least useful for the next time", len(p.Changes), AskChanges)
	}
	for i, c := range p.Changes {
		if c.No != i+1 {
			say("the changes are not numbered 1, 2, 3 in the order of their lines")
			break
		}
	}
	for _, c := range p.Changes {
		name := fmt.Sprintf("change %d: `", c.No)
		fits(name+"title`", c.Title, askTitle, "what happens")
		fits(name+"why`", c.Why, askWhy, "the reason, with an example")
		fits(name+"lost`", c.Lost, askLost, `what is nowhere afterwards, or "`+nothingLost+`"`)
		if !asked && len(p.of(c.No)) == 0 {
			say("change %d: no item has its number", c.No)
		}
	}
	if len(p.Changes) > 0 {
		fits("`undo`", p.Undo, askUndo, `how a change is taken back, in a line {"undo":"..."}`)
	}
	fits("`note`", p.Note, askNote, "")
	for _, g := range p.Items {
		if g.Result == GroomStays || !slices.Contains(GroomResults, g.Result) {
			continue // a result that is none is found by the count
		}
		item := fmt.Sprintf("%s %q: ", g.Place, flat(g.Title))
		if !slices.ContainsFunc(p.Changes, func(c Change) bool { return c.No == g.Change }) {
			say("%s%s, and `change` is not the number of a change", item, g.Result)
		}
		if g.Result == GroomChanges && strings.TrimSpace(g.Was) == "" {
			say("%s%s, and `was` does not say what stood there, so nobody could take it back", item, g.Result)
		}
	}
	return out
}

// Sizes are the numbers of a clean-up: how many items there are, how many are left, and how many
// of the others only stand on another list afterwards.
func (p Cleanup) Sizes() (before, after, moved int) {
	for _, g := range p.Items {
		if !g.goes() {
			after++
		}
		if g.Result == GroomMoves {
			moved++
		}
	}
	return len(p.Items), after, moved
}

// Size is that in words.
func (p Cleanup) Size() string {
	before, after, moved := p.Sizes()
	text := fmt.Sprintf("%d before, %d after", before, after)
	if moved > 0 {
		text += fmt.Sprintf(", %d moved to another list", moved)
	}
	return text
}

func count(n int) string {
	if n == 1 {
		return "1 item"
	}
	return strconv.Itoa(n) + " items"
}

// sentence ends a text with a full stop, unless it has an end.
func sentence(s string) string {
	if s = flat(s); s == "" || strings.ContainsRune(".!?…", []rune(s)[len([]rune(s))-1]) {
		return s
	}
	return s + "."
}

// Message is what the person reads, in the Markdown that every chat draws. A change is one line,
// because some chats join lines and others do not.
func (p Cleanup) Message() string {
	if len(p.Changes) == 0 {
		text := "All " + count(len(p.Items)) + " stay as they are: nothing to decide.\n"
		if len(p.Items) == 1 {
			text = "The one item stays as it is: nothing to decide.\n"
		}
		if p.Note != "" {
			text += "\n" + sentence(p.Note) + "\n"
		}
		return text
	}
	var b strings.Builder
	about := ""
	if len(p.Only) > 0 {
		about = " (only " + flat(strings.Join(p.Only, ", ")) + ")"
	}
	fmt.Fprintf(&b, "**Clean-up%s: %s**\n\n", about, p.Size())
	lost := false
	for _, c := range p.Changes {
		fmt.Fprintf(&b, "%d. **%s** (%s): %s", c.No, flat(c.Title), count(len(p.of(c.No))), sentence(c.Why))
		if !losesNothing(c.Lost) {
			lost = true
			b.WriteString(" Lost: " + sentence(c.Lost))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if p.Note != "" {
		b.WriteString(sentence(p.Note) + "\n\n")
	}
	if lost {
		b.WriteString("Nothing else should get lost.")
	} else {
		b.WriteString("Nothing should get lost.")
	}
	b.WriteString(" To take a change back: " + sentence(p.Undo) + "\n\n")
	last := len(p.Changes)
	switch {
	case last == 1:
		b.WriteString(`Answer in your own words, such as "yes" or "show 1", which lists the items.`)
	case last == 2:
		b.WriteString(`Answer in your own words, such as "yes to 1" or "show 2", which lists its items.`)
	default:
		b.WriteString(`Answer in your own words, such as "yes to all but 3" or "show 3", which lists its items.`)
	}
	b.WriteString(" Without a yes nothing changes.\n")
	return b.String()
}

func losesNothing(lost string) bool {
	return strings.EqualFold(strings.Trim(strings.TrimSpace(lost), "."), nothingLost)
}

// plainMark keeps the marks in a title that somebody else wrote from being drawn.
var plainMark = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "[", `\[`, "]", `\]`, "<", `\<`)

// linked is the title of an item, with its address behind it where that is one of the web.
func linked(g Groomed) string {
	title, place := plainMark.Replace(flat(g.Title)), strings.TrimSpace(g.Place)
	if strings.HasPrefix(place, "https://") && !strings.ContainsAny(place, " \t\r\n()<>") {
		return "[" + title + "](" + place + ")"
	}
	return title + " (" + plainMark.Replace(flat(place)) + ")"
}

// becomes says in plain words what a yes makes of an item.
func becomes(g Groomed) string {
	to := plainMark.Replace(flat(g.To))
	switch g.Result {
	case GroomChanges:
		return "is put right, " + to
	case GroomSleeps:
		if to != "" {
			return "waits for " + to
		}
		return "waits"
	case GroomDetail:
		return "becomes a line under " + to
	case GroomMoves:
		return "moves to " + to
	case GroomFolded:
		return "goes into " + to
	default:
		return "goes"
	}
}

// Show is the full list behind a change, or behind all of them and what stays with no 0.
func (p Cleanup) Show(no int) (string, error) {
	if no < 0 || no > len(p.Changes) {
		return "", api.Errorf(api.CodeUsage, "there is no change %d", no).Hint("the changes go from 1 to %d; all shows everything", len(p.Changes))
	}
	var b strings.Builder
	for _, c := range p.Changes {
		if no != 0 && no != c.No {
			continue
		}
		items := p.of(c.No)
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "**%d. %s** (%s)\n\n", c.No, flat(c.Title), count(len(items)))
		for _, g := range items {
			fmt.Fprintf(&b, "- %s %s %s\n", linked(g), sentence(becomes(g)), sentence(plainMark.Replace(flat(g.Why))))
		}
	}
	if no != 0 {
		return b.String(), nil
	}
	var stays []string
	for _, g := range p.Items {
		if g.Result == GroomStays {
			stays = append(stays, "- "+linked(g)+"\n")
		}
	}
	if len(stays) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "**Stays as it is** (%s)\n\n%s", count(len(stays)), strings.Join(stays, ""))
	}
	return b.String(), nil
}

// Yes reads the numbers that got a yes: "1,2,4", "all" or "none".
func (p Cleanup) Yes(word string) ([]int, error) {
	yes := []int{}
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "all":
		for _, c := range p.Changes {
			yes = append(yes, c.No)
		}
		return yes, nil
	case "none":
		return yes, nil
	}
	for _, w := range strings.Split(word, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(w))
		if err != nil || n < 1 || n > len(p.Changes) {
			return nil, api.Errorf(api.CodeUsage, "%s is no number of a change", quote(strings.TrimSpace(w))).
				Hint("name each change that got a yes, such as 1,2,4, from 1 to %d; or all, or none", len(p.Changes))
		}
		if !slices.Contains(yes, n) {
			yes = append(yes, n)
		}
	}
	slices.Sort(yes)
	return yes, nil
}

// Answered is the clean-up that the person agreed to: what got no yes stays.
func (p Cleanup) Answered(yes []int) Cleanup {
	p.Items = slices.Clone(p.Items)
	for i, g := range p.Items {
		if g.Result != GroomStays && !slices.Contains(yes, g.Change) {
			p.Items[i] = Groomed{Place: g.Place, Title: g.Title, Result: GroomStays, Change: g.Change}
		}
	}
	return p
}

// Due is an item that a yes lets the agent change.
type Due struct {
	Groomed
	Gone bool `json:"gone,omitempty"` // it is not there as it was, so it is left alone
}

// Dues lists them in the order of the changes, held against what the homes hold now.
func (p Cleanup) Dues(held Held) []Due {
	there := map[string]bool{}
	for _, g := range held.Items {
		_, key := groomKey(g)
		there[key] = true
	}
	out := []Due{}
	for _, c := range p.Changes {
		for _, g := range p.of(c.No) {
			place, key := groomKey(g)
			out = append(out, Due{Groomed: g, Gone: !there[key] && held.wasRead(place)})
		}
	}
	return out
}
