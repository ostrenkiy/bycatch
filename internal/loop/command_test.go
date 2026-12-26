package loop

import "testing"

func TestAValueStandsInACommandOnlyWhereEveryShellReadsItAlike(t *testing.T) {
	for in, want := range map[string]string{
		"docs/ideas.md:12": "docs/ideas.md:12",
		"docs/my ideas.md": `"docs/my ideas.md"`,
		"docs/x;id.md":     `"docs/x;id.md"`,
		"-x":               `"-x"`,
		"docs/x$(id).md":   "ADDRESS",
		"docs/x`id`.md":    "ADDRESS",
		`docs/x";id;".md`:  "ADDRESS",
		"docs/x\nid.md":    "ADDRESS",
		"docs/x.md\n":      "ADDRESS",
		"":                 "ADDRESS",
	} {
		if got := inCommand(in, "ADDRESS"); got != want {
			t.Errorf("inCommand(%q) = %s, want %s", in, got, want)
		}
	}
}
