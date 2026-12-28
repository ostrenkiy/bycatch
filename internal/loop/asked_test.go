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
	check := func(session string, want time.Time, size int64) {
		t.Helper()
		if at, n, ok := a.Last(session); !ok || !at.Equal(want) || n != size {
			t.Errorf("Last(%q) = %v, %d, %v; want %v, %d", session, at, n, ok, want, size)
		}
	}
	check("one", time.Time{}, 0)
	if !a.Add("one", 700, now) || !a.Add("two", 5, now.Add(time.Hour)) {
		t.Fatal("a session is not noted")
	}
	check("one", now, 700)
	for _, other := range []string{"on", "one more", "", "700 one"} {
		check(other, time.Time{}, 0)
	}
	// The last time counts.
	a.Add("one", 900, now.Add(5*time.Hour))
	check("one", now.Add(5*time.Hour), 900)

	// Without a place to remember it, or with one that cannot be used, nobody is asked.
	for _, bad := range []Asked{{}, {File: t.TempDir()}} {
		if _, _, ok := bad.Last("one"); ok || bad.Add("one", 1, now) {
			t.Errorf("with %q a session would be asked at every turn", bad.File)
		}
	}
}

func TestAskedForgetsOldSessions(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	a := Asked{File: filepath.Join(t.TempDir(), "asked.log")}
	name := strings.Repeat("o", 40)
	old := now.Add(-askedKeep-time.Hour).Format(time.RFC3339) + " 1 " + name + "\n"
	young := now.Add(-time.Hour).Format(time.RFC3339) + " 1 young\n"
	if err := os.WriteFile(a.File, []byte(strings.Repeat(old, askedLarge/len(old)+1)+young), 0o600); err != nil {
		t.Fatal(err)
	}
	a.Add("new", 1, now)
	for session, kept := range map[string]bool{name: false, "young": true, "new": true} {
		if at, _, ok := a.Last(session); !ok || at.IsZero() == kept {
			t.Errorf("%s: kept %v, want %v", session, !at.IsZero(), kept)
		}
	}
	if info, err := os.Stat(a.File); err != nil || info.Size() > 200 {
		t.Errorf("the file was not made smaller: %v", err)
	}
}

func TestWithoutAdvice(t *testing.T) {
	for why, want := range map[string]string{
		"Keep: orders get lost: twice":   "orders get lost: twice",
		"LEAVE  OUT: a matter of taste":  "a matter of taste",
		"Keep the v1 API: customers use": "Keep the v1 API: customers use",
		"Orders get lost":                "Orders get lost",
		"":                               "",
	} {
		if got := WithoutAdvice(why); got != want {
			t.Errorf("WithoutAdvice(%q) = %q, want %q", why, got, want)
		}
	}
}

func TestAdvice(t *testing.T) {
	for why, want := range map[string]string{
		"Keep: orders get lost":          AdviceKeep,
		"keep : orders get lost":         AdviceKeep,
		"Leave out: a matter of taste":   AdviceDrop,
		"Fault: customers pay twice":     AdviceFault,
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
