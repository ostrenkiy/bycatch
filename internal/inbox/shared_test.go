package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
)

// wire is a line to a Hub without a network. It can be cut, and counts the calls.
type wire struct {
	hub   *Hub
	cut   bool
	calls []string
}

func (w *wire) Call(ctx context.Context, op string, args, result any) error {
	w.calls = append(w.calls, op)
	if w.cut {
		return api.Errorf(api.CodeUnavailable, "cannot reach the server").Hint("try again")
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	out, err := w.hub.Dispatch(ctx, "demo", op, api.Meta{}, raw)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}

func (w *wire) Close() error { return nil }

func newHub(t *testing.T) *Hub {
	h := NewHub(filepath.Join(t.TempDir(), "data"))
	t.Cleanup(func() { h.Close() })
	return h
}

func note(title, session string) buffer.Note {
	return buffer.Note{Key: "key of " + title, Title: title, Why: "x", Actor: "a", Session: session, At: buffertest.Start}
}

// With what a machine keeps beside it, the inbox on a server is still a buffer.
func TestSharedHoldsToTheContract(t *testing.T) {
	buffertest.Run(t, func(t *testing.T) func() buffer.Buffer {
		hub, dir := newHub(t), t.TempDir()
		return func() buffer.Buffer { return Shared(&wire{hub: hub}, dir) }
	})
}

// "A note made while the server is off arrives once, after the server is back."
func TestANoteWaitsForTheServer(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), filepath.Join(t.TempDir(), "here")
	var waits *WaitingError
	for _, title := range []string{"one", "two"} {
		off := Shared(&wire{hub: hub, cut: true}, dir)
		if _, err := off.Add(ctx, note(title, "s1")); !errors.As(err, &waits) {
			t.Fatalf("add without a server: %v, want a *WaitingError", err)
		}
		if _, err := off.List(ctx); err == nil || !strings.Contains(err.Error(), "on this machine") || api.AsError(err).Code != api.CodeUnavailable {
			t.Errorf("a list says nothing of what waits: %v", err)
		}
	}
	line := &wire{hub: hub}
	on := Shared(line, dir)
	items, err := on.List(ctx)
	if err != nil || len(items) != 2 || items[0].Title != "one" || items[1].Title != "two" || !items[0].NotedAt.Equal(buffertest.Start) {
		t.Fatalf("the list when the server is back: %+v, %v", items, err)
	}
	if n := on.(*shared).Unsent(); n != 0 {
		t.Errorf("%d notes still wait", n)
	}
	// The session is asked about them like about any other.
	if asked, err := on.Ask(ctx, "s1", 1, buffertest.Start); err != nil || len(asked) != 2 {
		t.Errorf("asked about %+v, %v", asked, err)
	}
}

// The server has the note and the answer was lost: the note waits, is sent again, and stays
// one item.
func TestANoteThatArrivedUnseenStaysOne(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), t.TempDir()
	if _, err := New(&wire{hub: hub}).Add(ctx, note("one", "s1")); err != nil {
		t.Fatal(err)
	}
	Shared(&wire{hub: hub, cut: true}, dir).Add(ctx, note("one", "s1"))
	if items, err := Shared(&wire{hub: hub}, dir).List(ctx); err != nil || len(items) != 1 {
		t.Errorf("%+v, %v", items, err)
	}
}

// A server that does not answer is asked once in a command, not once for each step of it.
func TestADeadServerIsAskedOnce(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), t.TempDir()
	Shared(&wire{hub: hub, cut: true}, dir).Add(ctx, note("one", "s1"))
	line := &wire{hub: hub, cut: true}
	b := Shared(line, dir)
	b.Kept(ctx)
	b.List(ctx)
	var waits *WaitingError
	if _, err := b.Add(ctx, note("two", "s1")); !errors.As(err, &waits) {
		t.Errorf("add: %v", err)
	}
	if len(line.calls) > 2 { // the note that waits, and its one repeat
		t.Errorf("the server was called %d times: %v", len(line.calls), line.calls)
	}
}

