package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// `health` was in the program up to v0.8, and skills of that time still name it.
func TestHealthSaysThatItIsGone(t *testing.T) {
	x := onLoopWith(t)
	for _, args := range [][]string{{"health"}, {"health", "--from", "l.jsonl", "--closest", "all"}, {"health", "--help"}} {
		r := x.run(args...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "is gone") || !strings.Contains(r.Stderr, "open the code") || !strings.Contains(r.Stderr, brand.Cmd("groom")) {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
}

// A schedule that somebody set up for the night shift still runs, with nobody there to ask.
func TestNightSaysThatItIsGone(t *testing.T) {
	x := onLoopWith(t)
	for _, args := range [][]string{{"night"}, {"night", "--next"}, {"night", "B-7", "--owner", "ana"}, {"night", "--help"}} {
		r := x.run(args...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "is gone") || !strings.Contains(r.Stderr, "stop here") {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
}

func TestDigestSaysThatItIsGone(t *testing.T) {
	x := onLoopWith(t)
	for _, args := range [][]string{{"digest"}, {"digest", "--picture", "week.png"}} {
		r := x.run(args...)
		if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "is gone") || !strings.Contains(r.Stderr, brand.Cmd("prime", "--overview")) {
			t.Errorf("%v: exit %d\n%s", args, r.Code, r.Stderr)
		}
	}
}

// What the night left is a person's to settle, and is not lost with the command.
func TestWhatTheNightLeftStaysInView(t *testing.T) {
	for want, n := range map[string]buffer.Night{
		"":                                      {State: buffer.NightLet, By: "ana"},
		"draft made at night: night/b-2":        {State: buffer.NightDraft, Note: "night/b-2"},
		"tried at night, not done: needs a key": {State: buffer.NightFailed, Note: "needs a key"},
	} {
		if got := nightLeft(buffer.Item{Night: n}); got != want {
			t.Errorf("%+v: %q, want %q", n, got, want)
		}
	}
}
