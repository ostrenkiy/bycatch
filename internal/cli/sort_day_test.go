package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
)

// Issue 258: 14 of 15 decision files got the day of the sort, although the note named another.
func TestADecisionThatNamesAnotherDayIsAskedAbout(t *testing.T) {
	x := sortCLI(t)
	x.Now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	sent := func() string {
		t.Helper()
		all := x.home(markdown.Adapter.Key).Sent()
		return all[len(all)-1].Kind + " " + all[len(all)-1].Day()
	}
	add := func(title, why, kind string) {
		t.Helper()
		sortOK(t, x, "add", title, "--why", why, "--kind", kind)
	}
	add("Keep the importer", "Decided on 22 December, two customers use it.", "decision")
	add("Drop the old theme", "Nobody used it on 2026-12-20.", "decision")
	add("Use one queue", "Two were too many.", "decision")
	add("Try a dark theme", "Asked for on 2026-12-20.", "idea")

	e := sortFails(t, x, api.ExitUsage, "B-1 names 2026-12-22, and would be kept as decided today, 2026-12-25", "sort", "B-1", "--send", "--owner", "ana")
	for _, want := range []string{brand.Cmd("sort", "B-1", "--send", "--date", `"2026-12-22"`), `--date "2026-12-25"`} {
		if !strings.Contains(strings.Join(e.Hints, "\n"), want) {
			t.Errorf("no way out %q:\n%s", want, e.Hints)
		}
	}
	// The owner is remembered, and the day that was said goes into the entry.
	sortOK(t, x, "sort", "B-1", "--send", "--date", "2026-12-22")
	if got := sent(); got != "decision 2026-12-22" {
		t.Error(got)
	}
	// The day in the words can be about something else.
	sortOK(t, x, "sort", "B-2", "--send", "--owner", "ana", "--date", "2026-12-25")
	if got := sent(); got != "decision 2026-12-25" {
		t.Error(got)
	}
	// Nothing is asked where no day is named, nor of another kind.
	sortOK(t, x, "sort", "B-3", "--send", "--owner", "ana")
	sortOK(t, x, "sort", "B-4", "--send", "--owner", "ana")
	if got := sent(); got != "idea 2026-12-25" {
		t.Error(got)
	}
}

// Where the agent makes the entry it hears the day with the rest, and nothing is refused.
func TestTheSendSaysWhichDayADecisionIsFrom(t *testing.T) {
	x := sortCLI(t)
	x.Now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	text := "[kinds.decision]\nhome = \"agent\"\nplace = \"Plankton\"\n[kinds.fact]\nhome = \"agent\"\nplace = \"Plankton\"\n"
	if err := os.WriteFile(filepath.Join(x.Dir, ".bycatch.rules.toml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	sortOK(t, x, "add", "Keep the importer", "--why", "Decided on 22 December.", "--kind", "decision")
	sortOK(t, x, "add", "The importer is slow", "--why", "Seen on 22 December.", "--kind", "fact")
	asks := "the reason names 2026-12-22: write the day it was really decided."
	contains(t, "the day is open", sortOK(t, x, "sort", "B-1", "--send", "--owner", "ana"), `"Decided: 2026-12-25". That is today`, asks)
	if out := sortOK(t, x, "sort", "B-1", "--send", "--date", "2026-12-22"); !strings.Contains(out, "\"Decided: 2026-12-22\".\n") {
		t.Errorf("the day was said:\n%s", out)
	}
	if out := sortOK(t, x, "sort", "B-2", "--send", "--owner", "ana"); strings.Contains(out, "Decided") {
		t.Errorf("a fact:\n%s", out)
	}
}