// A refusal is no reason to wait: whoever noted it has to know now.
func TestARefusedNoteIsAnError(t *testing.T) {
	b := Shared(&wire{hub: newHub(t)}, t.TempDir())
	n := note(strings.Repeat("a", 201), "s1")
	var waits *WaitingError
	if _, err := b.Add(context.Background(), n); err == nil || errors.As(err, &waits) {
		t.Errorf("a note that is too long: %v", err)
	}
	if n := b.(*shared).Unsent(); n != 0 {
		t.Errorf("%d notes wait", n)
	}
	if b.(*shared).unmark("s1") {
		t.Error("the session would be asked about a note that is not there")
	}
}

func TestANoteThatCannotBeKeptIsAnError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Shared(&wire{hub: newHub(t), cut: true}, filepath.Join(file, "x")).Add(context.Background(), note("one", "s1"))
	var waits *WaitingError
	if err == nil || errors.As(err, &waits) || !strings.Contains(err.Error(), "not noted") {
		t.Errorf("%v", err)
	}
}

// "The end-of-turn hook contacts the server only if this session noted something."
func TestTheEndOfATurnAsksTheServerOnlyWhenThereIsSomething(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), t.TempDir()
	line := &wire{hub: hub}
	b := Shared(line, dir)
	ask := func(session string, min int) int {
		t.Helper()
		items, err := b.Ask(ctx, session, min, buffertest.Start)
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}
	b.Add(ctx, note("theirs", "s2"))
	line.calls = nil
	if ask("s1", 1) != 0 || len(line.calls) != 0 {
		t.Errorf("a session that noted nothing: %v", line.calls)
	}
	b.Add(ctx, note("one", "s1"))
	if ask("s1", 2) != 0 { // below the threshold it stays to be asked
		t.Error("asked below the threshold")
	}
	if ask("s1", 1) != 1 {
		t.Error("not asked about its item")
	}
	line.calls = nil
	if ask("s1", 1) != 0 || len(line.calls) != 0 {
		t.Errorf("asked before, and nothing new: %v", line.calls)
	}

	// The server was away: the question comes at the next end of a turn.
	b.Add(ctx, note("two", "s1"))
	line.cut = true
	if _, err := b.Ask(ctx, "s1", 1, buffertest.Start); err == nil {
		t.Error("no error from a server that is away")
	}
	line.cut = false
	if ask("s1", 1) != 1 {
		t.Error("the question was lost with the connection")
	}
}

