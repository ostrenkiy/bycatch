package web

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/api"
)

// madeUp is a GitHub that knows one person at a time and checks what it is sent.
type madeUp struct {
	*httptest.Server
	mu        sync.Mutex
	id        int64
	login     string
	challenge string
	codes     map[string]bool
	broken    string // answer to the token request, when set
	elsewhere string // send the token request there, when set
}

func newMadeUp(t *testing.T) *madeUp {
	g := &madeUp{id: 1, login: "anna", codes: map[string]bool{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login/oauth/authorize", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		q := r.URL.Query()
		if q.Get("client_id") != "id" || q.Get("code_challenge_method") != "S256" || q.Has("scope") {
			t.Errorf("authorize was asked with %v", q)
		}
		g.challenge = q.Get("code_challenge")
		code := random()
		g.codes[code] = true
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.elsewhere != "" {
			http.Redirect(w, r, g.elsewhere, http.StatusTemporaryRedirect)
			return
		}
		if g.broken != "" {
			io.WriteString(w, g.broken)
			return
		}
		code := r.PostFormValue("code")
		if !g.codes[code] || r.PostFormValue("client_secret") != "app-secret" || challenge(r.PostFormValue("code_verifier")) != g.challenge {
			io.WriteString(w, `{"error":"bad_verification_code"}`)
			return
		}
		delete(g.codes, code)
		io.WriteString(w, `{"access_token":"gho_token","token_type":"bearer","scope":""}`)
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gho_token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]any{"id": g.id, "login": g.login})
	})
	g.Server = httptest.NewServer(mux)
	t.Cleanup(g.Close)
	return g
}

type fakeNotes struct {
	mu   sync.Mutex
	text map[string]string
	err  error
}

func (n *fakeNotes) Usage(_ context.Context, acc string) (Usage, error) {
	if n.text[acc] == "" {
		return Usage{}, nil
	}
	return Usage{Projects: 1, Notes: 2, Bytes: 4096}, nil
}
func (n *fakeNotes) Export(_ context.Context, acc string, add func(string) (io.Writer, error)) error {
	w, err := add("shop/notes.json")
	if err != nil {
		return err
	}
	if n.err != nil {
		return n.err
	}
	_, err = io.WriteString(w, n.text[acc])
	return err
}
func (n *fakeNotes) Delete(_ context.Context, acc string) error {
	if n.err != nil {
		return n.err
	}
	delete(n.text, acc)
	return nil
}

type clockAt struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clockAt) Now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clockAt) add(d time.Duration) { c.mu.Lock(); defer c.mu.Unlock(); c.t = c.t.Add(d) }

type world struct {
	t      *testing.T
	acc    *account.Accounts
	notes  *fakeNotes
	github *madeUp
	site   *Site
	srv    *httptest.Server
	clock  *clockAt
	mu     sync.Mutex
	events []Event
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, notes: &fakeNotes{text: map[string]string{}}, github: newMadeUp(t), clock: &clockAt{t: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}}
	var err error
	if w.acc, err = account.Open(t.Context(), t.TempDir(), w.clock); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.acc.Close() })
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { w.site.ServeHTTP(rw, r) }))
	t.Cleanup(w.srv.Close)
	w.site, err = New(Options{Accounts: w.acc, Notes: w.notes, URL: w.srv.URL, Clock: w.clock,
		GitHub: GitHub{ClientID: "id", ClientSecret: "app-secret", Web: w.github.URL, API: w.github.URL},
		Log:    func(e Event) { w.mu.Lock(); defer w.mu.Unlock(); w.events = append(w.events, e) }})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// browser is a person's browser. It follows redirects, except to a computer's own address.
type browser struct {
	w *world
	http.Client
	stopped string
}

func (w *world) browser() *browser {
	jar, _ := cookiejar.New(nil)
	b := &browser{w: w}
	b.Client = http.Client{Jar: jar, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if h := "http://" + r.URL.Host; h != w.srv.URL && h != w.github.URL {
			b.stopped = r.URL.String()
			return http.ErrUseLastResponse
		}
		return nil
	}}
	return b
}

