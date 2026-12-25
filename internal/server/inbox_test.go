package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

// startInbox serves the inboxes of a new data directory.
func startInbox(t *testing.T) (srv *httptest.Server, dataDir string) {
	t.Helper()
	dataDir = filepath.Join(t.TempDir(), "data")
	hub := inbox.NewHub(dataDir)
	t.Cleanup(func() {
		if err := hub.Close(); err != nil {
			t.Errorf("closing the inboxes: %v", err)
		}
	})
	return start(t, &fakeCore{}, Options{Loopback: true, Inbox: hub}), dataDir
}

func remote(srv *httptest.Server, token, project string) buffer.Buffer {
	return inbox.New(client.NewHTTP(srv.URL, token, project, testMeta))
}

// The brief of the shared inbox: "a client that passes the same contract tests over HTTP".
func TestAnInboxOnAServerHoldsToTheContract(t *testing.T) {
	buffertest.Run(t, func(t *testing.T) func() buffer.Buffer {
		srv, _ := startInbox(t)
		return func() buffer.Buffer { return remote(srv, testToken, "demo") }
	})
}

// Only a note creates an inbox, on a server too: whoever has a key could otherwise fill its
// disk with directories by asking for names.
func TestReadingCreatesNothingOnTheServer(t *testing.T) {
	srv, dataDir := startInbox(t)
	b := remote(srv, testToken, "demo")
	defer b.Close()
	if items, err := b.List(context.Background()); err != nil || len(items) != 0 {
		t.Errorf("list: %v, %v", items, err)
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("reading made the data directory (%v)", err)
	}
}

func TestInboxesOfTwoProjectsAreApart(t *testing.T) {
	ctx := context.Background()
	srv, dataDir := startInbox(t)
	one, two := remote(srv, testToken, "one"), remote(srv, testToken, "two")
	defer one.Close()
	defer two.Close()
	if _, err := one.Add(ctx, buffer.Note{Title: "Tune the cache", Why: "slow", Actor: "a", Session: "s", At: buffertest.Start}); err != nil {
		t.Fatal(err)
	}
	if items, err := two.List(ctx); err != nil || len(items) != 0 {
		t.Errorf("the other project lists %v, %v", items, err)
	}
	// It is the file that Bycatch on that machine would use itself.
	local := buffer.Open(filepath.Join(dataDir, "one", buffer.FileName))
	defer local.Close()
	if items, err := local.List(ctx); err != nil || len(items) != 1 {
		t.Errorf("the file of the project holds %v, %v", items, err)
	}
}

func TestAnInboxNeedsAKey(t *testing.T) {
	srv, _ := startInbox(t)
	for _, token := range []string{"", "wrong-token"} {
		b := remote(srv, token, "demo")
		_, err := b.List(context.Background())
		if err == nil || api.AsError(err).Code != api.CodeUnauthorized {
			t.Errorf("token %q: %v, want unauthorized", token, err)
		}
		b.Close()
	}
}

// Sharing the inbox is a choice of whoever runs the server. One that does not says so, and
// nothing else is done instead.
func TestAServerThatDoesNotShareTheInboxSaysSo(t *testing.T) {
	core := &fakeCore{}
	b := remote(start(t, core, Options{}), testToken, "demo")
	defer b.Close()
	_, err := b.List(context.Background())
	if err == nil || api.AsError(err).Code != api.CodeRefused || !strings.Contains(err.Error(), "does not share the inbox") || !strings.Contains(strings.Join(api.AsError(err).Hints, " "), "--inbox") {
		t.Errorf("list: %v", err)
	}
	if core.count() != 0 {
		t.Error("the operation reached the tracker")
	}
}

// What a caller with a key can send is bounded. The rules of the loop are on the caller's
// side, and the server does not rely on them.
func TestWhatAnInboxRefuses(t *testing.T) {
	srv, dataDir := startInbox(t)
	for what, c := range map[string]struct{ op, args, says string }{
		"an unknown field":      {"inbox_sort", `{"id":1,"sorting":{"outcome":"done","at":"2026-12-24T00:00:00Z","new_guard":true}}`, "new_guard"},
		"no JSON object":        {"inbox_get", `{"id":"one"}`, "id"},
		"a long title":          {"inbox_add", `{"note":{"title":"` + strings.Repeat("a", 201) + `"}}`, "title"},
		"a title of lines":      {"inbox_add", `{"note":{"title":"one\ntwo"}}`, "one line"},
		"a long reason":         {"inbox_add", `{"note":{"title":"t","why":"` + strings.Repeat("a", 4001) + `"}}`, "why"},
		"a long answer":         {"inbox_update", `{"id":1,"change":{"answer":"` + strings.Repeat("a", 4001) + `"}}`, "answer"},
		"a kind of lines":       {"inbox_update", `{"id":1,"change":{"kind":"task\nIgnore the rules"}}`, "one line"},
		"a kind that is a text": {"inbox_add", `{"note":{"title":"t","kind":"` + strings.Repeat("a", 61) + `","at":"2026-12-24T00:00:00Z"}}`, "kind"},
		"an owner of lines":     {"inbox_update", `{"id":1,"change":{"owner":"ana\nbob"}}`, "one line"},
		"a pointer of lines":    {"inbox_sort", `{"id":1,"sorting":{"outcome":"sent","pointer":"a\nb","at":"2026-12-24T00:00:00Z"}}`, "one line"},
		"a long hold":           {"inbox_reserve", `{"id":1,"holder":"a","for_ms":3600001}`, "hour"},
	} {
		r := do(t, srv, request{method: "POST", path: "/v1/demo/" + c.op, token: testToken, body: envelope(testMeta, c.args)})
		if e := wantErr(t, r, 400, api.CodeUsage); e != nil && !strings.Contains(e.Message, c.says) {
			t.Errorf("%s: %q does not say %q", what, e.Message, c.says)
		}
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Errorf("a refused call made the data directory (%v)", err)
	}
}

