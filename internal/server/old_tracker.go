package server

import (
	"encoding/json"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Clients up to v0.6 also ask a server for the task tracker that it had until then. Their hooks do
// so in every session, on the way to the inbox, and must not fail there.

// oldQuiet are the operations that such a client runs by itself. The answer to them is an empty
// tracker, which it says nothing about.
var oldQuiet = map[string]func(name string, meta api.Meta, now time.Time) any{
	"prime":         oldBrief,
	"session_start": oldBrief,
	"session_end": func(string, api.Meta, time.Time) any {
		return map[string]any{"released": []any{}}
	},
}

func oldBrief(name string, meta api.Meta, now time.Time) any {
	none := []any{}
	return map[string]any{
		"project": name, "now": now.UTC().Truncate(time.Second), "actor": meta,
		"claims": none, "released": none, "ready": none, "questions": none, "queue": map[string]int{},
	}
}

// oldOps are the others, which somebody asked for.
var oldOps = map[string]bool{
	"add": true, "claim": true, "show": true, "note": true, "update": true, "done": true, "reopen": true, "cancel": true,
	"ask": true, "answer": true, "ready": true, "groom": true, "digest": true, "query": true, "export": true,
}

// oldUpdaters are the names under which deploy/server-update.sh of up to v0.6 tries a new version
// before it installs it. For each project with a file of the tracker it asks for the ready tasks, and it
// refuses a version that does not answer. A server never renews that script by itself, so it has
// to get past this question for ever. The file itself stays as it is.
var oldUpdaters = map[string]bool{brand.Name + "-update": true, brand.Former + "-update": true}

// oldAnswer is what an operation of the tracker gets. ok is false for any other operation.
func oldAnswer(name, op string, meta api.Meta, now time.Time) (result json.RawMessage, ok bool, err error) {
	if brief := oldQuiet[op]; brief != nil {
		result, err = json.Marshal(brief(name, meta, now))
		return result, true, err
	}
	if !oldOps[op] {
		return nil, false, nil
	}
	if op == "ready" && oldUpdaters[meta.Actor] {
		return json.RawMessage(`{"tasks":[],"total":0,"queue":{}}`), true, nil
	}
	return nil, true, api.Errorf(api.CodeRefused, "the task tracker is gone, and this server keeps the inbox of leftovers").
		Hint("update %s on this computer; a person then gives the project its inbox with %s", brand.Title, brand.Cmd("init")).
		Hint("nothing of the tracker was deleted: whoever runs the server can write it out there with %s", brand.Cmd("export"))
}
