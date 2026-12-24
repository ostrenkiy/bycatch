package inbox

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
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
