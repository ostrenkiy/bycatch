package loop

import (
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rules/rulestest"
)

const formTip = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"

func TestNoticedAndFrom(t *testing.T) {
	noted := time.Date(2026, 12, 21, 23, 30, 0, 0, time.UTC)
	long := strings.Repeat("x", 80)
	for _, c := range []struct {
		name          string
		o             buffer.Origin
		noticed, from string
	}{
		{"nothing is known", buffer.Origin{}, "", ""},
		{"only an earlier day", buffer.Origin{At: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC), Session: "s"}, "Noticed 2026-12-03", ""},
		{"only lines", buffer.Origin{Lines: "asked: x"}, "", ""},
		{"all", buffer.Origin{Branch: "fix/login", Commit: formTip, Files: "a/form.go:4", Lines: "asked: x"},
			"Noticed 2026-12-21 on branch `fix/login` (1a2b3c4), in `a/form.go:4`", "fix/login, 21 Dec"},
		{"on no branch", buffer.Origin{Commit: formTip}, "Noticed 2026-12-21 at commit 1a2b3c4", ""},
		{"only files", buffer.Origin{Files: "a\nb"}, "Noticed 2026-12-21 in `a` and `b`", ""},
		{"many files", buffer.Origin{Files: "a\nb\nc\nd\ne"}, "Noticed 2026-12-21 in `a`, `b`, `c` and 2 more", ""},
		{"in an older session", buffer.Origin{Branch: "b", Session: "s", At: time.Date(2025, 11, 2, 9, 0, 0, 0, time.UTC)},
			"Noticed 2025-11-02 on branch `b`", "b, 2 Nov 2025"},
		{"a name that would end the code", buffer.Origin{Branch: "a`b"}, "Noticed 2026-12-21 on branch `a'b`", "a`b, 21 Dec"},
		{"a long name", buffer.Origin{Branch: long}, "Noticed 2026-12-21 on branch `" + long + "`", strings.Repeat("x", 51) + "…, 21 Dec"},
	} {
		it := buffer.Item{NotedAt: noted, Origin: c.o}
		if got := (&Loop{}).Noticed(it); got != c.noticed {
			t.Errorf("%s: %q, want %q", c.name, got, c.noticed)
		}
		if got := (&Loop{Now: testNow}).From(it); got != c.from || len([]rune(got)) > fromChars {
			t.Errorf("%s: %q, want %q", c.name, got, c.from)
		}
	}
}

func TestWhereItWasNoticedGoesHome(t *testing.T) {
	w := newWorld(t)
	l := w.agent()
	noted := func(kind string) Noted {
		t.Helper()
		e, err := l.Note(ctx, NoteArgs{Title: "The form tries three times", Why: "no wait between them", Kind: kind,
			Origin: buffer.Origin{Branch: "fix/login", Commit: formTip, Files: "a/form.go:4", Lines: "asked: in confidence"}})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	const want = "Noticed 2026-12-22 on branch `fix/login` (1a2b3c4), in `a/form.go:4`"
	task := noted("task")
	if task.From != "fix/login, 22 Dec" {
		t.Errorf("the list says %q", task.From)
	}
	r, err := l.Send(ctx, task.ID, SendArgs{Owner: "ana", DoneWhen: "it waits"})
	if err != nil {
		t.Fatal(err)
	}
	if sent := w.homes[rulestest.Tracker.Key].Sent(); len(sent) != 1 || sent[0].Noticed != want || strings.Contains(sent[0].Why, "confidence") {
		t.Errorf("its home got %+v", sent)
	}
	if o := r.Item.Origin; o.Branch != "fix/login" || o.Files != "a/form.go:4" || o.Lines != "" {
		t.Errorf("the sorted item says %+v", o)
	}
	r, err = l.Send(ctx, noted("rule").ID, SendArgs{Owner: "ana"})
	if err != nil || r.Handoff == nil || r.Handoff.Noticed != want {
		t.Errorf("the agent is told %+v, %v", r.Handoff, err)
	}
}

// Nothing locks a note yet. One that a later version locked is left alone, and can be dropped.
func TestALockedItemIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	l, ana := w.agent(), w.person()
	locked := func(waits bool) int64 {
		it, err := w.buf.Add(ctx, buffer.Note{Key: newKey(), Title: "Locked note", Sealed: "c2VhbGVk", Kind: "task", Waits: waits, Actor: "ana", Session: "s", At: testNow})
		if err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	id := locked(false)
	for name, try := range map[string]func() error{
		"send": func() error { _, err := l.Send(ctx, id, SendArgs{Owner: "ana", DoneWhen: "x"}); return err },
		"placed": func() error {
			_, err := l.Placed(ctx, id, "https://example.com/1", SendArgs{Owner: "ana", DoneWhen: "x"})
			return err
		},
		"under":        func() error { _, err := l.Under(ctx, id, "https://example.com/1", testNow); return err },
		"placed there": func() error { _, err := l.PlacedDetail(ctx, id, "https://example.com/1"); return err },
		"answer":       func() error { _, err := ana.Answer(ctx, locked(true), "yes", ""); return err },
	} {
		t.Run(name, func(t *testing.T) {
			fails(t, try(), api.CodeRefused, "is locked", "still in the inbox")
		})
	}
	if it := w.held(id); it.Owner != "" || it.DoneWhen != "" {
		t.Errorf("a refused send left something: %+v", it)
	}
	if _, err := l.Drop(ctx, id); err != nil {
		t.Errorf("drop: %v", err)
	}
}

// The time of a note is a moment and has the caller's day; a day that somebody named is the same for
// every reader, also where its noon in UTC is already the next morning.
func TestTheDayOfANoteIsTheCallers(t *testing.T) {
	l := &Loop{Now: testNow, Zone: time.FixedZone("far east", 14*3600)}
	it := buffer.Item{NotedAt: time.Date(2026, 12, 21, 23, 30, 0, 0, time.UTC), Origin: buffer.Origin{Branch: "b"}}
	if noticed, from := l.Noticed(it), l.From(it); noticed != "Noticed 2026-12-22 on branch `b`" || from != "b, 22 Dec" {
		t.Errorf("a note: %q, %q", noticed, from)
	}
	it.Origin.At = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if noticed, from := l.Noticed(it), l.From(it); noticed != "Noticed 2026-12-03 on branch `b`" || from != "b, 3 Dec" {
		t.Errorf("a named day: %q, %q", noticed, from)
	}
}
