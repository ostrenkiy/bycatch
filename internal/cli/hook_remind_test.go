package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

func TestALongSessionIsReminded(t *testing.T) {
	x := fileCLI(t)
	record := filepath.Join(t.TempDir(), "s.jsonl")
	after := func(session string, size int64, more map[string]any) string {
		t.Helper()
		if err := os.WriteFile(record, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(record, size); err != nil {
			t.Fatal(err)
		}
		fields := map[string]any{"transcript_path": record}
		for k, v := range more {
			fields[k] = v
		}
		return fileHook(t, x, session, "Bash", map[string]any{"command": "go test"}, fields)
	}
	if got := after("s-1", remindEvery-1, nil); got != "" {
		t.Errorf("a short session: %s", got)
	}
	if got := after("s-1", remindEvery, map[string]any{"agent_id": "h-1"}); got != "" {
		t.Errorf("a helper: %s", got)
	}
	if got := after("s-1", remindEvery, nil); !strings.Contains(got, brand.Cmd("add", "TITLE", "--why", "TEXT")) || len(got) > 450 {
		t.Errorf("%d characters: %s", len(got), got)
	}
	if got := after("s-1", 2*remindEvery-1, nil); got != "" {
		t.Errorf("too soon: %s", got)
	}
	if got := after("s-1", 2*remindEvery, nil); got == "" {
		t.Error("not reminded again")
	}
	if got := after("s-2", remindEvery, nil); got == "" {
		t.Error("another session is not reminded")
	}
	// A note that fits comes first, and the reminder at the next tool.
	in := map[string]any{"transcript_path": record}
	form := map[string]any{"file_path": filepath.Join(x.Dir, "a/form.go")}
	if got := fileHook(t, x, "s-3", "Edit", form, in); !strings.Contains(got, "B-1") {
		t.Errorf("the note: %s", got)
	}
	if got := fileHook(t, x, "s-3", "Edit", form, in); !strings.Contains(got, "has grown long") {
		t.Errorf("the reminder: %s", got)
	}
}
