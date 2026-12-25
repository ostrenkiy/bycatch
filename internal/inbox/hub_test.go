package inbox

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Whoever has a key can ask for any name. The server remembers the inboxes that are there,
// and not every name it was asked for.
func TestTheHubRemembersOnlyInboxesThatExist(t *testing.T) {
	ctx := context.Background()
	h := NewHub(t.TempDir())
	defer h.Close()
	call := func(project, op, args string) {
		t.Helper()
		if _, err := h.Dispatch(ctx, project, op, api.Meta{}, json.RawMessage(args)); err != nil {
			t.Fatalf("%s of %s: %v", op, project, err)
		}
	}
	for _, name := range []string{"a", "b", "c"} {
		call(name, opList, `{}`)
	}
	if len(h.open) != 0 {
		t.Errorf("%d inboxes are open after reading ones that do not exist", len(h.open))
	}
	call("a", opAdd, `{"note":{"title":"Tune the cache","at":"2026-12-24T00:00:00Z"}}`)
	call("a", opList, `{}`)
	if len(h.open) != 1 {
		t.Errorf("%d inboxes are open, want the one that exists", len(h.open))
	}
}

func TestAClosedHubRefuses(t *testing.T) {
	h := NewHub(t.TempDir())
	h.Close()
	_, err := h.Dispatch(context.Background(), "a", opList, api.Meta{}, json.RawMessage(`{}`))
	if err == nil || api.AsError(err).Code != api.CodeUnavailable {
		t.Errorf("a call after the end: %v, want unavailable", err)
	}
}

// A time that JSON can carry in and not out again would be stored, and every later list that
// has it would fail, for everybody. A duration that overflows would block an item for good.
func TestTimesAreBounded(t *testing.T) {
	ctx := context.Background()
	h := NewHub(t.TempDir())
	defer h.Close()
	call := func(op, args string) error {
		_, err := h.Dispatch(ctx, "a", op, api.Meta{}, json.RawMessage(args))
		return err
	}
	if err := call(opAdd, `{"note":{"title":"Tune the cache","at":"2026-12-24T00:00:00Z"}}`); err != nil {
		t.Fatal(err)
	}
	for _, at := range []string{"9999-12-31T23:59:59-23:00", "0000-01-01T00:00:00+23:00", "1969-12-31T00:00:00Z"} {
		for op, args := range map[string]string{
			opAdd:        `{"note":{"title":"x","at":"T"}}`,
			opUpdate:     `{"id":1,"change":{"failure":"x","failed_at":"T"}}`,
			opSort:       `{"id":1,"sorting":{"outcome":"done","at":"T"}}`,
			opSort + " ": `{"id":1,"sorting":{"outcome":"done","at":"2026-12-24T00:00:00Z","keep":"T"}}`,
			opMissed:     `{"copy":1,"at":"T"}`,
			opAsk:        `{"session":"s","min":1,"at":"T"}`,
			opEndSession: `{"end":{"session":"s","actor":"a","ended_at":"T","left":0}}`,
		} {
			err := call(strings.TrimSpace(op), strings.ReplaceAll(args, `"T"`, `"`+at+`"`))
			if err == nil || api.AsError(err).Code != api.CodeUsage {
				t.Errorf("%s at %s: %v, want a usage error", op, at, err)
			}
		}
	}
	// What has to have a time is refused without one.
	for op, args := range map[string]string{
		opAdd:        `{"note":{"title":"x"}}`,
		opSort:       `{"id":1,"sorting":{"outcome":"done"}}`,
		opAsk:        `{"session":"s","min":1,"at":"0001-01-01T00:00:00Z"}`,
		opEndSession: `{"end":{"session":"s","actor":"a","ended_at":"0001-01-01T00:00:00Z","left":0}}`,
	} {
		if err := call(op, args); err == nil || api.AsError(err).Code != api.CodeUsage {
			t.Errorf("%s without a time: %v, want a usage error", op, err)
		}
	}
	for _, ms := range []string{"-1", "0", "-9223372036854776", "-9223372036854775808", "9223372036854775807"} {
		if err := call(opReserve, `{"id":1,"holder":"a","for_ms":`+ms+`}`); err == nil || api.AsError(err).Code != api.CodeUsage {
			t.Errorf("reserve for %s ms: %v, want a usage error", ms, err)
		}
	}
	if err := call(opList, `{}`); err != nil {
		t.Errorf("the list afterwards: %v", err)
	}
}

// The names that a moved note brings along are the sender's word. Only the key it came with is
// known, and also one without a name is no reason to take the word for more.
func TestNamesOfAMovedNoteAreMarked(t *testing.T) {
	for key, want := range map[string][4]string{ // By and AnswerBy: with names of others, and with none
		"laptop": {"cloud via laptop", "ana via laptop", "laptop", "laptop"},
		"":       {"cloud via a key without a name", "ana via a key without a name", "", ""},
	} {
		h := NewHub(t.TempDir())
		ctx := WithKey(t.Context(), key)
		b := New(hubLine{h, ctx})
		it := func(key, by, answerBy string) buffer.Whole {
			return buffer.Whole{Item: buffer.Item{Key: key, Title: "x", Approved: "ana", By: by, AnswerBy: answerBy, NotedAt: time.Unix(1.8e9, 0)}}
		}
		if _, err := b.Put(ctx, []buffer.Whole{it("1", "cloud", "ana"), it("2", "", "")}); err != nil {
			t.Fatal(err)
		}
		got, err := b.List(ctx)
		if err != nil || len(got) != 2 {
			t.Fatal(got, err)
		}
		if have := [4]string{got[0].By, got[0].AnswerBy, got[1].By, got[1].AnswerBy}; have != want {
			t.Errorf("key %q: %q, want %q", key, have, want)
		}
		h.Close()
	}
}

type hubLine struct {
	h   *Hub
	ctx context.Context
}

func (l hubLine) Call(_ context.Context, op string, args, result any) error {
	data, _ := json.Marshal(args)
	out, err := l.h.Dispatch(l.ctx, "a", op, api.Meta{}, data)
	if err != nil {
		return err
	}
	return json.Unmarshal(out, result)
}
func (hubLine) Close() error { return nil }

func TestARequestBringsAFewNotesAndItsAnswerIsShort(t *testing.T) {
	h := NewHub(t.TempDir())
	defer h.Close()
	put := func(items ...buffer.Whole) (string, error) {
		data, _ := json.Marshal(putArgs{items})
		out, err := h.Dispatch(t.Context(), "a", opPut, api.Meta{}, data)
		return string(out), err
	}
	it := func(i int) buffer.Whole {
		return buffer.Whole{Item: buffer.Item{Key: strconv.Itoa(i), Title: "x", Why: strings.Repeat("y", 3000), NotedAt: time.Unix(1.8e9, 0)}}
	}
	var many []buffer.Whole
	for i := range maxPut + 1 {
		many = append(many, it(i))
	}
	for name, items := range map[string][]buffer.Whole{"too many": many, "one twice": {it(1), it(1)}} {
		if _, err := put(items...); err == nil || api.AsError(err).Code != api.CodeUsage {
			t.Errorf("%s: %v", name, err)
		}
	}
	for range 2 { // new, and there already
		if out, err := put(many[:maxPut]...); err != nil || len(out) > 100 {
			t.Errorf("the answer has %d characters, %v", len(out), err)
		}
	}
}
