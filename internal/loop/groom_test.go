package loop

import (
	"strings"
	"testing"
)

// tasksRead are homes of which one, docs/t.md, was read.
func tasksRead(items []Groomed) Held {
	return Held{Items: items, read: []func(string) bool{placeOf(map[string]string{"path": "docs/t.md#Tasks"}, nil), inboxRef.MatchString}}
}

func TestCountGroomed(t *testing.T) {
	a := Groomed{Place: "docs/t.md:3", Title: "A"}
	b := Groomed{Place: "docs/t.md:6", Title: "B"}
	c := Groomed{Place: "https://example.com/issues/7", Title: "C"}
	res := func(g Groomed, result, to, why string) Groomed {
		g.Result, g.To, g.Why = result, to, why
		return g
	}
	at := func(g Groomed, place string) Groomed { g.Place = place; return g }
	stays := res(a, GroomStays, "", "")
	over := res(b, GroomOver, "", "built")
	for name, tt := range map[string]struct {
		held    []Groomed
		results []Groomed
		applied bool
		want    []string // one part of each problem, in order
		own     int
	}{
		"it adds up":                          {held: []Groomed{a, b}, results: []Groomed{stays, over}},
		"one is forgotten":                    {held: []Groomed{a, b}, results: []Groomed{stays}, want: []string{`"B": it is missing`}},
		"one is there twice":                  {held: []Groomed{a, b}, results: []Groomed{stays, over, over}, want: []string{"more than one result"}},
		"two with one title need two":         {held: []Groomed{a, at(a, "docs/t.md:9")}, results: []Groomed{stays}, want: []string{"missing"}},
		"a new owner is no result":            {held: []Groomed{a}, results: []Groomed{res(a, "reassigned", "ana", "x")}, want: []string{"is not a result"}},
		"not filled in":                       {held: []Groomed{a}, results: []Groomed{a}, want: []string{"has no result"}},
		"folded into nothing":                 {held: []Groomed{a}, results: []Groomed{res(a, GroomFolded, " ", "same")}, want: []string{"where"}},
		"over for no reason":                  {held: []Groomed{b}, results: []Groomed{res(b, GroomOver, "", "")}, want: []string{"why"}},
		"the lines moved":                     {held: []Groomed{at(a, "docs/t.md:30")}, results: []Groomed{stays}},
		"the title changed":                   {held: []Groomed{{Place: a.Place, Title: "A2"}}, results: []Groomed{stays}, want: []string{"changed, or is gone", "A2\": it is missing"}},
		"a place tq does not read":            {held: []Groomed{a}, results: []Groomed{stays, res(c, GroomStays, "", "")}, own: 1},
		"applied":                             {held: []Groomed{a}, results: []Groomed{stays, over}, applied: true},
		"applied, and one to go is there":     {held: []Groomed{a, b}, results: []Groomed{stays, over}, applied: true, want: []string{"still on the list"}},
		"applied, and one to stay is gone":    {held: []Groomed{b}, results: []Groomed{stays, res(b, GroomStays, "", "")}, applied: true, want: []string{"changed, or is gone"}},
		"put right, and not said how":         {held: []Groomed{a}, results: []Groomed{res(a, GroomChanges, "", "x")}, want: []string{"what is put right"}},
		"applied, a new title in a file":      {held: []Groomed{a, {Place: b.Place, Title: "B2"}}, results: []Groomed{stays, res(b, GroomChanges, "title: B2", "x")}, applied: true},
		"applied, the item put right is gone": {held: []Groomed{a}, results: []Groomed{stays, res(b, GroomChanges, "title: B2", "x")}, applied: true, want: []string{"changed, or is gone"}},
		"applied, a new title at an address":  {held: []Groomed{at(a, c.Place)}, results: []Groomed{res(c, GroomChanges, "title: A", "x")}, applied: true},
		"applied, over with a new title":      {held: []Groomed{at(a, c.Place)}, results: []Groomed{res(c, GroomOver, "", "x")}, applied: true, want: []string{"under another title"}},
		"before, a new title at an address":   {held: []Groomed{at(a, "B-7")}, results: []Groomed{res(at(c, "B-7"), GroomStays, "", "")}, want: []string{"changed, or is gone", "missing"}},
		"applied, and something new is fine":  {held: []Groomed{a, {Place: "docs/t.md:8", Title: "New"}}, results: []Groomed{stays, over}, applied: true},
	} {
		got := CountGroomed(tasksRead(tt.held), tt.results, tt.applied)
		ok := len(got.Problems) == len(tt.want) && got.Own == tt.own
		for i := 0; ok && i < len(tt.want); i++ {
			ok = strings.Contains(got.Problems[i], tt.want[i])
		}
		if !ok {
			t.Errorf("%s: own %d, problems %q; want %d, %q", name, got.Own, got.Problems, tt.own, tt.want)
		}
	}
}

// When the last entry of a file is taken away by mistake, no entry of the file is left to say
// that the file was read. What was to stay is still missed.
func TestCountGroomedMissesTheLastOfAFile(t *testing.T) {
	stays := Groomed{Place: "docs/t.md:3", Title: "A", Result: GroomStays}
	got := CountGroomed(tasksRead(nil), []Groomed{stays}, true)
	if len(got.Problems) != 1 {
		t.Errorf("an emptied file passes: %+v", got)
	}
}
