package server

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

func TestLoadKeys(t *testing.T) {
	file := filepath.Join(t.TempDir(), "keys")
	if err := os.WriteFile(file, []byte("# the team\nana: key-a\nbob:  key-b  bycatch site-1 \r\nplain-1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTokens("eve: key-e bycatch, dan: key-d", file)
	want := []Key{{Token: "key-e", Name: "eve", Projects: []string{"bycatch"}}, {Token: "key-d", Name: "dan"},
		{Token: "key-a", Name: "ana"}, {Token: "key-b", Name: "bob", Projects: []string{"bycatch", "site-1"}}, {Token: "plain-1"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v\nwant %+v", got, err, want)
	}
	for in, says := range map[string]string{
		"two words":          "cannot be sent in a header", // a passphrase is not taken for a name and a key
		"ana:":               "no key",
		"a b: key":           "cannot be sent in a header",
		"änne: key":          "name",
		"ana: key Not/Valid": "project",
		"bob:key-1":          "", // a token may hold a colon
		// A comma where a blank belongs would make a key of the project, one that opens
		// everything.
		"bob: key-1 bycatch,site":       "without a name",
		"plain,bob: key-2":              "without a name",
		"ana: key-1,bob: key-1":         "twice",
		"ana: key-1 bycatch,ana: key-1": "twice",
	} {
		_, err := LoadTokens(in, "")
		if says == "" {
			if err != nil {
				t.Errorf("%q: %v", in, err)
			}
			continue
		}
		e, ok := err.(*api.Error)
		if !ok || e.Code != api.CodeUsage || len(e.Hints) == 0 || !strings.Contains(e.Message, says) {
			t.Errorf("%q: %v, want a usage error that says %q", in, err, says)
			continue
		}
		if strings.Contains(e.Message, "key-1") {
			t.Errorf("%q: the error shows a key: %s", in, e.Message)
		}
	}
}

// startKeys serves an inbox and a tracker to two people, one of them for one project only.
func startKeys(t *testing.T) (dial func(key, project string) (buffer.Buffer, *client.HTTP), core *fakeCore) {
	hub := inbox.NewHub(filepath.Join(t.TempDir(), "data"))
	t.Cleanup(func() { hub.Close() })
	core = &fakeCore{}
	srv := start(t, core, Options{Tokens: []string{"plain"}, Loopback: true, Inbox: hub,
		Keys: []Key{{Token: "key-a", Name: "ana"}, {Token: "key-b", Name: "bob", Projects: []string{"site"}}}})
	return func(key, project string) (buffer.Buffer, *client.HTTP) {
		hc := client.NewHTTP(srv.URL, key, project, testMeta)
		t.Cleanup(func() { hc.Close() })
		return inbox.New(hc), hc
	}, core
}

// A key that names projects opens those and no other, for the inbox and for the tracker.
func TestAKeyOpensOnlyItsProjects(t *testing.T) {
	ctx := context.Background()
	dial, core := startKeys(t)
	for _, c := range []struct {
		key, project string
		opens        bool
	}{{"plain", "bycatch", true}, {"key-a", "bycatch", true}, {"key-a", "site", true}, {"key-b", "site", true}, {"key-b", "bycatch", false}, {"key-b", "site-2", false}} {
		box, hc := dial(c.key, c.project)
		_, boxErr := box.List(ctx)
		before := core.count()
		trackerErr := hc.Call(ctx, api.OpReady, nil, nil)
		for what, err := range map[string]error{"inbox": boxErr, "tracker": trackerErr} {
			if c.opens && err != nil || !c.opens && (err == nil || api.AsError(err).Code != api.CodeUnauthorized || !strings.Contains(err.Error(), "does not open")) {
				t.Errorf("the %s of %s with %s: %v, want open: %v", what, c.project, c.key, err, c.opens)
			}
		}
		if !c.opens && core.count() != before {
			t.Errorf("%s reached the tracker of %s", c.key, c.project)
		}
	}
	// Nothing tells a project that is there from one that is not.
	_, hc := dial("key-b", "bycatch")
	_, other := dial("key-b", "nowhere")
	one, two := hc.Call(ctx, api.OpReady, nil, nil).Error(), other.Call(ctx, api.OpReady, nil, nil).Error()
	if strings.ReplaceAll(one, "bycatch", "X") != strings.ReplaceAll(two, "nowhere", "X") {
		t.Errorf("%q and %q", one, two)
	}
}

// The server says whose key a note and an answer came with. What the sender says of it does
// not count.
func TestTheServerSaysWhoseKeyItWas(t *testing.T) {
	ctx := context.Background()
	dial, _ := startKeys(t)
	ana, _ := dial("key-a", "site")
	bob, raw := dial("key-b", "site")
	plain, _ := dial("plain", "site")
	add := func(b buffer.Buffer, title string) buffer.Item {
		t.Helper()
		it, err := b.Add(ctx, buffer.Note{Key: "k-" + title, Title: title, Why: "x", Actor: "ana", Session: "s", At: buffertest.Start, By: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		return it
	}
	a, b, p := add(ana, "one"), add(bob, "two"), add(plain, "three")
	if a.By != "ana" || b.By != "bob" || p.By != "" {
		t.Errorf("noted with the keys %q, %q, %q; want ana, bob and none", a.By, b.By, p.By)
	}
	// Sending somebody else's note again does not make it one's own.
	if it, err := bob.Add(ctx, buffer.Note{Key: "k-one", Title: "one", Why: "x", Actor: "a", Session: "s", At: buffertest.Start}); err != nil || it.By != "ana" {
		t.Errorf("%+v, %v", it, err)
	}
	yes := "yes"
	it, err := bob.Update(ctx, a.ID, buffer.Change{Answer: &yes, AnswerBy: "ana"})
	if err != nil || it.AnswerBy != "bob" || it.By != "ana" {
		t.Errorf("an answer with bob's key: %+v, %v", it, err)
	}
	kind := "task"
	if it, err = ana.Update(ctx, a.ID, buffer.Change{Kind: &kind}); err != nil || it.AnswerBy != "bob" {
		t.Errorf("a change that is no answer: %+v, %v", it, err)
	}
	// Also when somebody writes the request by hand.
	var reply inbox.Reply
	err = raw.Call(ctx, "inbox_add", map[string]any{"note": map[string]any{"title": "four", "by": "ana", "at": time.Now()}}, &reply)
	if err == nil && (reply.Item == nil || reply.Item.By != "bob") {
		t.Errorf("a forged name was kept: %+v", reply.Item)
	}
}