func (b *browser) read(resp *http.Response, err error) (int, string) {
	b.w.t.Helper()
	if err != nil {
		b.w.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(data)
}
func (b *browser) get(path string) (int, string) {
	b.w.t.Helper()
	return b.read(b.Get(b.w.srv.URL + path))
}
func (b *browser) post(path string, form url.Values) (int, string) {
	b.w.t.Helper()
	return b.read(b.PostForm(b.w.srv.URL+path, form))
}

// as signs somebody in who has an invitation.
func (w *world) as(id int64, login string) *browser {
	w.t.Helper()
	if err := w.acc.Invite(w.t.Context(), ServiceGitHub, login); err != nil {
		w.t.Fatal(err)
	}
	w.github.mu.Lock()
	w.github.id, w.github.login = id, login
	w.github.mu.Unlock()
	b := w.browser()
	if code, page := b.get("/signin/github"); code != 200 || !strings.Contains(page, "Sign out") {
		w.t.Fatalf("sign-in of %s: %d\n%s", login, code, page)
	}
	return b
}

func (b *browser) account() account.Account {
	b.w.t.Helper()
	u, _ := url.Parse(b.w.srv.URL)
	r := httptest.NewRequest("GET", "/", nil)
	for _, c := range b.Jar.Cookies(u) {
		r.AddCookie(c)
	}
	acc, err := b.w.site.Person(r)
	if err != nil {
		b.w.t.Fatal(err)
	}
	return acc
}

func (w *world) withKey(key, from string) error {
	r := httptest.NewRequest("POST", "/v1/shop/inbox_list", nil)
	r.Header.Set("Authorization", "Bearer "+key)
	r.RemoteAddr = from
	_, err := w.site.Key(r)
	return err
}

func has(t *testing.T, page string, want ...string) {
	t.Helper()
	for _, s := range want {
		if !strings.Contains(page, s) {
			t.Errorf("the page does not say %q:\n%s", s, page)
		}
	}
}

func TestSignInAndOut(t *testing.T) {
	w := newWorld(t)
	b := w.browser()
	code, page := b.get("/")
	if code != 200 {
		t.Fatal(code)
	}
	has(t, page, "Sign in with GitHub", "can read your notes")

	b = w.as(1, "anna")
	_, page = b.get("/")
	has(t, page, "anna", "Connect your first computer", "can read them")
	if _, page = b.post("/signout", nil); !strings.Contains(page, "Sign in with GitHub") {
		t.Fatal(page)
	}
}

func TestAStrangerIsTurnedAwayAndNothingIsKept(t *testing.T) {
	w := newWorld(t)
	w.github.login = "mallory"
	b := w.browser()
	code, page := b.get("/signin/github")
	if code != http.StatusForbidden {
		t.Fatal(code)
	}
	has(t, page, "no invitation for mallory")
	_, page = b.get("/")
	has(t, page, "Sign in with GitHub")
}

// A link with somebody else's sign-in in it must not sign this browser in.
func TestTheBrowserThatComesBackIsTheOneThatLeft(t *testing.T) {
	w := newWorld(t)
	w.acc.Invite(t.Context(), ServiceGitHub, "anna")
	attacker := w.browser()
	attacker.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.Path, "/signin/github/callback") {
			attacker.stopped = r.URL.RequestURI()
			return http.ErrUseLastResponse
		}
		return nil
	}
	attacker.get("/signin/github")
	if attacker.stopped == "" {
		t.Fatal("no callback was seen")
	}
	for name, victim := range map[string]*browser{"with nothing": w.browser(), "in the middle of a sign-in": func() *browser {
		b := w.browser()
		b.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		b.get("/signin/github")
		return b
	}()} {
		code, page := victim.get(attacker.stopped)
		if code != http.StatusBadRequest || !strings.Contains(page, "ran out") {
			t.Errorf("%s: %d\n%s", name, code, page)
		}
	}
	if code, _ := w.browser().get("/signin/github/callback?code=x&state="); code != http.StatusBadRequest {
		t.Errorf("an empty state: %d", code)
	}
}

func TestGitHubFails(t *testing.T) {
	w := newWorld(t)
	w.acc.Invite(t.Context(), ServiceGitHub, "anna")
	for _, answer := range []string{`{"error":"bad_verification_code"}`, `<html>`, `{}`} {
		w.github.broken = answer
		if code, page := w.browser().get("/signin/github"); code != http.StatusBadGateway || !strings.Contains(page, "did not sign you in") {
			t.Errorf("%s: %d", answer, code)
		}
	}
	// The app's secret goes to nobody else, whatever the answer says.
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("the request with the secret was sent on: %s", r.PostFormValue("client_secret"))
	}))
	defer other.Close()
	w.github.elsewhere = other.URL
	if code, _ := w.browser().get("/signin/github"); code != http.StatusBadGateway {
		t.Error(code)
	}
	w.github.Close()
	if code, _ := w.browser().get("/signin/github/callback?code=x&state=y"); code != http.StatusBadRequest {
		t.Error(code)
	}
	for _, e := range w.events {
		if strings.Contains(e.Err, "app-secret") {
			t.Errorf("the log holds the secret: %+v", e)
		}
	}
}

