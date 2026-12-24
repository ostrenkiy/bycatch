package health

import (
	"context"
	"testing"
	"time"

	"github.com/ostrenkiy/tq/internal/home"
)

// Issue 22, step 1: "An issue that tq wrote does not count as one without criteria."
func TestFromHomeReadsWhatTqWrites(t *testing.T) {
	for name, tt := range map[string]struct {
		text, done string
		criteria   int
	}{
		"a tracker, as tq writes it":    {text: "The bill is due on Monday.\n\n**Done when**\n\nthe bill is paid", criteria: 1},
		"a file, as tq writes it":       {text: "The bill is due on Monday.\nDone when: the bill is paid", criteria: 1},
		"in the middle of a line":       {text: "The bill is due. Done when: the bill is paid", criteria: 1},
		"bold, with a colon":            {text: "Due.\n**Done when:** the bill is paid", criteria: 1},
		"a heading, as people write it": {text: "Due.\n\n## Done when\n\n- [ ] paid\n- [ ] filed", criteria: 2},
		"apart, as an agent brings it":  {text: "Due.", done: "the bill is paid", criteria: 1},
		"in an example":                 {text: "```\nDone when: x\n```"},
		"only spoken of":                {text: "Nobody knows when this is done when the bill comes"},
		"what follows is no criterion":  {text: "Due.\nDone when: paid\nAsk Bo first", criteria: 1},
	} {
		b := FromHome("h", "p", []home.Told{{Entry: home.Entry{Title: "Pay the bill", Pointer: "x:1"}, Text: tt.text, DoneWhen: tt.done}}, nil)
		if got := b.Items[0].Criteria; len(got) != tt.criteria {
			t.Errorf("%s: criteria %q, want %d", name, got, tt.criteria)
		}
	}
}

func TestFromHomeChecks(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	told := []home.Told{
		{Entry: home.Entry{Title: "Sell in other currencies", Pointer: "x:1"}, Text: "It could help shops abroad that ask for it now and then", Kind: "idea", Updated: day("2026-12-20")},
		{Entry: home.Entry{Title: "Pay the bill", Pointer: "x:2"}, Text: "The bill of the last quarter is due on Monday, says Bo", Active: true, Updated: day("2026-11-01")},
	}
	rep, err := Check(context.Background(), FromHome("h", "p", told, func(i home.Told) bool { return i.Kind == "idea" }), Options{Now: day("2026-12-24")})
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, f := range rep.Findings {
		kinds = append(kinds, f.Kind+" "+f.IDs[0])
	}
	if len(kinds) != 2 || kinds[0] != "no-criteria x:2" || kinds[1] != "stalled x:2" {
		t.Errorf("findings %q: an idea has no end, and what somebody is at can stall", kinds)
	}
}

// What was not read is not clean. It costs nothing and earns nothing.
func TestFromHomeSaysWhatWasNotRead(t *testing.T) {
	told := []home.Told{{Entry: home.Entry{Title: "Pay the bill", Pointer: "x:1"}}}
	for updated, want := range map[bool]string{false: "stalled broken-link priority-pile-up ", true: "broken-link priority-pile-up "} {
		now := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
		told[0].Created, told[0].Updated = now, time.Time{}
		if updated {
			told[0].Updated = now
		}
		rep, err := Check(context.Background(), FromHome("h", "p", told, nil), Options{Now: now})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, k := range rep.Kinds {
			if !k.Checked {
				got += k.Kind + " "
				if k.Why == "" {
					t.Errorf("%s does not say why", k.Kind)
				}
			}
		}
		if got != want {
			t.Errorf("not checked: %q, want %q", got, want)
		}
	}
}
