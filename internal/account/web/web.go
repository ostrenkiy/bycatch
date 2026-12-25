// Package web is the sign-in and the account page of a server that holds the inboxes of several
// people. It has few pages, on purpose: notes belong in the chat and in the person's own tools.
//
//	GET  /                          sign in, or the account page
//	GET  /signin/github             to GitHub, and back to /signin/github/callback
//	GET  /connect                   a program on a computer asks to be connected
//	POST /connect                   the person's yes or no; a code goes back to that program
//	POST /connect/key               the program trades the code for the key of the computer
//	     /app, /app/token           an app such as Claude is let in (apps.go)
//	POST /keys, /keys/{id}/remove   make a key for cloud sessions, take a key back
//	POST /export, /delete           everything the account has
//	POST /signout, /signout/all     this browser, or every one
//
// How a computer is connected follows RFC 8252 with RFC 7636: the program listens on 127.0.0.1,
// the browser brings it a code there, and only the program knows what makes the code work. So
// a link that somebody else sends can never bring that person a key.
//
// Pages carry no script, and what a person typed or a computer said is escaped by html/template.
package web

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/limit"
)

// Notes is what the account page has to do with the inboxes in a space.
type Notes interface {
	Usage(ctx context.Context, space string) (Usage, error)

	// Export writes everything the space has; add begins the next file of the archive.
	Export(ctx context.Context, space string, add func(name string) (io.Writer, error)) error

	// Delete deletes everything the space has, and has to be safe to repeat. The keys do
	// not work any more by then, but a request that began before may still run: Delete waits
	// for it or makes it fail.
	Delete(ctx context.Context, space string) error
}

// Usage is how much a space has.
type Usage struct {
	Projects, Notes int
	Bytes           int64
}

// Event is one line of the access log. It says who did what and never with which words: no name
// of a person, a computer or a project, no key, and only the rough part of the address.
type Event struct {
	Time    time.Time
	What    string
	Account string // its id, where it is known
	Key     string // its id
	From    string
	Err     string // what failed inside the server
}

// What an Event can say.
const (
	DidSignIn       = "signed in"
	DidSignOut      = "signed out"
	DidSignOutAll   = "signed out everywhere"
	DidConnect      = "computer connected"
	DidConnectApp   = "app connected"
	DidEndCopied    = "app disconnected: its token was used twice"
	DidMakeKey      = "key made"
	DidRemoveKey    = "key taken back"
	DidExport       = "exported"
	DidDelete       = "account deleted"
	RefusedStranger = "refused: not invited"
	RefusedKey      = "refused: wrong key"
	RefusedCode     = "refused: wrong code"
	RefusedLimit    = "refused: too many attempts"
	Failed          = "failed"
)

// Options configure a Site.
type Options struct {
	Accounts *account.Accounts
	Notes    Notes
	GitHub   GitHub

	// URL is the address people use, such as https://notes.example. It has to be https,
	// except on this machine. What a request says about it never counts.
	URL string

	// API is the address programs use, shown beside a new key; empty is URL. The pages' cookies
	// stay with the host of URL, so a server on another host can take keys only.
	API string

	// Log gets the access log; nil discards it. It is called before the answer is sent, so a
	// server that must not lose DidRemoveKey or DidDelete when it goes back to an older copy
	// can make a new copy here.
	Log func(Event)

	Clock clock.Clock // nil is the system's

	// AppClient reads the documents of apps. nil is the usual client; tests put a made-up maker there.
	AppClient *http.Client
}

// Site serves the pages. Its other methods say who sends a request.
type Site struct {
	Options
	origin  string
	secure  bool
	limits  *limit.Limiter
	docs    appDocs
	handler http.Handler
}

