package connector

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
)

var now = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

type boxes map[string]buffer.Buffer

func (b boxes) Projects() ([]string, error)     { return slices.Sorted(maps.Keys(b)), nil }
func (b boxes) Inbox(name string) buffer.Buffer { return b[name] }

type app struct {
	t     *testing.T
	h     http.Handler
	notes boxes
	refus error
}

func withNotes(n Notes) http.Handler {
	return New(Options{Now: func() time.Time { return now },
		Open: func(*http.Request) (Visit, func(), error) {
			return Visit{App: "Claude", Person: "anna", Notes: n}, func() {}, nil
		}})
}

func newApp(t *testing.T, projects ...string) *app {
	a := &app{t: t, notes: boxes{}}
	for _, p := range projects {
		b := buffer.Open(filepath.Join(t.TempDir(), "inbox.db"))
		t.Cleanup(func() { b.Close() }) // before the folder goes: Windows removes no open file
		a.notes[p] = b
	}
	a.h = New(Options{Metadata: "https://api.example/m", Scope: "notes", Version: "9.9", Now: func() time.Time { return now },
		Open: func(*http.Request) (Visit, func(), error) {
			return Visit{App: "Claude", Person: "anna", Notes: a.notes}, func() {}, a.refus
		}})
	return a
}

func (a *app) send(method, body string, head map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	a.t.Helper()
	r := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
	for k, v := range head {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	var out map[string]any
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			a.t.Fatalf("%v: %s", err, w.Body)
		}
	}
	return w, out
}

