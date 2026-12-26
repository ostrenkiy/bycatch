package cli

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/inbox"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/server"
)

// inboxServer is a server with inboxes in dir that one named key opens.
func inboxServer(t *testing.T, dir, name, key string) string {
	hub := inbox.NewHub(dir)
	t.Cleanup(func() { hub.Close() })
	h, err := server.NewHandler(server.Options{Keys: []server.Key{{Name: name, Token: key}}, Inbox: hub})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func put(t *testing.T, dir, project string, titles ...string) {
	t.Helper()
	b := openIn(t, dir, project)
	for _, title := range titles {
		if _, err := b.Add(t.Context(), buffer.Note{Title: title, Actor: "a", Session: "s", At: testNow}); err != nil {
			t.Fatal(err)
		}
	}
}

func openIn(t *testing.T, dir, name string) buffer.Buffer {
	b := buffer.Open(buffer.Path(project.StoreDir(dir, name)))
	t.Cleanup(func() { b.Close() })
	return b
}

// Words of a chat stay on this computer, also those in the copy that can bring a sorted note back.
func TestMoveLeavesTheWordsOfAChatHere(t *testing.T) {
	x := newTestCLI(t)
	data, there := x.Env[project.EnvDataDir], t.TempDir()
	url := inboxServer(t, there, "laptop", "the-key")
	if err := project.WriteLogin(data, project.Login{Server: url, People: "https://app.example", Key: "the-key", Name: "laptop"}); err != nil {
		t.Fatal(err)
	}
	here := openIn(t, data, "shop")
	from := buffer.Origin{Branch: "fix/login", Lines: "asked: a word of the chat"}
	for _, title := range []string{"one", "two"} {
		if _, err := here.Add(t.Context(), buffer.Note{Title: title, Why: "x", Actor: "a", At: testNow, Origin: from}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := here.Sort(t.Context(), 1, buffer.Sorting{Outcome: buffer.Dropped, At: testNow, Keep: testNow.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if r := x.run("move", "--yes"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	got, err := buffer.All(t.Context(), openIn(t, there, "shop"))
	if err != nil || len(got) != 2 || got[0].Copy == nil {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, o := range []buffer.Origin{got[0].Copy.Item.Origin, got[1].Item.Origin} {
		if o.Lines != "" || o.Branch != "fix/login" {
			t.Errorf("%+v", o)
		}
	}
	if it, err := here.Get(t.Context(), 2); err != nil || it.Origin.Lines == "" {
		t.Errorf("here: %+v, %v", it, err)
	}
}

func TestMoveFromThisComputerToTheAccount(t *testing.T) {
	x := newTestCLI(t)
	data, there := x.Env[project.EnvDataDir], t.TempDir()
	if r := x.run("move"); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, "login") {
		t.Errorf("without an account: %+v", r)
	}
	url := inboxServer(t, there, "laptop", "the-key")
	if err := project.WriteLogin(data, project.Login{Server: url, People: "https://app.example", Key: "the-key", Name: "laptop"}); err != nil {
		t.Fatal(err)
	}
	if r := x.run("move"); r.Code != 0 || !strings.Contains(r.Stdout, "No project is known") {
		t.Errorf("nothing here: %+v", r)
	}
	put(t, data, "shop", "one", "two")
	put(t, data, "blog", "three")
	it, err := openIn(t, data, "shop").Sort(t.Context(), 1, buffer.Sorting{Outcome: buffer.Sent, Pointer: "#31", At: testNow})
	if err != nil {
		t.Fatal(it, err)
	}

	r := x.run("move")
	if r.Code != 0 || !strings.Contains(r.Stdout, "3 notes in the inboxes of this computer, 2 unsorted. They would go to your account at app.example. Nothing is moved yet.") {
		t.Errorf("%+v", r)
	}
	if left, _ := os.ReadDir(there); len(left) != 0 {
		t.Errorf("something was moved without a yes: %v", left)
	}
	for _, fresh := range []int{3, 0} {
		r := x.run("move", "--yes")
		if r.Code != 0 || !strings.Contains(r.Stdout, fmt.Sprintf("3 notes are in your account at app.example now, %d of them new there.", fresh)) {
			t.Errorf("%+v", r)
		}
	}
	got, err := buffer.All(t.Context(), openIn(t, there, "shop"))
	if err != nil || len(got) != 2 || got[0].Item.Pointer != "#31" || got[1].Item.Title != "two" || got[1].Item.By != "laptop" {
		t.Errorf("%+v, %v", got, err)
	}

	// And back, into a folder of its own, one project.
	back := t.TempDir()
	r = x.run("move", "shop", "--from", "account", "--to", back, "--yes", "--json")
	var res moveResult
	if err := json.Unmarshal([]byte(r.Stdout), &res); err != nil || !res.Moved || len(res.Projects) != 1 || res.Projects[0].New == nil || *res.Projects[0].New != 2 {
		t.Errorf("%+v, %v", r, err)
	}
	if again, err := buffer.All(t.Context(), openIn(t, back, "shop")); err != nil || len(again) != 2 || again[1].Item != got[1].Item {
		t.Errorf("%+v, %v", again, err)
	}
	// Only counted, nothing is said to be new or not.
	if r := x.run("move", "--from", "account", "--to", "here", "--json"); r.Code != 0 || strings.Contains(r.Stdout, `"new"`) {
		t.Errorf("%+v", r)
	}
	// A note whose number is taken here says which one it had.
	put(t, x.Env[project.EnvDataDir], testProject, "taken")
	put(t, there, testProject, "moved")
	if r := x.run("move", testProject, "--from", "account", "--to", "here", "--yes"); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	x.onLoop()
	x.Env[project.EnvServer] = ""
	if r := x.run("sort", "B-2"); !strings.Contains(r.Stdout, "it was B-1 in the inbox") {
		t.Errorf("%+v", r)
	}
	if r := x.run("move", "--to", "here"); r.Code != api.ExitUsage {
		t.Errorf("to the same place: %+v", r)
	}
}

// From a server of one's own, whose key stays with it, and a name that a key brought is kept.
func TestMoveFromAServerToTheAccount(t *testing.T) {
	x := newTestCLI(t)
	data, own, there := x.Env[project.EnvDataDir], t.TempDir(), t.TempDir()
	put(t, own, "shop", "one")
	if r := x.run("move", "--from", "server"); r.Code != api.ExitUsage || !strings.Contains(r.Stderr, project.EnvServer) {
		t.Errorf("%+v", r)
	}
	x.Env[project.EnvServer], x.Env[project.EnvToken] = inboxServer(t, own, "old", "own-key"), "own-key"
	url := inboxServer(t, there, "new", "the-key")
	if err := project.WriteLogin(data, project.Login{Server: url, People: url, Key: "the-key", Name: "x"}); err != nil {
		t.Fatal(err)
	}
	b := inbox.NewHub(own)
	defer b.Close()
	if _, err := b.Dispatch(inbox.WithKey(t.Context(), "cloud"), "shop", "inbox_add", api.Meta{}, json.RawMessage(`{"note":{"title":"two","actor":"a","session":"s","at":"2026-01-05T14:10:00Z"}}`)); err != nil {
		t.Fatal(err)
	}
	// This computer knows the project by its folder, and another one that has no notes.
	for _, name := range []string{"shop", "empty"} {
		os.MkdirAll(filepath.Join(data, name), 0o700)
	}
	if r := x.run("move", "--from", "server", "--yes"); r.Code != 0 || !strings.Contains(r.Stdout, "2 notes are in your account") || strings.Contains(r.Stdout, "empty") {
		t.Errorf("%+v", r)
	}
	got, err := openIn(t, there, "shop").List(t.Context())
	if err != nil || len(got) != 2 || got[0].By != "new" || got[1].By != "cloud via new" {
		t.Errorf("%+v, %v", got, err)
	}
}

// One project that cannot be moved holds none of the others up, and the reason is said.
func TestMoveGoesOnAfterAFailure(t *testing.T) {
	x := newTestCLI(t)
	data := x.Env[project.EnvDataDir]
	put(t, data, "good", "one")
	os.MkdirAll(filepath.Join(data, "bad"), 0o700)
	os.WriteFile(buffer.Path(filepath.Join(data, "bad")), []byte("this is no database, and it is long enough to be looked at as one"), 0o600)
	to := t.TempDir()
	r := x.run("move", "--to", to, "--yes")
	if r.Code == 0 || !strings.Contains(r.Stdout, "bad  not moved: ") || !strings.Contains(r.Stdout, "good  1 note") {
		t.Errorf("%+v", r)
	}
	if got, err := openIn(t, to, "good").List(t.Context()); err != nil || len(got) != 1 {
		t.Errorf("%+v, %v", got, err)
	}
}