// New checks the options and returns the site.
func New(o Options) (*Site, error) {
	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" ||
		u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return nil, api.Errorf(api.CodeUsage, "the address of the server has to look like https://notes.example").
			Hint("plain http works only on this machine, for a trial")
	}
	if o.GitHub.ClientID == "" || o.GitHub.ClientSecret == "" {
		return nil, api.Errorf(api.CodeUsage, "sign-in needs the id and the secret of a GitHub OAuth app")
	}
	if o.Accounts == nil || o.Notes == nil {
		return nil, api.Errorf(api.CodeInternal, "the account pages need the accounts and their notes")
	}
	if o.API == "" {
		o.API = u.Scheme + "://" + u.Host
	}
	if o.Clock == nil {
		o.Clock = clock.System()
	}
	if o.Log == nil {
		o.Log = func(Event) {}
	}
	s := &Site{Options: o, origin: u.Scheme + "://" + u.Host, secure: u.Scheme == "https", limits: limit.New(o.Clock), docs: appDocs{seen: map[string]appDoc{}}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /style.css", asset("text/css; charset=utf-8", styleCSS))
	mux.HandleFunc("GET /icon.svg", asset("image/svg+xml", iconSVG))
	mux.HandleFunc("GET /signin/github", s.signIn)
	mux.HandleFunc("GET /signin/github/callback", s.callback)
	mux.HandleFunc("GET /connect", s.connect)
	mux.HandleFunc("POST /connect", s.person(s.connectAnswer))
	mux.HandleFunc("POST /connect/key", s.connectKey)
	mux.HandleFunc("GET /connect/key", func(w http.ResponseWriter, r *http.Request) {
		// By this a program sees that people sign in here, before it sends anybody.
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, api.Response{Error: api.Errorf(api.CodeUsage, `send {"code":"…","verifier":"…"} with POST`)})
	})
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.appServer)
	mux.HandleFunc("GET /app", s.app)
	mux.HandleFunc("POST /app", s.person(s.appAnswer))
	mux.HandleFunc("POST /app/token", s.appToken)
	mux.HandleFunc("POST /keys", s.person(s.makeKey))
	mux.HandleFunc("POST /keys/{id}/remove", s.person(s.removeKey))
	mux.HandleFunc("POST /export", s.person(s.export))
	mux.HandleFunc("POST /delete", s.person(s.delete))
	mux.HandleFunc("POST /signout", s.signOut)
	mux.HandleFunc("POST /signout/all", s.person(s.signOutAll))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.say(w, http.StatusNotFound, "There is nothing here", "The address may be old, or have a typing mistake.")
	})

	// Another site must not be able to press a button here. The cookie is SameSite as well.
	cop := http.NewCrossOriginProtection()
	if err := cop.AddTrustedOrigin(s.origin); err != nil {
		return nil, api.Errorf(api.CodeUsage, "the address of the server cannot be used: %v", err)
	}
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.say(w, http.StatusForbidden, "That came from another site", "Nothing was changed. Open your account page and try it there.")
	}))
	guarded := cop.Handler(mux)
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Not no-referrer: a browser would then send "null" as the origin of our own forms.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", policy(""))
		if s.secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		guarded.ServeHTTP(w, r)
	})
	return s, nil
}

func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.handler.ServeHTTP(w, r) }

// policy allows our own style and nothing else, so no script runs even if one got into a page.
// Browsers hold the redirect after a form to form-action too, which is why the page that connects
// a computer names that computer's address there.
func policy(formTo string) string {
	return "default-src 'none'; style-src 'self'; img-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'" + formTo
}

func loopback(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.IsLoopback()
}

func (s *Site) log(r *http.Request, e Event) {
	e.Time, e.From = s.Clock.Now(), limit.Rough(limit.Caller(r))
	s.Log(e)
}

// allow counts one attempt from the address of a request.
func (s *Site) allow(r *http.Request, l limit.Rule) bool {
	if s.limits.Hit(l, limit.Network(limit.Caller(r))) {
		return true
	}
	s.log(r, Event{What: RefusedLimit})
	return false
}

