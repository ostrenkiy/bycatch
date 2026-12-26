package loop

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// asked is a clean-up of five tasks in two changes.
func asked() Cleanup {
	return Cleanup{
		Only: []string{"task"},
		Items: []Groomed{
			{Place: "docs/t.md:3", Title: "Cart limit", Result: GroomOver, Why: "src/cart.py does it", Change: 1},
			{Place: "https://example.com/issues/7", Title: "Login [twice]", Result: GroomFolded, To: "#9", Why: "same cause", Change: 1},
			{Place: "docs/t.md:9", Title: "Vague", Result: GroomChanges, To: "title: Clear", Why: "nobody understood it", Was: "Vague", Change: 2},
			{Place: "docs/t.md:12", Title: "Pick a queue", Result: GroomMoves, To: "docs/decisions.md", Why: "it records a choice", Change: 2},
			{Place: "docs/t.md:15", Title: "Refund", Result: GroomStays},
		},
		Changes: []Change{
			{No: 1, Title: "Close what is done", Why: "The code shows it", Lost: "Nothing.", Proof: ProofDecision},
			{No: 2, Title: "Put two right", Why: "One is vague, one is a decision.", Lost: "the old wording"},
		},
		Undo: "Git has the old text",
		Note: "Urgent and staying: Refund",
	}
}

func TestMessage(t *testing.T) {
	want := `**Clean-up (only task): 5 before, 2 after, 1 moved to another list**

1. **Close what is done** (2 items): The code shows it. Closes: Cart limit.
2. **Put two right** (2 items): One is vague, one is a decision. Lost: the old wording.

Urgent and staying: Refund.

To take a change back: Git has the old text.

Answer in your own words, such as "yes to 1" or "show 2", which lists its items. Without a yes nothing changes.
`
	p := asked()
	if got := p.Problems(false); len(got) > 0 {
		t.Fatalf("problems: %q", got)
	}
	if got := p.Message(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	p.Changes[0].Proof = ProofCode
	if got := p.Message(); strings.Contains(got, "Closes") {
		t.Errorf("the code shows it:\n%s", got)
	}
	if got := (Cleanup{Items: p.Items[4:]}).Message(); !strings.Contains(got, "nothing to decide") {
		t.Errorf("nothing to change: %s", got)
	}
}

// Issue 270: a person sees which closings rest on a comment alone, in the message and in the list
// behind it, and an answer to an older message is still taken.
func TestAMessageMarksWhatOnlyACommentSays(t *testing.T) {
	const mark = "Only a comment says so."
	for _, proof := range []string{ProofCode, ProofDecision, ProofComment} {
		p := asked()
		p.Changes[0].Proof = proof
		if got := p.Problems(false); len(got) > 0 {
			t.Fatalf("%s: problems: %q", proof, got)
		}
		shown, err := p.Show(1)
		if err != nil {
			t.Fatal(err)
		}
		message := p.Message()
		first, _, _ := strings.Cut(message, "\n2. ")
		if want := proof == ProofComment; strings.Contains(first, "The code shows it. **"+mark+"** Closes: Cart limit.") != want || strings.Contains(shown, mark) != want {
			t.Errorf("%s: the mark should be there: %v\n%s\n%s", proof, want, message, shown)
		}
		if strings.Count(message, mark) > 1 {
			t.Errorf("%s: another change is marked too:\n%s", proof, message)
		}
	}
	p := asked()
	p.Changes[0].Proof = ""
	if got := p.Problems(true); len(got) > 0 {
		t.Errorf("a list from before this was asked for: %q", got)
	}
}

// "Yes to all" closes only what the code or a decision proves. The rest is answered by its number.
func TestAllLeavesOutWhatNothingProves(t *testing.T) {
	const says = `"All" leaves out 1: it needs its own yes.`
	for proof, want := range map[string][]int{ProofCode: {1, 2}, ProofDecision: {1, 2}, ProofComment: {2}, ProofNone: {2}, "": {1, 2}} {
		p := asked()
		p.Changes[0].Proof = proof
		if got, err := p.Yes("all"); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: all is %v, %v", proof, got, err)
		}
		if got := p.Message(); strings.Contains(got, says) != (len(want) == 1) {
			t.Errorf("%q: the message:\n%s", proof, got)
		}
		if got, err := p.Yes("1,2"); err != nil || len(got) != 2 {
			t.Errorf("%q: named by its number: %v, %v", proof, got, err)
		}
	}
	p := asked()
	p.Changes[0].Proof = ProofNone
	if got := p.Message(); !strings.Contains(got, "**Nothing proves that it is over.** Closes: Cart limit.") {
		t.Errorf("no mark:\n%s", got)
	}
	// What only moves is still there, so nothing has to be proven.
	p.Changes[1].Proof = ProofNone
	if got := p.Message(); strings.Count(got, "Nothing proves") != 1 || !slices.Equal(p.Unproven(), []int{1}) {
		t.Errorf("a move is marked as a closing:\n%s", got)
	}
	// Asked about alone, a yes is about this one.
	p.Items, p.Changes = p.Items[:2], p.Changes[:1]
	if got, err := p.Yes("all"); err != nil || len(got) != 1 || strings.Contains(p.Message(), "leaves out") {
		t.Errorf("the only change: %v, %v\n%s", got, err, p.Message())
	}
	p = asked()
	p.Changes = append(p.Changes, Change{No: 3, Proof: ProofComment})
	p.Changes[0].Proof = ProofNone
	p.Items = append(p.Items, Groomed{Title: "x", Result: GroomOver, Change: 3})
	if got := p.Message(); !strings.Contains(got, `"All" leaves out 1 and 3: each needs its own yes.`) {
		t.Errorf("two of them:\n%s", got)
	}
}

