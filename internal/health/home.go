package health

import (
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// FromHome makes a backlog of what a home told about its open items. The checks are the same for
// every home, whoever read the list: Bycatch, or an agent through a connector of its own. noEnd says
// which items are not asked when they are done, by the project's rules.
func FromHome(store, path string, told []home.Told, noEnd func(home.Told) bool) *Backlog {
	b := &Backlog{Store: store, Path: path, Items: make([]Item, len(told)), Unchecked: map[string]string{
		KindBrokenLink: "links between items were not read",
		KindPileUp:     "priorities were not read",
	}}
	// Where no item says when it changed, nobody can see that one stands still.
	if !slices.ContainsFunc(told, func(t home.Told) bool { return !t.Updated.IsZero() }) {
		b.Unchecked[KindStalled] = "no item says when it last changed"
	}
	for i, t := range told {
		text, criteria := Sections(doneWhen(t.Text))
		if d := strings.TrimSpace(t.DoneWhen); d != "" {
			criteria = append(criteria, d)
		}
		it := Item{ID: string(t.Pointer), Title: t.Title, Body: text, Criteria: criteria, Status: Open,
			Created: t.Created, Updated: t.Updated, NoEnd: noEnd != nil && noEnd(t)}
		if t.Active {
			it.Status = Active
		}
		b.Items[i] = it
	}
	return b
}

var (
	doneAlone  = regexp.MustCompile(`(?i)^\*\*done when:?\*\*:?$`)
	doneInline = regexp.MustCompile(`(?i)(?:^|\s)(?:\*\*)?done when(?::\*\*|\*\*:|:)\s*(\S.*)$`)
)

// doneWhen puts what says when an item is done under a heading, which is how Sections knows it. Bycatch
// writes it in bold into a tracker and as "Done when: …" into a file. The rules for the stores
// themselves stay as they are, because the score of a backlog is compared over time.
func doneWhen(text string) string {
	var out []string
	fenced := false
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
		}
		if m := doneInline.FindStringSubmatchIndex(t); !fenced && doneAlone.MatchString(t) {
			l = "## Done when"
		} else if !fenced && m != nil {
			out = append(out, t[:m[0]], "## Done when", "- "+t[m[2]:m[3]], "##")
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
