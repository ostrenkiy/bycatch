package service

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// A computer is connected and disconnected against the real pages; the test is the browser.
func TestAComputerIsConnectedAndDisconnected(t *testing.T) {
	r := start(t, t.TempDir(), DefaultLimits)
	acc, _, browser := r.person("ann")
	connect := func(answer string) (*project.Login, error) {
		return client.Connect(t.Context(), r.people, "Ann's laptop", func(page string) {
			u, err := url.Parse(page)
			if err != nil || !strings.HasPrefix(page, r.people+"/connect?") {
				t.Errorf("the page %s: %v", page, err)
				return
			}
			// A stranger on this computer who does not know the state gets nowhere.
			if resp, err := http.Get("http://127.0.0.1:" + u.Query().Get("port") + "/?code=x&state=wrong"); err != nil || resp.StatusCode != http.StatusNotFound {
				t.Errorf("a wrong state: %v, %v", resp, err)
			}
			q := u.Query()
			q.Set("answer", answer)
			go r.press("/connect", browser, q.Encode())
		})
	}

	l, err := connect("yes")
	if err != nil {
		t.Fatal(err)
	}
	if l.Server != "https://api.example" || l.People != r.people || l.Name != "Ann's laptop" {
		t.Errorf("%+v", l)
	}
	if _, err := r.inbox(l.Key, "shop").Add(t.Context(), note("from the laptop")); err != nil {
		t.Fatal(err)
	}
	l.Server = r.programs // where https://api.example leads
	if err := client.Disconnect(t.Context(), l); err != nil {
		t.Fatal(err)
	}
	if _, err := r.inbox(l.Key, "shop").List(t.Context()); classOf(err) != api.CodeUnauthorized {
		t.Errorf("the key still works: %v", err)
	}
	if err := client.Disconnect(t.Context(), l); err != nil {
		t.Errorf("a key that is gone already: %v", err)
	}
	if keys, _ := r.accounts.Keys(t.Context(), acc.ID); len(keys) != 1 {
		t.Errorf("keys left: %+v", keys)
	}

	if l, err := connect("no"); l != nil || classOf(err) != api.CodeRefused {
		t.Errorf("a no: %+v, %v", l, err)
	}
	// The address for programs is a likely mistake.
	for _, address := range []string{r.programs, "http://app.example", "nonsense"} {
		_, err := client.Connect(t.Context(), address, "x", func(string) { t.Errorf("%s: a page was opened", address) })
		if classOf(err) != api.CodeUsage {
			t.Errorf("%s: %v", address, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	if _, err := client.Connect(ctx, r.people, "x", func(string) { cancel() }); classOf(err) != api.CodeUnavailable {
		t.Errorf("interrupted: %v", err)
	}
}
