package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/client"
)

// A client from before v0.7 asks for the task tracker in every session, by its hooks. It must get an
// answer that it says nothing about; what a person asks for gets the reason and the way on.
func TestAnOldClientAsksForTheTracker(t *testing.T) {
	core := &fakeCore{}
	hc := client.NewHTTP(start(t, core, Options{}).URL, testToken, "demo", testMeta)
	defer hc.Close()
	for _, op := range []string{"prime", "session_start", "session_end"} {
		var res map[string]any
		if err := hc.Call(context.Background(), op, map[string]any{"session_source": "resume"}, &res); err != nil {
			t.Errorf("%s: %v", op, err)
		}
		// Lists, not null: the old client reads them as such.
		if raw, _ := json.Marshal(res); strings.Contains(string(raw), "null") || !strings.Contains(string(raw), `"released":[]`) {
			t.Errorf("%s: %s", op, raw)
		}
	}
	for op := range oldOps {
		err := hc.Call(context.Background(), op, nil, nil)
		if e, ok := err.(*api.Error); !ok || e.Code != api.CodeRefused || !strings.Contains(e.Message, "tracker is gone") || len(e.Hints) != 2 {
			t.Errorf("%s: %v", op, err)
		}
	}
	// The script that updates a server tries the new version with this question.
	for _, name := range []string{"bycatch-update", "tq-update"} {
		updater := client.NewHTTP(start(t, core, Options{}).URL, testToken, "demo", api.Meta{Actor: name, Kind: api.KindAgent, Session: name})
		if err := updater.Call(context.Background(), "ready", struct{}{}, nil); err != nil {
			t.Errorf("%s asks for the ready tasks: %v", name, err)
		}
		updater.Close()
	}
	if core.count() != 0 {
		t.Errorf("%d questions for the tracker reached the inbox", core.count())
	}
}
