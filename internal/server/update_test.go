package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

const updateToken = "the-key-of-a-release"

func callUpdate(t *testing.T, method, url, token string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(`{"version":"v6.6.6","from":"https://example.com"}`))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	if err := resp.Write(&b); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, b.String()
}

// The key of a release is on a machine of somebody else. All it may do is ask.
func TestTheUpdateKeyAsksForAnUpdateAndOpensNothingElse(t *testing.T) {
	dir := t.TempDir()
	srv := start(t, &fakeCore{}, Options{Loopback: true, Updates: &Updates{Key: updateToken, Version: "v1.2.3", DataDir: dir}})
	asked := filepath.Join(dir, UpdateAskedFile)

	for _, token := range []string{"", testToken, updateToken + "x"} {
		if code, _ := callUpdate(t, "POST", srv.URL+"/update", token); code != http.StatusUnauthorized {
			t.Errorf("with the key %q: %d, want 401", token, code)
		}
	}
	if code, body := callUpdate(t, "GET", srv.URL+"/update", updateToken); code != http.StatusOK || !strings.Contains(body, `{"version":"v1.2.3"}`) {
		t.Errorf("GET: %d %s", code, body)
	}
	if code, _ := callUpdate(t, "DELETE", srv.URL+"/update", updateToken); code != http.StatusMethodNotAllowed {
		t.Errorf("DELETE: %d, want 405", code)
	}
	if _, err := os.Stat(asked); !os.IsNotExist(err) {
		t.Errorf("an update is asked for before anybody did (%v)", err)
	}
	if code, body := callUpdate(t, "POST", srv.URL+"/update", updateToken); code != http.StatusAccepted || !strings.Contains(body, `{"version":"v1.2.3"}`) {
		t.Errorf("POST: %d %s", code, body)
	}
	text, err := os.ReadFile(asked)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "6.6.6") || strings.Contains(string(text), "example") {
		t.Errorf("what the caller sent got through: %q", text)
	}
	if code, _ := callUpdate(t, "POST", srv.URL+"/v1/demo/"+api.OpReady, updateToken); code != http.StatusUnauthorized {
		t.Errorf("the update key opens a project: %d, want 401", code)
	}
}

// A project of that name would have its folder where the server writes the file, and no release
// could ask for an update any more.
func TestNoProjectTakesThePlaceOfTheUpdateFile(t *testing.T) {
	dir := t.TempDir()
	hub := inbox.NewHub(dir)
	defer hub.Close()
	srv := start(t, &fakeCore{}, Options{Loopback: true, Inbox: hub, Updates: &Updates{Key: updateToken, Version: "v1.2.3", DataDir: dir}})
	b := remote(srv, testToken, UpdateAskedFile)
	defer b.Close()
	if _, err := b.Add(context.Background(), buffer.Note{Title: "In the way", Actor: "a", Session: "s", At: buffertest.Start}); err == nil {
		t.Error("a project with the name of the file was taken")
	}
	if code, body := callUpdate(t, "POST", srv.URL+"/update", updateToken); code != http.StatusAccepted {
		t.Errorf("POST: %d %s", code, body)
	}
}

func TestAskingAgainAndAgainCountsOnce(t *testing.T) {
	u := &Updates{DataDir: t.TempDir()}
	asked := filepath.Join(u.DataDir, UpdateAskedFile)
	changed := func() time.Time {
		info, err := os.Stat(asked)
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime()
	}
	if err := u.ask(time.Now()); err != nil {
		t.Fatal(err)
	}
	before := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(asked, before, before); err != nil {
		t.Fatal(err)
	}
	first := changed()
	if err := u.ask(time.Now()); err != nil || !changed().Equal(first) {
		t.Errorf("a second ask at once changed the file (%v)", err)
	}
	if err := u.ask(time.Now().Add(askAgain)); err != nil || changed().Equal(first) {
		t.Errorf("a later ask did not change the file (%v)", err)
	}
}

func TestWithoutAnUpdateKeyThereIsNoSuchAddress(t *testing.T) {
	srv := start(t, &fakeCore{}, Options{Loopback: true})
	if code, _ := callUpdate(t, "POST", srv.URL+"/update", testToken); code != http.StatusNotFound {
		t.Errorf("%d, want 404", code)
	}
}

func TestAnUpdateKeyFileHasToHoldAKey(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"empty": "\n", "two words": "two words\n"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadUpdateKey(file); err == nil {
			t.Errorf("a file with %q was taken", text)
		}
	}
	if _, err := LoadUpdateKey(filepath.Join(dir, "missing")); err == nil {
		t.Error("a file that is not there was taken")
	}
}