// allowAccount counts one for an account.
func (s *Site) allowAccount(r *http.Request, l limit.Rule, acc string) bool {
	if s.limits.Hit(l, acc) {
		return true
	}
	s.log(r, Event{What: RefusedLimit, Account: acc})
	return false
}

// Key returns the key a request carries as a bearer token. It says which space the request may use
// and what carries the key (Kind). A yes that comes with the key of a computer or of a cloud
// session is an agent's word.
// A key that works is never held up by the wrong ones that come from the same address, because
// cloud sessions of many people share addresses.
func (s *Site) Key(r *http.Request) (account.Key, error) {
	token := bearer(r)
	if token == "" {
		return account.Key{}, api.Errorf(api.CodeUnauthorized, "the request carries no key")
	}
	k, err := s.Accounts.Key(r.Context(), token)
	if err == nil {
		if !s.allowAccount(r, limitRequests, k.Space) {
			return account.Key{}, api.Errorf(api.CodeUnavailable, "your programs asked this server too often").Hint("wait ten minutes")
		}
		return k, nil
	}
	if e := api.AsError(err); e.Code != api.CodeUnauthorized {
		return account.Key{}, e
	}
	if !s.allow(r, limitWrongKey) {
		return account.Key{}, api.Errorf(api.CodeUnavailable, "too many wrong keys came from this address").Hint("wait ten minutes")
	}
	s.log(r, Event{What: RefusedKey})
	return account.Key{}, err
}

