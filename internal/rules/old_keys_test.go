package rules

import "testing"

// `init` of v0.8 and before wrote these into every rules file, and people changed them.
func TestAFileWithKeysThatAreGoneIsStillRead(t *testing.T) {
	for _, old := range []string{"[night]\nitems = 0", "[night]\nitems = 3\nminutes = 90", "[buffer]\nshow_fitting = true"} {
		if _, err := Parse(old+"\n\n[kinds.task]\nhome = \"buffer\"\n", "x"); err != nil {
			t.Errorf("%q: %v", old, err)
		}
	}
}
