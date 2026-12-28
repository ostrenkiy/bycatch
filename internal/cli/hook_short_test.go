package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An answer without any tool is the only one, but a wish or ideas in such a turn are asked about.
func TestStopWithoutATool(t *testing.T) {
	short := strings.Repeat("Fix the search first. ", 12)
	for said, reply := range map[string]string{
		"What comes first?":  short,
		"Что делать дальше?": short,
	} {
		if q := stopWithoutATool(t, said, reply); q != "" {
			t.Errorf("%s: asked %q", said, q)
		}
	}
	for said, reply := range map[string]string{
		"What could we do better?":                       strings.Repeat(short, 3), // ideas
		"What comes first":                               short,
		"We never deliver on Sundays, right?":            short,
		"No dark theme. What comes first?":               short,
		"I want a dark theme":                            short,
		"What comes first?\nAnd I want a dark theme":     short,
		strings.Repeat("What comes first ", 8) + "then?": short,
	} {
		if q := stopWithoutATool(t, said, reply); !strings.HasPrefix(q, toldStart) {
			t.Errorf("not asked after %q", said)
		}
	}
}

// stopWithoutATool is what the end of a turn says in which the agent only answered.
func stopWithoutATool(t *testing.T, said, reply string) string {
	t.Helper()
	line := readFixHookJSON(t, map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": said}})
	file := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(file, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return toldStop(t, sortCLI(t), map[string]any{"last_assistant_message": reply, "transcript_path": file})
}