// With every text as long as it may be, the message still fits two and a half screens of a phone: about 32
// lines of 45 characters each. Two of the changes rest on a comment, though the guide asks for one: with all
// seven it would be five lines more.
func TestTheLongestMessageFitsAPhone(t *testing.T) {
	p := Cleanup{Undo: strings.Repeat("u", askUndo), Note: strings.Repeat("n", askNote)}
	for i := 1; i <= AskChanges; i++ {
		p.Changes = append(p.Changes, Change{No: i, Title: strings.Repeat("t", askTitle), Why: strings.Repeat("w", askWhy), Lost: strings.Repeat("l", askLost), Proof: []string{ProofDecision, ProofComment}[i/6]})
		p.Items = append(p.Items, Groomed{Place: fmt.Sprint("https://example.com/", i), Title: strings.Repeat("x", 99), Result: GroomOver, Why: "y", Change: i})
		for range 9 {
			p.Items = append(p.Items, p.Items[len(p.Items)-1])
		}
	}
	if got := p.Problems(false); len(got) > 0 {
		t.Fatalf("problems: %q", got)
	}
	lines := 0
	for _, l := range strings.Split(strings.TrimSpace(p.Message()), "\n") {
		lines += 1 + utf8.RuneCountInString(l)/45
	}
	if lines > 81 { // one more than that for what "all" leaves out
		t.Errorf("the message has %d lines on a phone", lines)
	}
}

func TestCleanupProblems(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(*Cleanup)
		want   string
	}{
		"a reason that is too long":             {func(p *Cleanup) { p.Changes[0].Why = strings.Repeat("ж", askWhy+1) }, "change 1: `why` has 131"},
		"nothing about the loss":                {func(p *Cleanup) { p.Changes[1].Lost = "" }, "change 2: `lost` is missing"},
		"no way back":                           {func(p *Cleanup) { p.Undo = "" }, "`undo` is missing"},
		"a wrong order":                         {func(p *Cleanup) { slices.Reverse(p.Changes) }, "not numbered"},
		"an item without a change":              {func(p *Cleanup) { p.Items[0].Change = 0 }, `"Cart limit": over`},
		"an item of a change that is not there": {func(p *Cleanup) { p.Items[0].Change = 3 }, `"Cart limit": over`},
		"a change without an item":              {func(p *Cleanup) { p.Items[2].Result, p.Items[3].Result = GroomStays, GroomStays }, "change 2: no item"},
		"a correction without the old text":     {func(p *Cleanup) { p.Items[2].Was = "" }, "`was`"},
		"a question about an item that goes": {func(p *Cleanup) {
			p.Note = "Refund is urgent. Was the cart meant for the app?"
			p.Items[0].Title = "Cart in French"
			p.Note += " Is FRENCH needed?"
		}, `"Cart in French": the note asks`},
		"a question that names its number": {func(p *Cleanup) { p.Note = "Is #7 still true?" }, "the note asks"},
		"a proof that is none":             {func(p *Cleanup) { p.Changes[0].Proof = "a hunch" }, "`proof` is"},
		"nothing that shows it is over":    {func(p *Cleanup) { p.Changes[0].Proof = "" }, "change 1: it closes items, and `proof`"},
		"too many changes": {func(p *Cleanup) {
			for i := 3; i <= 8; i++ {
				p.Changes = append(p.Changes, Change{No: i, Title: "t", Why: "w", Lost: "nothing"})
				p.Items = append(p.Items, Groomed{Place: "x", Title: "y", Result: GroomSleeps, Why: "z", Change: i})
			}
		}, "8 changes"},
	} {
		p := asked()
		p.Items, p.Changes = slices.Clone(p.Items), slices.Clone(p.Changes)
		tt.change(&p)
		if got := p.Problems(false); len(got) != 1 || !strings.Contains(got[0], tt.want) {
			t.Errorf("%s: %q, want %q", name, got, tt.want)
		}
	}
	// No question, one about what stays, and one with a word that several titles have.
	for _, note := range []string{"The cart limit is built.", "Is the refund urgent?", "Built: the cart limit. Is that all?"} {
		p := asked()
		p.Note = note
		if got := p.Problems(false); len(got) > 0 {
			t.Errorf("%q: %q", note, got)
		}
	}
	p := asked()
	p.Items[2].Result, p.Items[3].Result = GroomStays, GroomStays
	if got := p.Problems(true); len(got) > 0 {
		t.Errorf("the person kept all of change 2: %q", got)
	}
}