var program = connectRequest{Port: 45678, State: "state-of-the-program", Name: "Anna’s MacBook"}

func (b *browser) connect(c connectRequest, answer string) url.Values {
	b.w.t.Helper()
	b.stopped = ""
	v, _ := url.ParseQuery(c.query())
	v.Set("answer", answer)
	b.post("/connect", v)
	u, err := url.Parse(b.stopped)
	if err != nil || u.Host != "127.0.0.1:45678" {
		b.w.t.Fatalf("the answer went to %q", b.stopped)
	}
	return u.Query()
}

func (w *world) fetch(code, verifier string) (int, string) {
	w.t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code, "verifier": verifier})
	resp, err := http.Post(w.srv.URL+"/connect/key", "application/json", bytes.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Result struct{ Key, Name string }
		Error  *api.Error
	}
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out.Result.Key
}

func TestConnectAComputer(t *testing.T) {
	w := newWorld(t)
	w.acc.Invite(t.Context(), ServiceGitHub, "anna")
	verifier := random()
	c := program
	c.Challenge = challenge(verifier)

	// Signed out first: the request survives the way over GitHub.
	b := w.browser()
	_, page := b.get("/connect?" + c.query())
	has(t, page, "Sign in to connect Anna’s MacBook")
	link := regexp.MustCompile(`href="(/signin/github\?[^"]+)"`).FindStringSubmatch(page)
	if link == nil {
		t.Fatal(page)
	}
	code, page := b.get(html.UnescapeString(link[1]))
	if code != 200 {
		t.Fatal(code)
	}
	has(t, page, "Connect Anna’s MacBook?", `value="45678"`, "Say yes only if you, or an agent you asked, just ran")

	back := b.connect(c, "yes")
	if back.Get("state") != c.State || back.Get("code") == "" {
		t.Fatal(back)
	}
	status, key := w.fetch(back.Get("code"), verifier)
	if status != 200 || !strings.HasPrefix(key, account.KeyPrefix) {
		t.Fatal(status, key)
	}
	if err := w.withKey(key, "192.0.2.1:1"); err != nil {
		t.Fatal(err)
	}
	if status, _ := w.fetch(back.Get("code"), verifier); status != 401 {
		t.Errorf("the same code twice: %d", status)
	}
	back = b.connect(c, "yes")
	if status, _ := w.fetch(back.Get("code"), random()); status != 401 {
		t.Errorf("without the verifier: %d", status)
	}
	if back = b.connect(c, "no"); back.Has("code") || back.Get("error") != "access_denied" {
		t.Errorf("after a no: %v", back)
	}
	_, page = b.get("/")
	has(t, page, "Anna’s MacBook", "Computer since 25 December 2026, used in the last hour")

	for name, bad := range map[string]string{
		"port":      strings.Replace(c.query(), "45678", "80", 1),
		"address":   strings.Replace(c.query(), "45678", "45678%40evil.example", 1),
		"challenge": strings.Replace(c.query(), c.Challenge, "short", 1),
		"state":     strings.Replace(c.query(), c.State, "x", 1),
	} {
		if code, _ := b.get("/connect?" + bad); code != 400 {
			t.Errorf("a wrong %s: %d", name, code)
		}
	}
}

func TestAKeyIsShownOnceAndTakenBack(t *testing.T) {
	w := newWorld(t)
	b := w.as(1, "anna")
	_, page := b.post("/keys", url.Values{"name": {`<b>"cloud"`}})
	key := regexp.MustCompile(account.KeyPrefix + `[\w-]{43}`).FindString(page)
	if key == "" || strings.Contains(page, "<b>") {
		t.Fatal(page)
	}
	if err := w.withKey(key, "192.0.2.1:1"); err != nil {
		t.Fatal(err)
	}
	_, page = b.get("/")
	if strings.Contains(page, key) {
		t.Error("the key is shown again")
	}
	path := regexp.MustCompile(`/keys/\w+/remove`).FindString(page)

	// Somebody else, with an account of their own, cannot take it back.
	other := w.as(2, "ben")
	other.post(path, nil)
	if err := w.withKey(key, "192.0.2.1:1"); err != nil {
		t.Fatalf("another account took the key back: %v", err)
	}
	if _, p := other.get("/"); strings.Contains(p, "cloud&") {
		t.Error("another account sees the key")
	}
	b.post(path, nil)
	if err := w.withKey(key, "192.0.2.1:1"); err == nil {
		t.Error("the key still works")
	}
	if code, _ := b.post(path, nil); code != 200 {
		t.Errorf("a second click: %d", code)
	}
}

