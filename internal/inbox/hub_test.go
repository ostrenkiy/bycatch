package inbox

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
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