// Only what got a yes happens.
func TestAnswered(t *testing.T) {
	p := asked()
	for word, want := range map[string][]int{"all": {1, 2}, "none": {}, "All but 1": {2}, "all but 1,2": {}, " 2, 1,2": {1, 2}, "2": {2}} {
		if got, err := p.Yes(word); err != nil || !slices.Equal(got, want) {
			t.Errorf("%q: %v, %v", word, got, err)
		}
	}
	for _, word := range []string{"", "3", "0", "1 2", "all but", "all but 3", "all 1", "1,"} {
		if got, err := p.Yes(word); err == nil {
			t.Errorf("%q is taken as %v", word, got)
		}
	}
	a := p.Answered([]int{1})
	if a.Size() != "5 before, 3 after" || a.Items[2].Result != GroomStays || p.Items[2].Result != GroomChanges {
		t.Errorf("a yes to 1: %s, %+v", a.Size(), a.Items)
	}
	dues := a.Dues(tasksRead([]Groomed{{Place: "docs/t.md:1", Title: "Login [twice]"}}))
	if len(dues) != 2 || !dues[0].Gone || dues[1].Gone {
		t.Errorf("the first is gone, and nobody can say it of the second: %+v", dues)
	}
	if got := p.Answered(nil).Dues(Held{}); len(got) != 0 {
		t.Errorf("a no to all leaves %+v", got)
	}
}

func TestShow(t *testing.T) {
	p := asked()
	one, err := p.Show(1)
	if want := "**1. Close what is done** (2 items)\n\n- Cart limit (docs/t.md:3) goes. src/cart.py does it.\n- [Login \\[twice\\]](https://example.com/issues/7) goes into #9. same cause.\n"; err != nil || one != want {
		t.Errorf("change 1: %v\n%s", err, one)
	}
	all, err := p.Show(0)
	if err != nil || !strings.HasPrefix(all, one) || !strings.Contains(all, "**2. Put two right**") || !strings.HasSuffix(all, "**Stays as it is** (1 item)\n\n- Refund (docs/t.md:15)\n") {
		t.Errorf("all: %v\n%s", err, all)
	}
	if _, err := p.Show(3); err == nil {
		t.Error("there is no change 3")
	}
}

// In four tries of six on a Mac this task went with the app, and nobody was told.
func TestNothingGoesWithoutAWord(t *testing.T) {
	p := Cleanup{Changes: []Change{{No: 1, Title: "Close the app tasks", Why: "The app is given up", Lost: "nothing"}, {No: 2, Title: "Join repeats", Why: "Same purpose", Lost: "nothing"}}}
	for i := range 40 {
		p.Items = append(p.Items, Groomed{Title: fmt.Sprint("App ", i), Result: GroomOver, Change: 1})
	}
	p.Items = append(p.Items, Groomed{Title: "Search: umlauts", Result: GroomFolded, Change: 2})
	if got := p.Message(); !strings.Contains(got, "; App 19; and 20 more.") || strings.Contains(got, "Search: umlauts") {
		t.Errorf("a long group:\n%s", got)
	}
	p.Items = []Groomed{{Title: "App: dark mode", Result: GroomOver, Change: 1}, {Title: "Translate the app into French", Result: GroomOver, Change: 1},
		{Title: "Vague", Result: GroomChanges, Change: 2}}
	if got := p.Message(); !strings.Contains(got, "Closes: App: dark mode; Translate the app into French.\n") || strings.Contains(got, "Vague") {
		t.Errorf("the app tasks:\n%s", got)
	}
}
