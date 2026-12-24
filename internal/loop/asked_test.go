package loop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAskedRemembersASession(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	a := Asked{File: filepath.Join(t.TempDir(), "store", "asked.log")}
	if a.Has("one") {
		t.Error("nobody was asked yet")
	}
	if !a.Add("one", now) || !a.Has("one") {
		t.Error("the session is not remembered")
	}
	if a.Has("on") || a.Has("one more") || a.Has("") {
		t.Error("another session counts as asked")
	}

	// Without a place to remember it, nobody is asked.
	if none := (Asked{}); !none.Has("one") || none.Add("one", now) {
		t.Error("without a file a session would be asked at every turn")
	}
	// Nor where the file cannot be written or read.
	if bad := (Asked{File: t.TempDir()}); bad.Add("one", now) || !bad.Has("one") {
		t.Error("with a file that cannot be used a session would be asked at every turn")
	}
}

func TestAskedForgetsOldSessions(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	a := Asked{File: filepath.Join(t.TempDir(), "asked.log")}
	old := now.Add(-askedKeep-time.Hour).Format(time.RFC3339) + " " + strings.Repeat("o", 40) + "\n"
	young := now.Add(-time.Hour).Format(time.RFC3339) + " young\n"
	if err := os.WriteFile(a.File, []byte(strings.Repeat(old, askedLarge/len(old)+1)+young), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Add("new", now)
	if a.Has(strings.Repeat("o", 40)) || !a.Has("young") || !a.Has("new") {
		t.Error("old sessions stay, or young ones go")
	}
	if info, err := os.Stat(a.File); err != nil || info.Size() > 200 {
		t.Errorf("the file was not made smaller: %v %v", info.Size(), err)
	}
}

func TestAdvice(t *testing.T) {
	for why, want := range map[string]string{
		"Keep: orders get lost":          AdviceKeep,
		"keep : orders get lost":         AdviceKeep,
		"Leave out: a matter of taste":   AdviceDrop,
		"LEAVE  OUT: nobody has it yet":  AdviceDrop,
		"Keep the v1 API: customers use": "",
		"Orders get lost":                "",
		"":                               "",
	} {
		if got := Advice(why); got != want {
			t.Errorf("Advice(%q) = %q, want %q", why, got, want)
		}
	}
}
