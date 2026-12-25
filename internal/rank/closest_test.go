package rank

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestClosest(t *testing.T) {
	var list []Text
	for i := range 40 {
		list = append(list, Text{Title: fmt.Sprintf("Update the page %d", i), Body: "Steps to reproduce: open the page."})
	}
	list[7] = Text{Title: "Login fails on Safari", Body: "The cookie is SameSite=None without Secure."}
	list[9] = Text{Title: "Users are signed out at once", Body: "Safari drops a SameSite cookie without Secure."}
	c := NewClosest(list)

	// The words that few entries have count most, and the text finds what the title does not say.
	if got := c.To(list[9], 9, 5); len(got) == 0 || got[0] != 7 {
		t.Errorf("got %v, want 7 first", got)
	}
	if got := c.To(list[9], 9, 5); slices.Contains(got, 9) {
		t.Errorf("an entry is close to itself: %v", got)
	}
	// Among equals the order is that of the list, so two runs print the same.
	if got, want := c.To(Text{Title: "Page"}, -1, 3), []int{0, 1, 2}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := c.To(Text{Title: "Zebra"}, -1, 5); len(got) != 0 {
		t.Errorf("no word in common: %v", got)
	}
	if got := NewClosest(nil).To(Text{Title: "Page"}, -1, 5); len(got) != 0 {
		t.Errorf("an empty list: %v", got)
	}
	// A long log in one entry neither takes long nor cuts a letter in two.
	NewClosest([]Text{{Title: "Log", Body: strings.Repeat("ж", closeBytes)}}).To(Text{Title: "Log", Body: strings.Repeat("ж", closeBytes+1)}, -1, 5)
}
