package loop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// A clean-up is shown to a person as one message in the chat, which has to fit a phone, and is
// answered there in free words (issue 136). The agent finds the changes and words their reasons.
// The message itself, its numbers, and what a "yes to all but 3" lets happen come from here,
// because an agent that wrote the message as it liked made it long, and one that counts by itself
// gets it wrong now and then.

// What a message holds at most. All of it at the limit is two and a half screens of a phone.
const (
	AskChanges = 7
	askTitle   = 50
	askWhy     = 130
	askLost    = 60
	askNote    = 220
	askUndo    = 90
	askNames   = 20 // titles of items that close
	askName    = 30 // of each
)

// nothingLost is what `lost` says of a change that loses nothing.
const nothingLost = "nothing"

// Change is one numbered change: the items that carry its number go or change together.
type Change struct {
	No    int    `json:"change"`
	Title string `json:"title"`
	Why   string `json:"why"`
	Lost  string `json:"lost"`            // what is nowhere afterwards, or "nothing"
	Proof string `json:"proof,omitempty"` // what shows that its items are over: one of Proofs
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
		switch {
		case c.Proof != "" && !slices.Contains(Proofs, c.Proof):
			say("change %d: `proof` is one of %s", c.No, strings.Join(Proofs, ", "))
		case c.Proof == "" && !asked && p.closes(c.No):
			say("change %d: it closes items, and `proof` does not say what shows that they are over: %s", c.No, strings.Join(Proofs, ", "))
		}
		if !asked && len(p.of(c.No)) == 0 {
			say("change %d: no item has its number", c.No)
		}
	}
	if len(p.Changes) > 0 {
		fits("`undo`", p.Undo, askUndo, `how a change is taken back, in a line {"undo":"..."}`)
	}
	fits("`note`", p.Note, askNote, "")
	if !asked {
		for _, g := range p.openQuestions() {
			say("%s %q: the note asks about it, and a yes would let it go before anybody answers: let it stay, or do not ask", g.Place, flat(g.Title))
		}
	}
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

// What shows that the items of a change are over. Of 120 tasks of public projects that were judged by
// their texts alone, 14 were to be closed, 3 of them wrongly, and each time a comment had said
// that they were solved. So a person reads which changes rest on a comment.
const (
	ProofCode     = "code"     // the code, or a merged change, was opened and shows it for every item
	ProofDecision = "decision" // a decision or a document of the project, or the person's own word
	ProofComment  = "comment"  // only what somebody wrote on an item: nothing else was found, or looked for
	ProofNone     = "none"     // nothing shows it: the agent finds that nobody needs them, such as a request for help
)

// Proofs lists them.
var Proofs = []string{ProofCode, ProofDecision, ProofComment, ProofNone}

// marks are what the message says of a change that closes items without a proof.
var marks = map[string]string{
	ProofComment: "Only a comment says so.",
	ProofNone:    "Nothing proves that it is over.",
}

// Unproven lists the changes that close items although neither the code nor a decision shows that
// they are over. The person answers each of them by its number: "yes to all" is no yes to them. A
// change that is the only one is asked about alone already.
func (p Cleanup) Unproven() []int {
	var out []int
	for _, c := range p.Changes {
		if len(p.Changes) > 1 && marks[c.Proof] != "" && p.closes(c.No) {
			out = append(out, c.No)
		}
	}
	return out
}

// closes reports whether a change closes an item as over. What moves or is joined is still there.
func (p Cleanup) closes(no int) bool {
	return slices.ContainsFunc(p.of(no), func(g Groomed) bool { return g.Result == GroomOver })
}

// names picks the titles that stand under each change: what closes for another reason than the code.
// What moves or is joined with another item is still there, so its number is enough on a phone.
// An agent closed "Translate the app into French" with the tasks of an app that was given up, saw no
// doubt in it, and did not say so, in four tries of six. So it is not left to the agent. Where there
// are more than fit, every change gets as many as the others.
func (p Cleanup) names() map[int][]string {
	all, out := map[int][]string{}, map[int][]string{}
	for _, c := range p.Changes {
		for _, g := range p.of(c.No) {
			if g.Result == GroomOver && c.Proof != ProofCode {
				all[c.No] = append(all[c.No], plainMark.Replace(short(flat(g.Title), askName)))
			}
		}
	}
	for left, more := askNames, true; more; {
		more = false
		for _, c := range p.Changes {
			if n := len(out[c.No]); left > 0 && n < len(all[c.No]) {
				out[c.No] = append(out[c.No], all[c.No][n])
				left, more = left-1, true
			}
		}
	}
	for no := range all {
		if more := len(all[no]) - len(out[no]); more > 0 {
			out[no] = append(out[no], fmt.Sprintf("and %d more", more))
		}
	}
	return out
}

// askedWord is how long a word is that tells one title from the others.
const askedWord = 5

func titleWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '#' })
}

