package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// How a computer gets its key (RFC 8252 with RFC 7636). The program listens on 127.0.0.1 and sends
// the person's browser to the server with a fingerprint of a secret of its own. After the
// person's yes the browser brings a code back, and the program trades it together with the secret.
// So the key is never in a browser, and a code that somebody reads on the way is worth nothing.

// connectTimeout bounds each request of these; connectWait how long a person may take, with a
// sign-in at GitHub and its second factor on the way.
const (
	connectTimeout = 20 * time.Second
	connectWait    = 10 * time.Minute
)

// Connect asks a person for a yes in the browser and returns the connection. people is the
// address where they sign in, and show is given the page to open.
func Connect(ctx context.Context, people, name string, show func(page string)) (*project.Login, error) {
	people, err := project.CleanServerURL(people, "the address")
	if err != nil {
		return nil, err
	}
	if u, err := url.Parse(people); err != nil || u.Scheme != "https" && !project.LoopbackHost(u.Hostname()) {
		return nil, api.Errorf(api.CodeUsage, "%s is not an https address, and a key would cross the network in clear text", people).
			Hint("give the address of the page where you sign in, with https://")
	}
	hc := newHTTPClient(connectTimeout)
	defer hc.CloseIdleConnections()
	if err := signsIn(ctx, hc, people); err != nil {
		return nil, err
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, api.Errorf(api.CodeUnavailable, "the answer of the browser cannot be waited for: %v", err)
	}
	state, verifier := random(), random()
	sum := sha256.Sum256([]byte(verifier))
	page := people + "/connect?" + url.Values{
		"port":      {strconv.Itoa(l.Addr().(*net.TCPAddr).Port)},
		"state":     {state},
		"challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
		"name":      {name},
	}.Encode()

	type answer struct {
		login *project.Login
		err   error
	}
	answers := make(chan answer, 1)
	taken := make(chan struct{}, 1) // the first answer with the right state counts
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Path != "/" || q.Get("state") != state {
			http.NotFound(w, r) // a guess, or a page of an earlier try
			return
		}
		select {
		case taken <- struct{}{}:
		default:
			http.NotFound(w, r)
			return
		}
		var a answer
		if q.Get("error") != "" || q.Get("code") == "" {
			a.err = api.Errorf(api.CodeRefused, "the answer in the browser was no, so nothing was connected").
				Hint("run the command again to be asked again")
		} else {
			a.login, a.err = fetchKey(ctx, hc, people, q.Get("code"), verifier)
		}
		closing(w, people, a.err)
		answers <- a
	})}
	go srv.Serve(l)
	defer func() {
		// The page is still on its way to the browser.
		end, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		srv.Shutdown(end)
		srv.Close()
	}()

	show(page)
	late := time.NewTimer(connectWait)
	defer late.Stop()
	select {
	case a := <-answers:
		return a.login, a.err
	case <-late.C:
		return nil, api.Errorf(api.CodeUnavailable, "no answer came from the browser in %d minutes, so nothing was connected", int(connectWait/time.Minute)).
			Hint("run the command again when you are at this computer")
	case <-ctx.Done():
		return nil, api.Errorf(api.CodeUnavailable, "interrupted before the answer came, so nothing was connected")
	}
}

// signsIn makes sure that people sign in at an address, before anybody is sent there.
func signsIn(ctx context.Context, hc *http.Client, people string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, people+"/connect/key", nil)
	if err != nil {
		return notSignIn(people)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return NewHTTP(people, "", "", api.Meta{}).connectFailed(ctx, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != http.MethodPost {
		return notSignIn(people)
	}
	return nil
}

func notSignIn(people string) error {
	return api.Errorf(api.CodeUsage, "nobody can sign in to %s at %s", brand.Title, people).
		Hint("give the address of the page where you see your account, not the one for programs")
}

func (h *HTTP) connectFailed(ctx context.Context, err error) error {
	e := api.AsError(h.unreachable(ctx, err))
	e.Hints = nil
	return e.Hint("check the address, and that this computer is online")
}

// post sends JSON and decodes the result of the usual envelope.
func post(ctx context.Context, hc *http.Client, base, path, key string, body, result any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", brand.Name)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return NewHTTP(base, "", "", api.Meta{}).connectFailed(ctx, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var env api.Response
	if json.Unmarshal(raw, &env) == nil {
		switch {
		case env.Error != nil && isError(env.Error):
			return env.Error
		case resp.StatusCode == http.StatusOK && env.Result != nil && json.Unmarshal(env.Result, result) == nil:
			return nil
		}
	}
	return api.Errorf(api.CodeUnavailable, "%s gave an answer that is not a %s server's (%s)", base, brand.Title, resp.Status).
		Hint("try again in a moment")
}

func fetchKey(ctx context.Context, hc *http.Client, people, code, verifier string) (*project.Login, error) {
	var got struct{ Key, Name, Server string }
	if err := post(ctx, hc, people, "/connect/key", "", map[string]string{"code": code, "verifier": verifier}, &got); err != nil {
		return nil, err
	}
	return &project.Login{Server: got.Server, People: people, Key: got.Key, Name: got.Name}, nil
}

// Disconnect has the server take back the key of a connection. A key that it does not know any
// more is as good as taken back.
func Disconnect(ctx context.Context, l *project.Login) error {
	hc := newHTTPClient(connectTimeout)
	defer hc.CloseIdleConnections()
	var done bool
	err := post(ctx, hc, l.Server, "/v1/end-key", l.Key, struct{}{}, &done)
	if err != nil && api.AsError(err).Code == api.CodeUnauthorized {
		return nil
	}
	return err
}

func random() string {
	b := make([]byte, 32)
	rand.Read(b) // it never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// closing is the last page: what became of it, and where to go on. It has no script and loads
// nothing.
var closingPage = template.Must(template.New("").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Title}}</title>
<style>:root{color-scheme:light dark}body{margin:0;min-height:100vh;display:grid;place-content:center;padding:24px;background:light-dark(#eaf3ef,#062627);color:light-dark(#062627,#eaf3ef);font:17px/1.55 "Schibsted Grotesk",system-ui,sans-serif}
h1{font-size:28px;line-height:1.15;margin:0 0 10px}p{margin:0 0 12px;max-width:52ch}a{color:inherit}</style></head>
<body><main><h1>{{.Title}}</h1><p>{{.Text}}</p><p><a href="{{.People}}">Your account</a></p></main></body></html>
`))

func closing(w http.ResponseWriter, people string, err error) {
	d := struct{ Title, Text, People string }{"This computer is connected", "You can close this page and go back to where you were.", people}
	status := http.StatusOK
	if err != nil {
		status = http.StatusBadRequest
		msg := api.AsError(err).Message
		d.Title, d.Text = "This computer is not connected", strings.ToUpper(msg[:1])+msg[1:]+"."
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "close")
	w.WriteHeader(status)
	closingPage.Execute(w, d)
}
