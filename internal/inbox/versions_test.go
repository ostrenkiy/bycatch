package inbox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
)

// fiveFields are what a server with version 5 of the format knows of a note. It refuses the rest,
// in the words that this one has too.
var fiveFields = map[string]bool{"key": true, "title": true, "why": true, "kind": true, "waits": true, "done_when": true, "actor": true, "session": true, "at": true, "by": true}

// five is a line to such a server.
type five struct{ wire }

func (f *five) Call(ctx context.Context, op string, args, result any) error {
	raw, _ := json.Marshal(args)
	var sent struct{ Note map[string]json.RawMessage }
	json.Unmarshal(raw, &sent)
	for name := range sent.Note {
		if !fiveFields[name] {
			f.calls = append(f.calls, "refused")
			return api.Errorf(api.CodeUsage, "the arguments are not usable: json: unknown field %q", name)
		}
	}
	return f.wire.Call(ctx, op, args, result)
}

var somewhere = buffer.Origin{Branch: "fix/login", Files: "a.go:3", Lines: "said: x"}

// A newer program and an older server: the note arrives, without where it came from.
func TestAnOlderServerGetsTheNoteWithoutItsOrigin(t *testing.T) {
	ctx := context.Background()
	line := &five{wire{hub: newHub(t)}}
	b := Shared(line, t.TempDir())
	n := note("one", "s1")
	n.Origin = somewhere
	if it, err := b.Add(ctx, n); err != nil || it.Title != "one" || it.Origin != (buffer.Origin{}) {
		t.Fatalf("%+v, %v", it, err)
	}
	if items, err := b.List(ctx); err != nil || len(items) != 1 {
		t.Errorf("%+v, %v", items, err)
	}
	// What makes the note another one without it is never left out.
	for _, n := range []buffer.Note{{Key: "k", Title: "Locked note", Sealed: "v1:x", Origin: somewhere, At: buffertest.Start}, {Key: "l", Title: "t", Former: "B-1", Origin: somewhere, At: buffertest.Start}} {
		if _, err := b.Add(ctx, n); err == nil {
			t.Errorf("%+v was noted without what the server does not know", n)
		}
	}
}

// A note that waited for a server keeps where it came from.
func TestAWaitingNoteKeepsItsOrigin(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), t.TempDir()
	n := note("one", "s1")
	n.Origin = somewhere
	Shared(&wire{hub: hub, cut: true}, dir).Add(ctx, n)
	if items, err := Shared(&wire{hub: hub}, dir).List(ctx); err != nil || len(items) != 1 || items[0].Origin != somewhere {
		t.Errorf("%+v, %v", items, err)
	}
}

// A fact that a later version adds to where a note came from is passed over. Anything else that
// the server does not know is refused as before.
func TestLaterFactsArePassedOver(t *testing.T) {
	h := newHub(t)
	call := func(args string) error {
		_, err := h.Dispatch(context.Background(), "demo", opAdd, api.Meta{}, json.RawMessage(args))
		return err
	}
	if err := call(`{"note":{"title":"t","at":"2026-12-24T00:00:00Z","origin":{"branch":"b","weather":"rain"}}}`); err != nil {
		t.Errorf("a later fact: %v", err)
	}
	if err := call(`{"note":{"title":"t","at":"2026-12-24T00:00:00Z","guard":true}}`); err == nil || !strings.Contains(err.Error(), "guard") {
		t.Errorf("a later field of the note: %v", err)
	}
	for what, origin := range map[string]string{
		"a long branch":            `{"branch":"` + strings.Repeat("a", maxPlace+1) + `"}`,
		"many files":               `{"files":["` + strings.Repeat(`a","`, maxFiles) + `a"]}`,
		"a long file":              `{"files":["` + strings.Repeat("a", maxPlace+1) + `"]}`,
		"long lines":               `{"lines":"` + strings.Repeat("a", maxText+1) + `"}`,
		"a branch of lines":        `{"branch":"a\nb"}`,
		"a time that breaks lists": `{"at":"9999-12-31T23:59:59-23:00"}`,
	} {
		if err := call(`{"note":{"title":"t","at":"2026-12-24T00:00:00Z","origin":` + origin + `}}`); err == nil || api.AsError(err).Code != api.CodeUsage {
			t.Errorf("%s: %v, want a usage error", what, err)
		}
	}
}