// openQuestions lists the items that go although the note asks about them. In a try on a Mac one
// message asked what a task means and closed it. A question names an item by its number, or by a
// word that stands in no other title.
func (p Cleanup) openQuestions() []Groomed {
	asked := map[string]bool{}
	from := 0
	for i, r := range p.Note {
		switch r {
		case '?', '？', '؟':
			for _, w := range titleWords(p.Note[from:i]) {
				asked[w] = true
			}
			from = i
		case '.', '!', ';', '。', '\n':
			from = i
		}
	}
	if len(asked) == 0 {
		return nil
	}
	titles := map[string]int{}
	for _, g := range p.Items {
		words := titleWords(g.Title)
		slices.Sort(words)
		for _, w := range slices.Compact(words) {
			titles[w]++
		}
	}
	var out []Groomed
	for _, g := range p.Items {
		place := strings.TrimSpace(g.Place)
		number := place[strings.LastIndexAny(place, "/#")+1:]
		if g.goes() && (asked["#"+number] || slices.ContainsFunc(titleWords(g.Title), func(w string) bool {
			return asked[w] && titles[w] == 1 && utf8.RuneCountInString(w) >= askedWord
		})) {
			out = append(out, g)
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
	names := p.names()
	for _, c := range p.Changes {
		fmt.Fprintf(&b, "%d. **%s** (%s): %s", c.No, flat(c.Title), count(len(p.of(c.No))), sentence(c.Why))
		if mark := marks[c.Proof]; mark != "" && p.closes(c.No) {
			b.WriteString(" **" + mark + "**")
		}
		if len(names[c.No]) > 0 {
			b.WriteString(" Closes: " + sentence(strings.Join(names[c.No], "; ")))
		}
		if !losesNothing(c.Lost) {
			b.WriteString(" Lost: " + sentence(c.Lost))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
	if p.Note != "" {
		b.WriteString(sentence(p.Note) + "\n\n")
	}
	// No word that nothing gets lost: it would rest on the agent's word alone, and once it was untrue.
	b.WriteString("To take a change back: " + sentence(p.Undo) + "\n\n")
	last := len(p.Changes)
	switch {
	case last == 1:
		b.WriteString(`Answer in your own words, such as "yes" or "show 1", which lists the items.`)
	case last == 2:
		b.WriteString(`Answer in your own words, such as "yes to 1" or "show 2", which lists its items.`)
	case len(p.Unproven()) > 0:
		b.WriteString(`Answer in your own words, such as "yes to all" or "show 3", which lists its items.`)
	default:
		b.WriteString(`Answer in your own words, such as "yes to all but 3" or "show 3", which lists its items.`)
	}
	switch open := p.Unproven(); {
	case len(open) == 1:
		fmt.Fprintf(&b, " \"All\" leaves out %d: it needs its own yes.", open[0])
	case len(open) > 1:
		fmt.Fprintf(&b, " \"All\" leaves out %s: each needs its own yes.", joined(open))
	}
	b.WriteString(" Without a yes nothing changes.\n")
	return b.String()
}

// joined writes numbers as "2, 4 and 5".
func joined(ns []int) string {
	var b strings.Builder
	for i, n := range ns {
		switch {
		case i > 0 && i == len(ns)-1:
			b.WriteString(" and ")
		case i > 0:
			b.WriteString(", ")
		}
		b.WriteString(strconv.Itoa(n))
	}
	return b.String()
}

// short cuts a title that somebody wrote at length.
func short(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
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
		if mark := marks[c.Proof]; mark != "" && p.closes(c.No) {
			b.WriteString(mark + "\n\n")
		}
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

// Yes reads the numbers that got a yes: "1,2,4", "all", "all but 3" or "none". "All" is no yes to
// a change that Unproven lists.
func (p Cleanup) Yes(word string) ([]int, error) {
	yes := []int{}
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "none" {
		return yes, nil
	}
	if rest, all := strings.CutPrefix(word, "all"); all {
		but, excepted := strings.CutPrefix(strings.TrimSpace(rest), "but ")
		var no []int
		if excepted {
			var err error
			if no, err = p.numbers(but); err != nil {
				return nil, err
			}
		}
		if excepted || rest == "" {
			no = append(no, p.Unproven()...)
			for _, c := range p.Changes {
				if !slices.Contains(no, c.No) {
					yes = append(yes, c.No)
				}
			}
			return yes, nil
		}
	}
	return p.numbers(word)
}

// numbers reads the numbers of changes, such as "2,1,2", in their order and each once.
func (p Cleanup) numbers(word string) ([]int, error) {
	var yes []int
	for _, w := range strings.Split(word, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(w))
		if err != nil || n < 1 || n > len(p.Changes) {
			return nil, api.Errorf(api.CodeUsage, "%s is no number of a change", quote(strings.TrimSpace(w))).
				Hint("name each change that got a yes, such as 1,2,4, from 1 to %d; or all, all but 3, or none", len(p.Changes))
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