// Everything that changes something needs a person who is signed in, on this site.
func TestAKeyAndAnotherSiteCannotDoWhatAPersonDoes(t *testing.T) {
	w := newWorld(t)
	b := w.as(1, "anna")
	acc := b.account()
	w.notes.text[acc.Space] = "text"
	k, key, _ := w.acc.AddKey(t.Context(), acc.ID, account.KindComputer, "laptop")
	c := program
	c.Challenge = challenge(random())
	form, _ := url.ParseQuery(c.query())
	form.Set("answer", "yes")
	posts := map[string]url.Values{
		"/connect": form, "/keys": {"name": {"mine"}}, "/keys/" + k.ID + "/remove": nil,
		"/export": nil, "/delete": {"name": {"anna"}}, "/signout/all": nil,
	}
	for path, form := range posts {
		// With the key of a computer, as a bearer and as a cookie.
		r, _ := http.NewRequest("POST", w.srv.URL+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Authorization", "Bearer "+key)
		r.AddCookie(&http.Cookie{Name: "browser", Value: key})
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("%s with a key: %d", path, resp.StatusCode)
		}
		// From another site, and from a neighbour under the same domain, with the cookie.
		for _, h := range [][2]string{{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"}, {"Origin", "https://evil.example"}, {"Origin", "null"}} {
			r, _ := http.NewRequest("POST", w.srv.URL+path, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set(h[0], h[1])
			code, _ := b.read(b.Do(r))
			if code != 403 {
				t.Errorf("%s with %v: %d", path, h, code)
			}
		}
	}
	if keys, _ := w.acc.Keys(t.Context(), acc.ID); len(keys) != 1 || w.notes.text[acc.Space] == "" {
		t.Error("something was changed")
	}
	if b.account().ID != acc.ID {
		t.Error("signed out")
	}
}

func TestExportAndDelete(t *testing.T) {
	w := newWorld(t)
	b := w.as(1, "anna")
	ben := w.as(2, "ben")
	acc := b.account()
	w.notes.text[acc.Space], w.notes.text[ben.account().Space] = "notes of anna", "notes of ben"
	_, key, _ := w.acc.AddKey(t.Context(), acc.ID, account.KindComputer, "laptop")

	_, body := b.post("/export", nil)
	z, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, f := range z.File {
		r, _ := f.Open()
		data, _ := io.ReadAll(r)
		all += f.Name + "\n" + string(data)
	}
	has(t, all, "account.json", "laptop", "shop/notes.json", "notes of anna")
	if strings.Contains(all, "ben") || strings.Contains(all, key) {
		t.Errorf("the export holds too much: %s", all)
	}

	w.notes.err = errors.New("disk")
	if resp, err := b.PostForm(w.srv.URL+"/export", nil); err == nil {
		if _, err = io.ReadAll(resp.Body); err == nil {
			t.Error("half an export looks like a whole one")
		}
	}
	if code, page := b.post("/delete", url.Values{"name": {"ann"}}); code != 400 || !strings.Contains(page, "Nothing was deleted") {
		t.Error(code)
	}
	code, page := b.post("/delete", url.Values{"name": {"Anna"}})
	if code != 500 {
		t.Error(code)
	}
	has(t, page, "Not everything is deleted yet")
	if w.withKey(key, "192.0.2.1:1") == nil {
		t.Error("the key works while the account is deleted")
	}
	w.notes.err = nil
	_, page = b.post("/delete", url.Values{"name": {"anna"}})
	has(t, page, "Everything is deleted")
	if len(w.notes.text) != 1 {
		t.Errorf("left: %v", w.notes.text)
	}
	if _, page = b.get("/"); !strings.Contains(page, "Sign in with GitHub") {
		t.Error("still signed in")
	}
	if ben.account().Name != "ben" {
		t.Error("ben is gone")
	}
}

func TestLimits(t *testing.T) {
	w := newWorld(t)
	b := w.as(1, "anna")
	_, key, _ := w.acc.AddKey(t.Context(), b.account().ID, account.KindCloud, "cloud")
	for range limitWrongKey.max {
		if e := api.AsError(w.withKey("wrong", "[2001:db8::1]:1")); e.Code != api.CodeUnauthorized {
			t.Fatal(e)
		}
	}
	// Another address of the same connection counts as the same.
	if e := api.AsError(w.withKey("wrong", "[2001:db8::2]:1")); e.Code != api.CodeUnavailable {
		t.Errorf("one too many: %v", e)
	}
	if err := w.withKey(key, "[2001:db8::1]:1"); err != nil {
		t.Errorf("a key that works is held up by wrong ones: %v", err)
	}
	if e := api.AsError(w.withKey("wrong", "192.0.2.1:1")); e.Code != api.CodeUnauthorized {
		t.Errorf("another address: %v", e)
	}
	w.clock.add(limitWrongKey.per)
	if e := api.AsError(w.withKey("wrong", "[2001:db8::1]:1")); e.Code != api.CodeUnauthorized {
		t.Errorf("later: %v", e)
	}

	stay := w.browser()
	stay.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	last := 0
	for range limitSignIn.max + 1 {
		last, _ = stay.get("/signin/github")
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("sign-ins without end: %d", last)
	}
	for range limitWrongCode.max {
		w.fetch("wrong", "wrong")
	}
	if code, _ := w.fetch("wrong", "wrong"); code != http.StatusTooManyRequests {
		t.Errorf("wrong codes without end: %d", code)
	}
}

func TestTheLimiterStaysSmall(t *testing.T) {
	l := newLimiter(&clockAt{t: time.Unix(1e9, 0)})
	for i := range maxCounted + 500 {
		l.hit(limitWrongKey, fmt.Sprint(i))
	}
	if len(l.seen) > maxCounted {
		t.Error(len(l.seen))
	}
}

func TestCaller(t *testing.T) {
	for _, c := range []struct{ remote, forwarded, want string }{
		{"192.0.2.7:1", "", "192.0.2.7"},
		{"192.0.2.7:1", "198.51.100.1", "192.0.2.7"}, // not from our proxy
		{"127.0.0.1:1", "10.9.9.9, 198.51.100.1", "198.51.100.1"},
		{"[::1]:1", "::ffff:198.51.100.1", "198.51.100.1"},
		{"127.0.0.1:1", "nonsense", "127.0.0.1"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := caller(r).String(); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

func TestTheLogHoldsNoTextAndNoKey(t *testing.T) {
	w := newWorld(t)
	b := w.as(1, "anna")
	w.notes.text[b.account().Space] = "secret text"
	_, page := b.post("/keys", url.Values{"name": {"garden-laptop"}})
	key := regexp.MustCompile(account.KeyPrefix + `[\w-]{43}`).FindString(page)
	w.withKey("bycatch_wrong", "192.0.2.77:1")
	b.post("/export", nil)
	b.post("/signout", nil)
	log := fmt.Sprintf("%+v", w.events)
	has(t, log, DidSignIn, DidMakeKey, RefusedKey, DidExport, DidSignOut, "192.0.2.0/24")
	for _, no := range []string{"anna", "garden-laptop", "secret text", key, "bycatch_wrong", "192.0.2.77"} {
		if strings.Contains(log, no) {
			t.Errorf("the log holds %q: %s", no, log)
		}
	}
}

func TestHeadersAndCookies(t *testing.T) {
	w := newWorld(t)
	site, err := New(Options{Accounts: w.acc, Notes: w.notes, URL: "https://bycatch.example", GitHub: w.site.GitHub})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, httptest.NewRequest("GET", "http://evil.example/signin/github", nil))
	res := rec.Result()
	c := res.Cookies()[0]
	if c.Name != "__Host-signin" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Errorf("%+v", c)
	}
	// The address comes from the settings, whatever the request says.
	if to := res.Header.Get("Location"); !strings.Contains(to, url.QueryEscape("https://bycatch.example/signin/github/callback")) || strings.Contains(to, "evil") {
		t.Error(to)
	}
	h := res.Header
	if h.Get("Cache-Control") != "no-store" || h.Get("Strict-Transport-Security") == "" || h.Get("X-Frame-Options") != "DENY" ||
		!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("%v", h)
	}
	for _, bad := range []string{"", "bycatch.example", "http://bycatch.example", "https://a@b.example", "https://b.example/x", "https://b.example?x"} {
		if _, err := New(Options{Accounts: w.acc, Notes: w.notes, URL: bad, GitHub: w.site.GitHub}); err == nil {
			t.Errorf("%q was taken as the address", bad)
		}
	}
}
