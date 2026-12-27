package rules

import "testing"

// `init` of v0.8 and before wrote [night] into every rules file, and people changed it.
func TestAFileOfTheNightShiftIsStillRead(t *testing.T) {
	for _, night := range []string{"items = 0", "items = 3\nminutes = 90"} {
		if _, err := Parse("[night]\n"+night+"\n\n[kinds.task]\nhome = \"buffer\"\n", "x"); err != nil {
			t.Errorf("%q: %v", night, err)
		}
	}
}