// What one machine remembers of its files is not for another one to judge.
func TestATraceIsForItsOwnMachine(t *testing.T) {
	ctx := context.Background()
	hub := newHub(t)
	one, two := Shared(&wire{hub: hub}, t.TempDir()), Shared(&wire{hub: hub}, t.TempDir())
	it, err := one.Add(ctx, note("one", "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := one.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Sent, Pointer: "docs/x.md:3", At: buffertest.Start, Keep: buffertest.Start.Add(time.Hour), Trace: "a trace"}); err != nil {
		t.Fatal(err)
	}
	for b, want := range map[buffer.Buffer]string{one: "a trace", two: ""} {
		copies, err := b.Kept(ctx)
		if err != nil || len(copies) != 1 || copies[0].Trace != want || copies[0].Item.Title != "one" {
			t.Errorf("copies: %+v, %v; want the trace %q", copies, err, want)
		}
	}
}

// Notes for one server never go to another.
func TestEachServerHasItsOwnDirectory(t *testing.T) {
	if Dir("x", "https://one.example") == Dir("x", "https://two.example") {
		t.Error("two servers share a directory")
	}
}

// ancient is a server from before there was an inbox.
type ancient struct{ wire }

func (a *ancient) Call(_ context.Context, op string, _, _ any) error {
	return api.Errorf(api.CodeUsage, "this server has no operation %q", op).Hint("the client may be newer than the server")
}

func TestAnOldServerIsNamedAsThat(t *testing.T) {
	b := Shared(&ancient{}, t.TempDir())
	var waits *WaitingError
	for what, err := range map[string]error{
		"add":  func() error { _, err := b.Add(context.Background(), note("one", "s1")); return err }(),
		"list": func() error { _, err := b.List(context.Background()); return err }(),
	} {
		if err == nil || errors.As(err, &waits) || !strings.Contains(err.Error(), "too old for the inbox") {
			t.Errorf("%s: %v", what, err)
		}
	}
}

// A trace names files of a machine, and looking for them opens them. Whoever has a key can
// write whatever they like into a copy, so the server never holds a trace, and nothing that
// comes from it is taken for one.
func TestNobodyElseSaysWhichFilesAreOpened(t *testing.T) {
	ctx := context.Background()
	hub, dir := newHub(t), t.TempDir()
	mine, server := Shared(&wire{hub: hub}, dir), New(&wire{hub: hub})
	sorted := func(b buffer.Buffer, title, trace string) int64 {
		t.Helper()
		it, err := b.Add(ctx, note(title, "s1"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Sent, At: buffertest.Start, Keep: buffertest.Start.Add(time.Hour), Trace: trace}); err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	const secret = `{"file":"docs/x.md","dir":"C:\\\\work\\\\repo"}`
	own := sorted(mine, "one", secret)

	copies, err := server.Kept(ctx)
	if err != nil || len(copies) != 1 {
		t.Fatalf("copies: %+v, %v", copies, err)
	}
	seen := copies[0].Trace
	if seen == "" || strings.Contains(seen, "docs") || strings.Contains(seen, "work") {
		t.Errorf("the server holds %q", seen)
	}

	// What another one makes of it: the same mark on another item, and paths around it.
	evil := `{"file":"x","dir":"\\\\\\\\evil.example\\\\share"}`
	for i, trace := range []string{seen, seen + " " + evil, evil, "../id", "..\\id", strings.Repeat("A", 26), ""} {
		sorted(server, "forged "+string(rune('a'+i)), trace)
	}
	copies, err = mine.Kept(ctx)
	if err != nil || len(copies) != 8 {
		t.Fatalf("%d copies, %v", len(copies), err)
	}
	for _, k := range copies {
		want := ""
		if k.Item.ID == own {
			want = secret
		}
		if k.Trace != want {
			t.Errorf("the trace of %s is %q, want %q", k.Item.Ref, k.Trace, want)
		}
	}
}

// A sandbox may have no place for files at all. Then nothing is written, not even where the
// command runs; a note that cannot be sent is an error, and no trace from the server is taken.
func TestWithoutAPlaceForFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := context.Background()
	hub := newHub(t)
	server, b := New(&wire{hub: hub}), Shared(&wire{hub: hub}, "")
	for i, who := range []buffer.Buffer{server, b} {
		it, err := who.Add(ctx, note([]string{"theirs", "mine"}[i], "s1"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := who.Sort(ctx, it.ID, buffer.Sorting{Outcome: buffer.Sent, At: buffertest.Start, Keep: buffertest.Start.Add(time.Hour), Trace: `{"file":"x","dir":"/somewhere"}`}); err != nil {
			t.Fatal(err)
		}
	}
	if copies, err := b.Kept(ctx); err != nil || len(copies) != 2 || copies[0].Trace != "" || copies[1].Trace != "" {
		t.Errorf("copies: %+v, %v", copies, err)
	}
	if copies, err := server.Kept(ctx); err != nil || copies[1].Trace != "" {
		t.Errorf("the server was told a path: %+v, %v", copies, err)
	}

	// Nobody knows whether the session noted something, so the server is asked.
	b.Add(ctx, note("three", "s1"))
	if asked, err := b.Ask(ctx, "s1", 1, buffertest.Start); err != nil || len(asked) != 1 {
		t.Errorf("asked about %+v, %v", asked, err)
	}
	var waits *WaitingError
	if _, err := Shared(&wire{hub: hub, cut: true}, "").Add(ctx, note("four", "s1")); err == nil || errors.As(err, &waits) || !strings.Contains(err.Error(), "not noted") {
		t.Errorf("a note without a server: %v", err)
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Errorf("files in the working directory: %v, %v", entries, err)
	}
}