func bearer(r *http.Request) string {
	scheme, token, _ := strings.Cut(strings.TrimSpace(r.Header.Get("Authorization")), " ")
	if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// EndKey takes back the key that a request carries, for a computer that disconnects itself. Who
// has a key may always end it.
func (s *Site) EndKey(r *http.Request) error {
	k, err := s.Key(r)
	if err != nil {
		return err
	}
	if err := s.Accounts.RemoveKey(r.Context(), k.Account, k.ID); err != nil {
		return err
	}
	s.log(r, Event{What: DidRemoveKey, Account: k.Account, Key: k.ID})
	return nil
}

// Person returns the account of the person who is signed in in the browser that sends a request.
// This is the word of a person. A handler that changes something for them has to
// refuse other sites, as this one does with http.CrossOriginProtection.
func (s *Site) Person(r *http.Request) (account.Account, error) {
	c, err := r.Cookie(s.cookie("browser"))
	if err != nil {
		return account.Account{}, api.Errorf(api.CodeUnauthorized, "nobody is signed in here")
	}
	return s.Accounts.Browser(r.Context(), c.Value)
}

// cookie is the name of a cookie. With the prefix a browser takes it only from this very host,
// over https, so no neighbour under the same domain can put one here.
func (s *Site) cookie(name string) string {
	if s.secure {
		return "__Host-" + name
	}
	return name
}

func (s *Site) setCookie(w http.ResponseWriter, name, value string, lasts time.Duration) {
	c := &http.Cookie{Name: s.cookie(name), Value: value, Path: "/", HttpOnly: true, Secure: s.secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(lasts / time.Second)}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

// person lets a request through only for somebody who is signed in.
func (s *Site) person(next func(http.ResponseWriter, *http.Request, account.Account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		acc, err := s.Person(r)
		if err != nil {
			if api.AsError(err).Code == api.CodeUnauthorized {
				s.say(w, http.StatusUnauthorized, "You are not signed in any more", "Nothing was changed. Sign in and try it again.")
				return
			}
			s.fail(w, r, "", err)
			return
		}
		next(w, r, acc)
	}
}

func (s *Site) tooMany(w http.ResponseWriter, l limit.Rule) {
	w.Header().Set("Retry-After", strconv.Itoa(int(l.Per/time.Second)))
	wait := "Wait ten minutes and try again."
	if l.Per >= time.Hour {
		wait = "Wait an hour and try again."
	}
	s.say(w, http.StatusTooManyRequests, "Too many attempts", wait)
}

// fail answers an error. What went wrong inside goes to the log; the person hears what to do.
func (s *Site) fail(w http.ResponseWriter, r *http.Request, acc string, err error) {
	e := api.AsError(err)
	switch e.Code {
	case api.CodeUsage, api.CodeRefused, api.CodeConflict, api.CodeNotFound:
		status := map[api.Code]int{api.CodeUsage: 400, api.CodeNotFound: 404}[e.Code]
		if status == 0 {
			status = http.StatusConflict
		}
		text := "Nothing was changed."
		if len(e.Hints) > 0 {
			text += " " + sentence(e.Hints[0])
		}
		s.say(w, status, strings.TrimSuffix(sentence(e.Message), "."), text)
		return
	case api.CodeUnavailable:
		s.log(r, Event{What: Failed, Account: acc, Err: e.Message})
		s.say(w, http.StatusServiceUnavailable, "The server is busy", "Nothing was changed. Try it again in a moment.")
		return
	}
	s.log(r, Event{What: Failed, Account: acc, Err: e.Message})
	s.say(w, http.StatusInternalServerError, "That did not work", "The mistake is on our side. Try it again, and tell the person who runs this server if it stays.")
}

func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

func (s *Site) home(w http.ResponseWriter, r *http.Request) {
	acc, err := s.Person(r)
	if err != nil {
		if api.AsError(err).Code != api.CodeUnauthorized {
			s.fail(w, r, "", err)
			return
		}
		s.page(w, http.StatusOK, "signin", signInData{})
		return
	}
	s.accountPage(w, r, http.StatusOK, acc, "")
}

func (s *Site) accountPage(w http.ResponseWriter, r *http.Request, status int, acc account.Account, wrong string) {
	if acc.Closing {
		s.page(w, status, "closing", acc)
		return
	}
	keys, err := s.Accounts.Keys(r.Context(), acc.ID)
	if err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	usage, err := s.Notes.Usage(r.Context(), acc.Space)
	if err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	d := accountData{Account: acc, Usage: usage, Wrong: wrong, Login: brand.Cmd("login", strings.TrimPrefix(s.origin, "https://")), Connector: s.Connector()}
	now := s.Clock.Now()
	for _, k := range keys {
		d.Keys = append(d.Keys, keyRow{Key: k, Since: day(k.Created), Last: ago(now, k.Used)})
	}
	s.page(w, status, "account", d)
}

// flow is what a browser keeps between leaving for GitHub and coming back.
type flow struct {
	State    string
	Verifier string
	Then     string // the query of what was asked before, a computer or an app (onward), or empty
}

// onward is the page that somebody who signed in goes on to. The query is read anew each time, so
// it leads to one of these pages and nowhere else.
func onward(v url.Values) (path, query string) {
	if c, ok := readConnect(v); ok {
		return "/connect", c.query()
	}
	if a, ok := readApp(v); ok {
		return "/app", a.query()
	}
	return "/", ""
}

func random() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Site) back() string { return s.origin + "/signin/github/callback" }

func (s *Site) signIn(w http.ResponseWriter, r *http.Request) {
	if !s.allow(r, limitSignIn) {
		s.tooMany(w, limitSignIn)
		return
	}
	f := flow{State: random(), Verifier: random()}
	_, f.Then = onward(r.URL.Query())
	data, _ := json.Marshal(f)
	s.setCookie(w, "signin", base64.RawURLEncoding.EncodeToString(data), 10*time.Minute)
	http.Redirect(w, r, s.GitHub.start(f.State, challenge(f.Verifier), s.back()), http.StatusSeeOther)
}

func (s *Site) callback(w http.ResponseWriter, r *http.Request) {
	if !s.allow(r, limitCallback) {
		s.tooMany(w, limitCallback)
		return
	}
	var f flow
	if c, err := r.Cookie(s.cookie("signin")); err == nil {
		data, _ := base64.RawURLEncoding.DecodeString(c.Value)
		_ = json.Unmarshal(data, &f) // what cannot be read stays empty and is refused
	}
	s.setCookie(w, "signin", "", 0)
	q := r.URL.Query()
	// Whoever comes back has to be the browser that left. Otherwise a link could sign somebody
	// in to an account that is not theirs, and their notes would go there.
	if f.State == "" || f.Verifier == "" || subtle.ConstantTimeCompare([]byte(f.State), []byte(q.Get("state"))) != 1 {
		s.say(w, http.StatusBadRequest, "This sign-in ran out", "It was started a while ago, or in another browser. Sign in again.")
		return
	}
	if q.Get("error") == "access_denied" {
		s.say(w, http.StatusOK, "You are not signed in", "You stopped at GitHub, and nothing was kept.")
		return
	}
	if q.Get("code") == "" {
		s.say(w, http.StatusBadGateway, "GitHub did not sign you in", "Try it again in a moment.")
		return
	}
	who, err := s.GitHub.finish(r.Context(), q.Get("code"), f.Verifier, s.back())
	if err != nil {
		s.log(r, Event{What: Failed, Err: "sign-in with GitHub: " + err.Error()})
		s.say(w, http.StatusBadGateway, "GitHub did not sign you in", "Try it again in a moment.")
		return
	}
	acc, browser, err := s.Accounts.SignIn(r.Context(), who)
	if errors.Is(err, account.ErrNotInvited) {
		s.log(r, Event{What: RefusedStranger})
		s.page(w, http.StatusForbidden, "stranger", who)
		return
	} else if err != nil {
		s.fail(w, r, "", err)
		return
	}
	s.log(r, Event{What: DidSignIn, Account: acc.ID})
	s.setCookie(w, "browser", browser, account.BrowserLasts)
	then, _ := url.ParseQuery(f.Then) // what cannot be read leads to the account
	to, query := onward(then)
	if query != "" {
		to += "?" + query
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// connectRequest is what a program on a computer asks for.
type connectRequest struct {
	Port      int
	State     string // the program's own, handed back to it
	Challenge string
	Name      string // of the computer
}

var stateForm = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

func readConnect(v url.Values) (connectRequest, bool) {
	port, err := strconv.Atoi(v.Get("port"))
	c := connectRequest{Port: port, State: v.Get("state"), Challenge: v.Get("challenge"), Name: account.CleanName(v.Get("name"))}
	return c, err == nil && port >= 1024 && port <= 65535 && stateForm.MatchString(c.State) && account.ValidChallenge(c.Challenge) && c.Name != ""
}

func (c connectRequest) query() string {
	return url.Values{"port": {strconv.Itoa(c.Port)}, "state": {c.State}, "challenge": {c.Challenge}, "name": {c.Name}}.Encode()
}

// at is the address the program listens on: a number, so that no name can lead elsewhere.
func (c connectRequest) at() string { return "http://127.0.0.1:" + strconv.Itoa(c.Port) }

func (s *Site) connect(w http.ResponseWriter, r *http.Request) {
	c, ok := readConnect(r.URL.Query())
	if !ok {
		s.say(w, http.StatusBadRequest, "This link is not complete", "Start again on the computer you want to connect.")
		return
	}
	acc, err := s.Person(r)
	if err != nil {
		if api.AsError(err).Code != api.CodeUnauthorized {
			s.fail(w, r, "", err)
			return
		}
		s.page(w, http.StatusOK, "signin", signInData{Computer: c.Name, Query: c.query()})
		return
	}
	if acc.Closing {
		s.accountPage(w, r, http.StatusConflict, acc, "")
		return
	}
	w.Header().Set("Content-Security-Policy", policy(" "+c.at()))
	s.page(w, http.StatusOK, "connect", connectData{Account: acc, connectRequest: c})
}

func (s *Site) connectAnswer(w http.ResponseWriter, r *http.Request, acc account.Account) {
	if err := r.ParseForm(); err != nil {
		s.say(w, http.StatusBadRequest, "This request is not complete", "Start again on the computer you want to connect.")
		return
	}
	c, ok := readConnect(r.PostForm)
	if !ok {
		s.say(w, http.StatusBadRequest, "This request is not complete", "Start again on the computer you want to connect.")
		return
	}
	answer := url.Values{"state": {c.State}}
	if r.PostForm.Get("answer") != "yes" {
		answer.Set("error", "access_denied")
	} else {
		if !s.allowAccount(r, limitNewKey, acc.ID) {
			s.tooMany(w, limitNewKey)
			return
		}
		code, err := s.Accounts.AddCode(r.Context(), acc.ID, c.Name, c.Challenge)
		if err != nil {
			s.fail(w, r, acc.ID, err)
			return
		}
		answer.Set("code", code)
	}
	http.Redirect(w, r, c.at()+"/?"+answer.Encode(), http.StatusSeeOther)
}

// connectKey answers a program and not a browser, so it speaks JSON, in the envelope of the
// server's other operations.
func (s *Site) connectKey(w http.ResponseWriter, r *http.Request) {
	if s.limits.Full(limitWrongCode, limit.Network(limit.Caller(r))) {
		s.log(r, Event{What: RefusedLimit})
		writeJSON(w, http.StatusTooManyRequests, api.Response{Error: api.Errorf(api.CodeUnavailable, "too many wrong codes came from this address").Hint("wait ten minutes")})
		return
	}
	var ask struct{ Code, Verifier string }
	if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
		writeJSON(w, http.StatusBadRequest, api.Response{Error: api.Errorf(api.CodeUsage, `send {"code":"…","verifier":"…"}`)})
		return
	}
	k, key, err := s.Accounts.UseCode(r.Context(), ask.Code, ask.Verifier)
	if err != nil {
		e := api.AsError(err)
		status := http.StatusConflict
		switch e.Code {
		case api.CodeUnauthorized:
			status = http.StatusUnauthorized
			s.limits.Hit(limitWrongCode, limit.Network(limit.Caller(r)))
			s.log(r, Event{What: RefusedCode})
		case api.CodeUnavailable:
			status = http.StatusServiceUnavailable
		case api.CodeInternal:
			status = http.StatusInternalServerError
			s.log(r, Event{What: Failed, Err: e.Message})
			e = api.Errorf(api.CodeInternal, "the server could not connect this computer").Hint("try it again")
		}
		writeJSON(w, status, api.Response{Error: e})
		return
	}
	s.log(r, Event{What: DidConnect, Account: k.Account, Key: k.ID})
	result, _ := json.Marshal(map[string]string{"key": key, "name": k.Name, "server": s.API})
	writeJSON(w, http.StatusOK, api.Response{Result: result})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// makeKey shows a key for cloud sessions, once. The page is the answer to the form, so the key is
// in no address and nowhere on the server.
func (s *Site) makeKey(w http.ResponseWriter, r *http.Request, acc account.Account) {
	name := account.CleanName(r.PostFormValue("name"))
	if name == "" {
		s.accountPage(w, r, http.StatusBadRequest, acc, "The key needs a name, so that you can tell it from the others.")
		return
	}
	if !s.allowAccount(r, limitNewKey, acc.ID) {
		s.tooMany(w, limitNewKey)
		return
	}
	k, key, err := s.Accounts.AddKey(r.Context(), acc.ID, account.KindCloud, name)
	if err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	s.log(r, Event{What: DidMakeKey, Account: acc.ID, Key: k.ID})
	s.page(w, http.StatusOK, "key", keyData{Account: acc, Name: k.Name, Key: key, Server: s.API})
}

func (s *Site) removeKey(w http.ResponseWriter, r *http.Request, acc account.Account) {
	id := r.PathValue("id")
	err := s.Accounts.RemoveKey(r.Context(), acc.ID, id)
	if err != nil && api.AsError(err).Code != api.CodeNotFound { // a second click finds nothing, which is fine
		s.fail(w, r, acc.ID, err)
		return
	}
	if err == nil {
		s.log(r, Event{What: DidRemoveKey, Account: acc.ID, Key: id})
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Site) signOut(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cookie("browser")); err == nil {
		acc, _ := s.Person(r)
		if err := s.Accounts.SignOut(r.Context(), c.Value); err != nil {
			s.fail(w, r, acc.ID, err)
			return
		}
		s.log(r, Event{What: DidSignOut, Account: acc.ID})
	}
	s.setCookie(w, "browser", "", 0)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Site) signOutAll(w http.ResponseWriter, r *http.Request, acc account.Account) {
	if err := s.Accounts.SignOutAll(r.Context(), acc.ID); err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	s.log(r, Event{What: DidSignOutAll, Account: acc.ID})
	s.setCookie(w, "browser", "", 0)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Site) export(w http.ResponseWriter, r *http.Request, acc account.Account) {
	if !s.allowAccount(r, limitExport, acc.ID) {
		s.tooMany(w, limitExport)
		return
	}
	keys, err := s.Accounts.Keys(r.Context(), acc.ID)
	if err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	// A slow line may take longer than a page may.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(15 * time.Minute))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+exportName+`"`)
	z := zip.NewWriter(w)
	add := func(name string) (io.Writer, error) {
		return z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: s.Clock.Now()})
	}
	if err = exportAccount(add, acc, keys); err == nil {
		if err = s.Notes.Export(r.Context(), acc.Space, add); err == nil {
			err = z.Close()
		}
	}
	if err != nil {
		s.log(r, Event{What: Failed, Account: acc.ID, Err: "export: " + err.Error()})
		// Cut the connection: half an archive must not look like a whole one.
		panic(http.ErrAbortHandler)
	}
	s.log(r, Event{What: DidExport, Account: acc.ID})
}

func exportAccount(add func(string) (io.Writer, error), acc account.Account, keys []account.Key) error {
	type key struct {
		Name     string     `json:"name"`
		Kind     string     `json:"kind"`
		Created  time.Time  `json:"created"`
		LastUsed *time.Time `json:"last_used,omitempty"`
	}
	out := struct {
		Name     string    `json:"name"`
		SignedIn string    `json:"signs_in_with"`
		Created  time.Time `json:"created"`
		Keys     []key     `json:"keys"`
	}{acc.Name, acc.Service, acc.Created, []key{}}
	for _, k := range keys {
		e := key{Name: k.Name, Kind: k.Kind, Created: k.Created}
		if !k.Used.IsZero() {
			e.LastUsed = &k.Used
		}
		out.Keys = append(out.Keys, e)
	}
	w, err := add("account.json")
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

func (s *Site) delete(w http.ResponseWriter, r *http.Request, acc account.Account) {
	if typed := strings.TrimPrefix(strings.TrimSpace(r.PostFormValue("name")), "@"); !strings.EqualFold(typed, acc.Name) {
		s.accountPage(w, r, http.StatusBadRequest, acc, "Nothing was deleted. Type "+acc.Name+" to confirm it.")
		return
	}
	// Goes on when the browser is closed.
	if err := s.Accounts.Delete(context.WithoutCancel(r.Context()), acc.ID, s.Notes.Delete); err != nil {
		s.log(r, Event{What: Failed, Account: acc.ID, Err: "delete: " + api.AsError(err).Message})
		if now, err := s.Person(r); err == nil && now.Closing {
			s.accountPage(w, r, http.StatusInternalServerError, now, "")
			return
		}
		s.fail(w, r, acc.ID, err)
		return
	}
	s.log(r, Event{What: DidDelete, Account: acc.ID})
	s.setCookie(w, "browser", "", 0)
	s.say(w, http.StatusOK, "Everything is deleted", "Your account, your keys and all your notes on this server are gone.")
}
