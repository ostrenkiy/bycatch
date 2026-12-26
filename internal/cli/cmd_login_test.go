package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// people is a server that says yes for everybody and hands out one key after the other.
type people struct {
	*httptest.Server
	keys, ended []string
}

func newPeople(t *testing.T) *people {
	p := &people{}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /connect/key", func(w http.ResponseWriter, r *http.Request) {
		key := "bycatch_" + strings.Repeat("k", len(p.keys)+1)
		p.keys = append(p.keys, key)
		json.NewEncoder(w).Encode(map[string]any{"result": map[string]string{"key": key, "name": "laptop", "server": p.URL}})
	})
	mux.HandleFunc("POST /v1/end-key", func(w http.ResponseWriter, r *http.Request) {
		p.ended = append(p.ended, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		w.Write([]byte(`{"result":true}`))
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// yes is the browser of a person who agrees.
func yes(t *testing.T) func(string) bool {
	return func(page string) bool {
		u, _ := url.Parse(page)
		go func() {
			resp, err := http.Get("http://127.0.0.1:" + u.Query().Get("port") + "/?code=c&state=" + u.Query().Get("state"))
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
		}()
		return true
	}
}

func TestLoginAndLogout(t *testing.T) {
	p := newPeople(t)
	x := newTestCLI(t)
	x.Browse = yes(t)
	x.onLoop()

	if r := x.run("login"); r.Code != 0 || !strings.Contains(r.Stdout, "is not connected") {
		t.Fatalf("%+v", r)
	}
	r := x.run("login", p.URL)
	if r.Code != 0 || !strings.Contains(r.Stdout, `is connected to `+p.URL+` as "laptop"`) || !strings.Contains(r.Stderr, p.URL+"/connect?") {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.Stdout, whatGoes) {
		t.Errorf("it does not say what goes there: %s", r.Stdout)
	}
	if strings.Contains(r.Stdout+r.Stderr, "bycatch_k") {
		t.Errorf("the key was shown: %+v", r)
	}
	if r := x.run("sort"); len(x.Opened) == 0 || x.Opened[0].Server != p.URL || x.Opened[0].Token != p.keys[0] {
		t.Errorf("the inbox of the account was not used: %+v, %+v", x.Opened, r)
	}

	// The same computer again: the old key does not stay in the list.
	r = x.run("login", p.URL, "--json")
	var got loginResult
	if err := json.Unmarshal([]byte(r.Stdout), &got); err != nil || !got.Connected || got.Server != p.URL || strings.Contains(r.Stdout, "bycatch_k") {
		t.Errorf("%+v, %v", r, err)
	}
	if len(p.ended) != 1 || p.ended[0] != p.keys[0] {
		t.Errorf("ended %q of %q", p.ended, p.keys)
	}

	x.Env[project.EnvServer] = "https://other.example"
	if r := x.run("login"); !strings.Contains(r.Stdout, "comes first") {
		t.Errorf("%+v", r)
	}
	delete(x.Env, project.EnvServer)

	if r := x.run("logout"); r.Code != 0 || !strings.Contains(r.Stdout, "was taken back") || len(p.ended) != 2 {
		t.Errorf("%+v, ended %q", r, p.ended)
	}
	if r := x.run("logout"); r.Code != 0 || !strings.Contains(r.Stdout, "was not connected") {
		t.Errorf("%+v", r)
	}
}

// A server with accounts has no tracker, and init asks it for the inbox.
func TestInitInAnAccount(t *testing.T) {
	const at = "https://app.example"
	x := newTestCLI(t)
	delete(x.Env, project.EnvProject)
	x.Fake.reply("inbox_list", map[string]any{})
	if err := project.WriteLogin(x.Env[project.EnvDataDir], project.Login{Server: "https://api.example", People: at, Key: "k", Name: "laptop"}); err != nil {
		t.Fatal(err)
	}
	r := x.run("init", "--loop", "--no-allow")
	if r.Code != 0 || !strings.Contains(r.Stdout, "is in your account at "+at) || !strings.Contains(r.Stdout, "on this server is empty") || strings.Contains(r.Stdout, "--inbox") {
		t.Errorf("%+v", r)
	}
}

// Taking everything out takes the key out as well.
func TestSetupRemoveDisconnects(t *testing.T) {
	p := newPeople(t)
	x, _ := newSetupCLI(t)
	x.Browse = yes(t)
	if r := x.run("login", p.URL); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	if r := x.run("setup", "--remove", "--keep-program"); r.Code != 0 || !strings.Contains(r.Stdout, "This computer is disconnected from "+p.URL) {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(project.LoginPath(x.Env[project.EnvDataDir])); !os.IsNotExist(err) {
		t.Errorf("the key is still there: %v", err)
	}
}

func TestLogoutWithoutTheServer(t *testing.T) {
	p := newPeople(t)
	x := newTestCLI(t)
	x.Browse = yes(t)
	if r := x.run("login", p.URL); r.Code != 0 {
		t.Fatalf("%+v", r)
	}
	p.Close()
	if r := x.run("logout"); r.Code != 0 || !strings.Contains(r.Stdout, `Remove "laptop" at `+p.URL) {
		t.Errorf("%+v", r)
	}
	if r := x.run("login"); !strings.Contains(r.Stdout, "is not connected") {
		t.Errorf("%+v", r)
	}
}

func TestLoginToTheWrongAddress(t *testing.T) {
	x := newTestCLI(t)
	x.Browse = func(string) bool { t.Error("a page was opened"); return true }
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	for _, a := range []string{other.URL, "http://app.example"} {
		if r := x.run("login", a); r.Code != api.ExitUsage {
			t.Errorf("%s: %+v", a, r)
		}
	}
}