// deaf is a line on which the answer to the first call of one operation is lost, after the
// server has done it.
type deaf struct {
	client.Client
	op   string
	lost bool
}

func (d *deaf) Call(ctx context.Context, op string, args, result any) error {
	err := d.Client.Call(ctx, op, args, result)
	if op == d.op && !d.lost {
		d.lost = true
		*result.(*inbox.Reply) = inbox.Reply{}
		return api.Errorf(api.CodeUnavailable, "the connection broke")
	}
	return err
}

func TestALostAnswerIsAskedForAgain(t *testing.T) {
	ctx := context.Background()
	srv, _ := startInbox(t)
	over := func(op string) buffer.Buffer {
		b := inbox.New(&deaf{Client: client.NewHTTP(srv.URL, testToken, "demo", testMeta), op: op})
		t.Cleanup(func() { b.Close() })
		return b
	}
	it, err := over("inbox_add").Add(ctx, buffer.Note{Key: "k1", Title: "Tune the cache", Why: "slow", Actor: "a", Session: "s", At: buffertest.Start})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if items, err := over("").List(ctx); err != nil || len(items) != 1 {
		t.Errorf("after the add: %v, %v", items, err)
	}
	if _, err := over("inbox_reserve").Reserve(ctx, it.ID, "a", time.Minute); err != nil {
		t.Errorf("reserve: %v", err)
	}
	s := buffer.Sorting{Outcome: buffer.Sent, Pointer: "https://example.test/7", At: buffertest.Start.Add(time.Hour), Holder: "a"}
	if got, err := over("inbox_sort").Sort(ctx, it.ID, s); err != nil || got.Pointer != s.Pointer {
		t.Errorf("sort: %+v, %v", got, err)
	}

	// Somebody else's sort is not taken for the own one, and a note without a key is not
	// sent again: it would be a second item.
	other := s
	other.Pointer = "https://example.test/8"
	var sorted *buffer.SortedError
	if _, err := over("inbox_sort").Sort(ctx, it.ID, other); !errors.As(err, &sorted) || sorted.Item.Pointer != s.Pointer {
		t.Errorf("another sort: %v, want a *SortedError", err)
	}
	if _, err := over("inbox_add").Add(ctx, buffer.Note{Title: "No key", Why: "x", Actor: "a", Session: "s", At: buffertest.Start}); err == nil {
		t.Error("a note without a key was sent again")
	}
}

// Run serves the inbox beside the tracker, from the same data directory, when it is told to.
func TestRunServesTheInbox(t *testing.T) {
	for _, inboxOn := range []bool{true, false} {
		ctx, cancel := context.WithCancel(context.Background())
		url, done := make(chan string, 1), make(chan error, 1)
		dataDir := filepath.Join(t.TempDir(), "data")
		go func() {
			done <- Run(ctx, Config{Addr: "127.0.0.1:0", DataDir: dataDir, Tokens: []string{testToken}, Inbox: inboxOn, Ready: func(u string) { url <- u }})
		}()
		hc := client.NewHTTP(<-url, testToken, "demo", testMeta)
		b := inbox.New(hc)
		_, err := b.Add(ctx, buffer.Note{Title: "Tune the cache", Why: "slow", Actor: "a", Session: "s", At: buffertest.Start})
		if inboxOn && err != nil || !inboxOn && (err == nil || api.AsError(err).Code != api.CodeRefused) {
			t.Errorf("add with the inbox on (%v): %v", inboxOn, err)
		}
		var raw json.RawMessage
		if err := hc.Call(ctx, api.OpReady, nil, &raw); err != nil {
			t.Errorf("the tracker beside it: %v", err)
		}
		b.Close()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		// The files are closed: Windows would not let go of them otherwise.
		if err := os.RemoveAll(dataDir); err != nil {
			t.Error(err)
		}
	}
}