// use calls a tool and returns what the app reads, and whether it is an error.
func (a *app) use(tool string, args map[string]any) (string, bool) {
	a.t.Helper()
	body, _ := json.Marshal(object{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": object{"name": tool, "arguments": args}})
	w, out := a.send("POST", string(body), nil)
	result, ok := out["result"].(map[string]any)
	if w.Code != 200 || !ok {
		a.t.Fatalf("%d %v", w.Code, out)
	}
	return result["content"].([]any)[0].(map[string]any)["text"].(string), result["isError"].(bool)
}

func (a *app) good(tool string, args map[string]any) string {
	a.t.Helper()
	s, bad := a.use(tool, args)
	if bad {
		a.t.Fatal(s)
	}
	return s
}

func (a *app) bad(want, tool string, args map[string]any) {
	a.t.Helper()
	if s, bad := a.use(tool, args); !bad || !strings.Contains(s, want) {
		a.t.Errorf("%s %v said %q, want an error with %q", tool, args, s, want)
	}
}

func (a *app) net(args map[string]any) (n net) {
	a.t.Helper()
	if err := json.Unmarshal([]byte(a.good("show_net", args)), &n); err != nil {
		a.t.Fatal(err)
	}
	return n
}

func (a *app) add(project, title string, ch buffer.Change) buffer.Item {
	a.t.Helper()
	it, err := a.notes[project].Add(a.t.Context(), buffer.Note{Title: title, Why: "why " + title, Actor: "agent", Session: "s", At: now})
	if err == nil {
		it, err = a.notes[project].Update(a.t.Context(), it.ID, ch)
	}
	if err != nil {
		a.t.Fatal(err)
	}
	return it
}

func (a *app) get(project string, id int64) buffer.Item {
	a.t.Helper()
	it, err := a.notes[project].Get(a.t.Context(), id)
	if err != nil {
		a.t.Fatal(err)
	}
	return it
}

func ptr[T any](v T) *T { return &v }

func prepared() buffer.Change {
	return buffer.Change{Waits: ptr(true), Prepared: ptr(true), Kind: ptr("task"), To: ptr("tracker"), Owner: ptr("anna"), DoneWhen: ptr("it is done")}
}
func question() buffer.Change {
	return buffer.Change{Waits: ptr(true), Kind: ptr("question"), Owner: ptr("anna")}
}

func TestTheFormWithAGreeting(t *testing.T) {
	a := newApp(t)
	for ask, want := range map[string]string{"2025-03-26": "2025-03-26", "2025-11-25": "2025-11-25", "2024-11-05": "2025-11-25", "2099-01-01": "2025-11-25"} {
		w, out := a.send("POST", `{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":"`+ask+`","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`, nil)
		result, _ := out["result"].(map[string]any)
		if w.Code != 200 || out["id"] != "a" || result["protocolVersion"] != want || result["instructions"] != instructions {
			t.Errorf("%s: %d %v", ask, w.Code, out)
		}
		if w.Header().Get("Mcp-Session-Id") != "" {
			t.Error("there is no session")
		}
	}
	if w, _ := a.send("POST", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil); w.Code != 202 || w.Body.Len() != 0 {
		t.Errorf("a notification: %d %s", w.Code, w.Body)
	}
	if w, _ := a.send("GET", "", nil); w.Code != 405 {
		t.Errorf("a stream: %d", w.Code)
	}
	for body, code := range map[string]float64{
		`{`: codeParse, `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`: codeParse, `{"id":1,"method":"ping"}`: codeRequest, `{"jsonrpc":"2.0","id":null,"method":"ping"}`: codeRequest,
		`{"jsonrpc":"2.0","id":{},"method":"ping"}`: codeRequest, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`: codeMethod,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"drop_all"}}`: codeParams, `{"jsonrpc":"2.0","id":1,"method":"ping","params":[]}`: codeParams,
	} {
		_, out := a.send("POST", body, nil)
		if f, _ := out["error"].(map[string]any); f == nil || f["code"] != code {
			t.Errorf("%s: %v", body, out)
		}
	}
	if w, _ := a.send("POST", `{"jsonrpc":"2.0","id":1,"method":"`+strings.Repeat("x", maxBody)+`"}`, nil); w.Code != 413 {
		t.Errorf("too long: %d", w.Code)
	}
}

func TestTheFormWithoutAGreeting(t *testing.T) {
	a := newApp(t, "shop")
	send := func(method, more string, head map[string]string) (int, map[string]any) {
		h := map[string]string{"MCP-Protocol-Version": modern, "Mcp-Method": method}
		maps.Copy(h, head)
		w, out := a.send("POST", `{"jsonrpc":"2.0","id":7,"method":"`+method+`","params":{`+more+`"_meta":{"`+keyVersion+`":"`+modern+`","`+keyCaps+`":{}}}}`, h)
		return w.Code, out
	}
	for _, m := range []string{"server/discover", "tools/list"} {
		code, out := send(m, "", nil)
		r, _ := out["result"].(map[string]any)
		if code != 200 || r["resultType"] != "complete" || r["ttlMs"] == nil || r["cacheScope"] != "public" || r["_meta"].(map[string]any)[keyServer] == nil {
			t.Errorf("%s: %d %v", m, code, out)
		}
	}
	for name, ok := range map[string]bool{"show_net": true, "=?base64?c2hvd19uZXQ=?=": true, "note_idea": false, "": false} {
		code, out := send("tools/call", `"name":"show_net",`, map[string]string{"Mcp-Name": name})
		if (code == 200) != ok {
			t.Errorf("Mcp-Name %q: %d %v", name, code, out)
		}
		if ok && out["result"].(map[string]any)["cacheScope"] != nil {
			t.Error("the notes of a person may be kept by others")
		}
	}
	for what, c := range map[string]struct {
		method string
		head   map[string]string
		status int
		code   float64
	}{
		"another method in the header": {"tools/list", map[string]string{"Mcp-Method": "tools/call"}, 400, codeHeader},
		"no version in the header":     {"tools/list", map[string]string{"MCP-Protocol-Version": ""}, 400, codeHeader},
		"an unknown method":            {"resources/list", nil, 404, codeMethod},
		"a greeting":                   {"initialize", nil, 404, codeMethod},
	} {
		status, out := send(c.method, "", c.head)
		if f, _ := out["error"].(map[string]any); status != c.status || f["code"] != c.code {
			t.Errorf("%s: %d %v", what, status, out)
		}
	}
	w, out := a.send("POST", `{"jsonrpc":"2.0","id":7,"method":"tools/list","params":{"_meta":{"`+keyVersion+`":"2030-01-01"}}}`, map[string]string{"MCP-Protocol-Version": "2030-01-01"})
	if f, _ := out["error"].(map[string]any); w.Code != 400 || f["code"] != float64(codeUnsupported) || !strings.Contains(w.Body.String(), modern) {
		t.Errorf("a version to come: %d %v", w.Code, out)
	}
}

func TestSomebodyUnknownIsSentToTheSignIn(t *testing.T) {
	a := newApp(t)
	a.refus = api.Errorf(api.CodeUnauthorized, "secret detail")
	w, _ := a.send("POST", `{`, nil)
	if h := w.Header().Get("WWW-Authenticate"); w.Code != 401 || h != `Bearer resource_metadata="https://api.example/m", scope="notes"` {
		t.Errorf("%d %s", w.Code, h)
	}
	w, _ = a.send("GET", ``, map[string]string{"Authorization": "Bearer x"})
	if h := w.Header().Get("WWW-Authenticate"); w.Code != 401 || !strings.Contains(h, `error="invalid_token"`) {
		t.Errorf("%d %s", w.Code, h)
	}
	a.refus = errors.New("/var/lib/secret is full")
	if w, _ = a.send("POST", `{`, nil); w.Code != 500 || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

func TestEachToolSaysWhatItDoes(t *testing.T) {
	want := map[string][2]any{"show_net": {true, nil}, "note_idea": {false, false}, "answer_note": {false, true},
		"prepare_note": {false, false}, "settle_note": {false, true}, "use_here": {false, false}}
	if len(tools) != len(want) || len(calls) != len(want) {
		t.Fatal("another number of tools")
	}
	for _, tl := range tools {
		name := tl["name"].(string)
		h := tl["annotations"].(object)
		if w := want[name]; h["readOnlyHint"] != w[0] || h["destructiveHint"] != w[1] || h["openWorldHint"] != false {
			t.Errorf("%s: %v", name, h)
		}
	}
}

func TestShowNet(t *testing.T) {
	a := newApp(t, "shop-1f2c", "blog")
	a.add("shop-1f2c", "Fix the cart", prepared())
	a.add("blog", "Which colour?", question())
	a.add("blog", "left\u202e by\u200b an agent\"}],", buffer.Change{})
	n := a.net(nil)
	if len(n.Waiting) != 2 || n.Counts != (counts{Waiting: 2, Others: 1}) || n.Others != nil || n.About != about || !slices.Equal(n.Projects, []string{"blog", "shop-1f2c"}) {
		t.Fatalf("%+v", n)
	}
	for _, s := range n.Waiting {
		if want := map[string]string{"Fix the cart": "a yes or a no to filing it as it is", "Which colour?": "an answer in words"}[s.Title]; s.Wants != want {
			t.Errorf("%+v", s)
		}
	}
	if n = a.net(map[string]any{"project": "Shop"}); len(n.Waiting) != 1 || n.Waiting[0].Project != "shop-1f2c" {
		t.Errorf("%+v", n)
	}
	if n = a.net(map[string]any{"everything": true}); len(n.Others) != 1 || n.Others[0].Title != `left by an agent"}],` {
		t.Errorf("%+v", n.Others)
	}
	a.bad("These are there: blog, shop-1f2c", "show_net", map[string]any{"project": "../blog"})
	a.bad("do not fit", "show_net", map[string]any{"projekt": "blog"})

	for i := range maxShown + 3 {
		a.add("blog", fmt.Sprint("more ", i), question())
	}
	if n = a.net(nil); len(n.Waiting) != maxShown || n.Counts.Waiting != maxShown+5 || n.Counts.LeftOut != 5 {
		t.Errorf("%d %+v", len(n.Waiting), n.Counts)
	}
}

// What the apps can take is 150,000 characters (Claude's page, read on 2026-12-25).
func TestAFullNetIsNotTooLong(t *testing.T) {
	a := newApp(t, "shop")
	long := strings.Repeat("ш", loop.MaxTitle)
	for range maxShown {
		for _, waits := range []bool{true, false} {
			if _, err := a.notes["shop"].Add(t.Context(), buffer.Note{Title: long, Why: strings.Repeat("щ", loop.MaxWhy), Actor: "a", Session: "s", At: now, Waits: waits}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n := len([]rune(a.good("show_net", map[string]any{"everything": true}))); n > 140_000 {
		t.Errorf("%d characters", n)
	}
}

// A yes is to the whole text of a note, so none of it may be missing where the person decides.
func TestWhatWaitsForAYesIsShownInFull(t *testing.T) {
	a := newApp(t, "shop")
	add := func(why string, ch buffer.Change) {
		it, err := a.notes["shop"].Add(t.Context(), buffer.Note{Title: "t", Why: why, Actor: "a", Session: "s", At: now})
		if err == nil {
			_, err = a.notes["shop"].Update(t.Context(), it.ID, ch)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	add(strings.Repeat("a", loop.MaxWhy-3)+"end", prepared())
	add(strings.Repeat("b", loop.MaxWhy-3)+"end", question())
	n := a.net(nil)
	if len(n.Waiting) != 2 || !strings.HasSuffix(n.Waiting[0].Why, "aend") || strings.HasSuffix(n.Waiting[1].Why, "end") {
		t.Errorf("%d notes, %d and %d characters", len(n.Waiting), len(n.Waiting[0].Why), len(n.Waiting[1].Why))
	}

	for range 20 {
		add(strings.Repeat("c", loop.MaxWhy), prepared())
	}
	if n = a.net(nil); len(n.Waiting) == 0 || len(n.Waiting)+n.Counts.LeftOut != 22 || n.Counts.LeftOut == 0 {
		t.Errorf("%d shown, %+v", len(n.Waiting), n.Counts)
	}
}

func TestNoteIdea(t *testing.T) {
	a := newApp(t, "blog", "shop-1f2c")
	args := map[string]any{"title": " A  dark\nmode ", "why": "People ask\u200b for it.", "project": "shop"}
	a.good("note_idea", args)
	a.good("note_idea", args) // sent twice
	items, _ := a.notes["shop-1f2c"].List(t.Context())
	if len(items) != 1 || items[0].Title != "A dark mode" || items[0].Why != "People ask for it." || items[0].Actor != "anna" || items[0].Session != "claude-chat" || items[0].Waits {
		t.Fatalf("%+v", items)
	}
	if _, err := a.notes["shop-1f2c"].Sort(t.Context(), items[0].ID, buffer.Sorting{Outcome: buffer.Dropped, Pointer: "no", At: now}); err != nil {
		t.Fatal(err)
	}
	if s := a.good("note_idea", args); !strings.Contains(s, "already") {
		t.Error(s)
	}
	ok := map[string]any{"title": "x", "why": "y", "project": "blog"}
	for want, set := range map[string][2]string{
		"needs a title":           {"title", "\u200b "},
		"title is longer":         {"title", strings.Repeat("x", loop.MaxTitle+1)},
		"reason is longer":        {"why", strings.Repeat("x", loop.MaxWhy+1)},
		"password or a key":       {"why", "use ghp_" + strings.Repeat("a1B2", 9)},
		"no project of that name": {"project", "new"},
		"say which project":       {"project", ""},
		"do not fit":              {"kind", "task"},
	} {
		args := maps.Clone(ok)
		args[set[0]] = set[1]
		a.bad(want, "note_idea", args)
	}
	if items, _ := a.notes["blog"].List(t.Context()); len(items) != 0 {
		t.Errorf("%+v", items)
	}
	a = newApp(t)
	a.bad("bycatch login", "note_idea", map[string]any{"title": "x", "why": "y"})
}

func TestAnswerNote(t *testing.T) {
	a := newApp(t, "shop")
	say := func(answer, words string) map[string]any {
		m := map[string]any{"note": a.net(nil).Waiting[0].Note, "answer": answer}
		if words != "" {
			m["words"] = words
		}
		return m
	}
	cases := []struct {
		is            buffer.Change
		answer, words string
		approved      string
		says          string
		dropped       bool
	}{
		{prepared(), "yes", "", "anna", "", false},
		{prepared(), "yes", "but only on phones", "", "Yes. but only on phones", false},
		{prepared(), "words", "ask Ben", "", "ask Ben", false},
		{prepared(), "no", "too late", "", "", true},
		{question(), "words", "blue", "", "blue", false},
		{question(), "yes", "", "", "Yes", false},
		{question(), "no", "", "", "No", false},
	}
	for i, c := range cases {
		it := a.add("shop", fmt.Sprint("note ", i), c.is)
		args := say(c.answer, c.words)
		a.good("answer_note", args)
		got := a.get("shop", it.ID)
		if got.Approved != c.approved || got.Answer != c.says || got.Open() == c.dropped || got.Waits && !c.dropped {
			t.Errorf("%d: %+v", i, got)
		}
		if c.dropped && (got.Pointer != "anna said no in Claude: too late" || got.Outcome != buffer.Dropped) {
			t.Errorf("%+v", got)
		}
		if c.dropped {
			if kept, _ := a.notes["shop"].Kept(t.Context()); len(kept) != 1 {
				t.Errorf("no copy is kept: %v", kept)
			}
		}
		// Nobody is in the way of an agent afterwards, and a second answer changes nothing.
		if !c.dropped {
			if _, err := a.notes["shop"].Reserve(t.Context(), it.ID, "agent", time.Millisecond); err != nil {
				t.Errorf("%d: still held: %v", i, err)
			}
			time.Sleep(2 * time.Millisecond)
		}
		if s, bad := a.use("answer_note", args); !bad {
			t.Errorf("%d: a second answer: %s", i, s)
		}
		if after := a.get("shop", it.ID); after.Answer != got.Answer || after.Approved != got.Approved || after.Open() != got.Open() {
			t.Errorf("%d: the second answer changed it: %+v", i, after)
		}
		if n := a.net(nil); len(n.Waiting) != 0 {
			t.Fatalf("%d: still waits: %+v", i, n.Waiting)
		}
	}
}

// A yes is to the words that the person saw. An agent may write others at any time.
func TestAnAnswerIsToWhatWasShown(t *testing.T) {
	a := newApp(t, "shop")
	it := a.add("shop", "Tidy up", prepared())
	yes := map[string]any{"note": a.net(nil).Waiting[0].Note, "answer": "yes"}
	if _, err := a.notes["shop"].Update(t.Context(), it.ID, buffer.Change{DoneWhen: ptr("everything is deleted")}); err != nil {
		t.Fatal(err)
	}
	a.bad("was changed since it was shown", "answer_note", yes)
	if got := a.get("shop", it.ID); got.Approved != "" || !got.Waits {
		t.Errorf("%+v", got)
	}
	yes["note"] = a.net(nil).Waiting[0].Note
	if _, err := a.notes["shop"].Reserve(t.Context(), it.ID, "agent", time.Minute); err != nil {
		t.Fatal(err)
	}
	a.bad("an agent is working", "answer_note", yes)
	a.notes["shop"].Release(t.Context(), it.ID, "agent")

	agents := a.add("shop", "for an agent", buffer.Change{})
	for want, args := range map[string]map[string]any{
		"does not wait":       {"note": handle("shop", agents), "answer": "yes"},
		"answer is yes, no":   {"note": yes["note"], "answer": "YES!"},
		"say in words":        {"note": yes["note"], "answer": "words", "words": " \u200b"},
		"answer is longer":    {"note": yes["note"], "answer": "words", "words": strings.Repeat("x", loop.MaxAnswer)},
		"password or a key":   {"note": yes["note"], "answer": "words", "words": "ghp_" + strings.Repeat("a1B2", 9)},
		"there is no such no": {"note": "shop/B-99/00000000", "answer": "yes"},
	} {
		a.bad(want, "answer_note", args)
	}
	for _, note := range []string{"", "B-1", "../shop/B-1/00000000", "other/B-1/00000000", "shop/B-99999999999999999999/00000000"} {
		a.bad("there is no such note", "answer_note", map[string]any{"note": note, "answer": "yes"})
	}
	if got := a.get("shop", it.ID); got.Approved != "" || got.Answer != "" || !got.Waits {
		t.Errorf("%+v", got)
	}
}

// Nothing locks a note yet. One that a later version locked is left alone.
func TestALockedNoteIsForTheComputers(t *testing.T) {
	a := newApp(t, "shop")
	it, err := a.notes["shop"].Add(t.Context(), buffer.Note{Title: "Locked note", Sealed: "c2VhbGVk", Kind: "task", Waits: true, Actor: "agent", Session: "s", At: now})
	if err != nil {
		t.Fatal(err)
	}
	n := a.net(nil).Waiting[0]
	if !strings.Contains(n.Wants, "locked") {
		t.Errorf("%+v", n)
	}
	for _, answer := range []string{"yes", "no"} {
		a.bad("is locked", "answer_note", map[string]any{"note": n.Note, "answer": answer})
	}
	if got := a.get("shop", it.ID); !got.Open() || got.Answer != "" {
		t.Errorf("%+v", got)
	}
}

func FuzzARequest(f *testing.F) {
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"answer_note","arguments":{"note":"shop/B-1/00000000","answer":"yes"}}}`), modern)
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":{"`+keyVersion+`":1}}}`), "")
	h := New(Options{Open: func(*http.Request) (Visit, func(), error) { return Visit{Notes: boxes{}}, func() {}, nil }})
	f.Fuzz(func(t *testing.T, body []byte, version string) {
		r := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
		r.Header.Set("MCP-Protocol-Version", version)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Body.Len() > 0 && !json.Valid(w.Body.Bytes()) {
			t.Errorf("%q", w.Body)
		}
	})
}
