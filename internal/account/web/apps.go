package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/limit"
)

// An app such as Claude or ChatGPT is let in with OAuth 2.1, as the authorization part of the Model
// Context Protocol (2025-11-25 and 2026-07-28) asks for it:
//
//	GET  /.well-known/oauth-authorization-server   where everything is (RFC 8414)
//	GET  /app                                      the app asks, through the person's browser
//	POST /app                                      the person's yes or no; a code goes back to the app
//	POST /app/token                                the app trades the code, or a refresh token, for tokens
//
// An app says who it is with the address of a document about itself (Client ID Metadata Document).
// Only the documents of the makers named below are read, and a code goes only to an address under the
// same host. So no request can make this server call any other address, and nobody can register an
// app that only looks like one of them. There is no self-registration.

// appMakers are the hosts whose apps are let in, and what people call the app.
var appMakers = map[string]string{
	"claude.ai":   "Claude",
	"chatgpt.com": "ChatGPT",
}

// appPath is where on those hosts the documents lie.
const appPath = "/oauth/"

const (
	// Scope is the one right an app can have: the three things of the connector.
	Scope = "notes"

	// ConnectorPath is where the connector is, at the address for programs.
	ConnectorPath = "/mcp"

	maxAppQuery = 2500 // it travels through GitHub in a cookie, which holds 4 KB
	appDocLasts = time.Hour
	maxAppDocs  = 100
)

// Connector is the address that a person gives to an app.
func (s *Site) Connector() string { return s.API + ConnectorPath }

// ResourceMetadata is what a connector says about who lets apps in (RFC 9728).
func (s *Site) ResourceMetadata() any {
	return map[string]any{
		"resource":                 s.Connector(),
		"resource_name":            brand.Title,
		"authorization_servers":    []string{s.origin},
		"scopes_supported":         []string{Scope},
		"bearer_methods_supported": []string{"header"},
	}
}

func (s *Site) appServer(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         s.origin,
		"authorization_endpoint":                         s.origin + "/app",
		"token_endpoint":                                 s.origin + "/app/token",
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"code_challenge_methods_supported":               []string{"S256"},
		"scopes_supported":                               []string{Scope},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

// appRequest is what an app asks for.
type appRequest struct {
	Client   string // the address of the document about it
	Redirect string // where it wants the code
	Name     string // Claude, by the host of Client and not by its own word

	values url.Values // all that counts, for the way through the browser
}

var appFields = []string{"client_id", "redirect_uri", "response_type", "state", "code_challenge", "code_challenge_method", "resource"}

// readApp reads a request, and says whether it comes from an app that can be let in.
func readApp(v url.Values) (appRequest, bool) {
	a := appRequest{Client: v.Get("client_id"), Redirect: v.Get("redirect_uri"), values: url.Values{}}
	for _, f := range appFields {
		if v.Has(f) {
			a.values.Set(f, v.Get(f))
		}
	}
	u, err := url.Parse(a.Client)
	if err != nil || len(a.query()) > maxAppQuery || a.Redirect == "" {
		return a, false
	}
	a.Name = appMakers[u.Host]
	// Written back it has to be the same text: then there is no user, no port and no other trick in it.
	plain := u.Scheme == "https" && a.Client == "https://"+u.Host+u.Path && !strings.ContainsAny(a.Client, "%\\") && !strings.Contains(u.Path, "..")
	return a, a.Name != "" && plain && strings.HasPrefix(u.Path, appPath)
}

func (a appRequest) query() string { return a.values.Encode() }

// Fields are the hidden fields of the form.
func (a appRequest) Fields() map[string]string {
	out := map[string]string{}
	for f := range a.values {
		out[f] = a.values.Get(f)
	}
	return out
}

// Back is the host that the person goes back to.
func (a appRequest) Back() string {
	u, _ := url.Parse(a.Redirect)
	return u.Host
}

// appDocs are the documents that were read.
type appDocs struct {
	mu   sync.Mutex
	seen map[string]appDoc
}

type appDoc struct {
	redirects []string
	until     time.Time
}

// redirects returns the addresses that the document of an app names. The caller has checked the
// address of the document with readApp.
func (s *Site) redirects(ctx context.Context, client string) ([]string, error) {
	now := s.Clock.Now()
	s.docs.mu.Lock()
	d, ok := s.docs.seen[client]
	s.docs.mu.Unlock()
	if ok && now.Before(d.until) {
		return d.redirects, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, client, nil)
	if err != nil {
		return nil, errors.New("the address cannot be used")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", brand.Title)
	c := http.Client{}
	if s.AppClient != nil {
		c = *s.AppClient
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the answer had status %d", resp.StatusCode)
	}
	var doc struct {
		ClientID  string   `json:"client_id"`
		Redirects []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&doc); err != nil {
		return nil, errors.New("the answer was no JSON")
	}
	if doc.ClientID != client {
		return nil, errors.New("the document is about another app")
	}
	s.docs.mu.Lock()
	defer s.docs.mu.Unlock()
	if len(s.docs.seen) >= maxAppDocs {
		clear(s.docs.seen)
	}
	s.docs.seen[client] = appDoc{doc.Redirects, now.Add(appDocLasts)}
	return doc.Redirects, nil
}

// sameHost reports whether a code can go to an address: only to the maker of the app itself.
func (a appRequest) sameHost() bool {
	u, err := url.Parse(a.Redirect)
	c, _ := url.Parse(a.Client)
	return err == nil && u.Scheme == "https" && u.Host == c.Host && u.User == nil && u.Fragment == ""
}

// checkApp answers a request that cannot be granted, and returns false for it. Until the address of
// the app is known to be its own, nothing is sent there.
func (s *Site) checkApp(w http.ResponseWriter, r *http.Request, a appRequest, ok bool, acc account.Account) bool {
	if !ok {
		s.unknownApp(w)
		return false
	}
	// Only for people with an account, so that no stranger makes this server ask others.
	if !s.allowAccount(r, limitNewKey, acc.ID) {
		s.tooMany(w, limitNewKey)
		return false
	}
	redirects, err := s.redirects(r.Context(), a.Client)
	if err != nil {
		s.log(r, Event{What: Failed, Account: acc.ID, Err: "asking about an app: " + err.Error()})
		s.say(w, http.StatusBadGateway, a.Name+" cannot be checked now", "Nothing was connected. Try it again in a moment.")
		return false
	}
	if !slices.Contains(redirects, a.Redirect) || !a.sameHost() {
		s.unknownApp(w)
		return false
	}
	switch v := a.values; {
	case v.Get("response_type") != "code":
		s.backToApp(w, a, url.Values{"error": {"unsupported_response_type"}})
	case v.Get("code_challenge_method") != "S256" || !account.ValidChallenge(v.Get("code_challenge")):
		s.backToApp(w, a, url.Values{"error": {"invalid_request"}, "error_description": {"PKCE with S256 is needed"}})
	case v.Has("resource") && v.Get("resource") != s.Connector():
		s.backToApp(w, a, url.Values{"error": {"invalid_target"}, "error_description": {"the connector is " + s.Connector()}})
	default:
		return true
	}
	return false
}

func (s *Site) unknownApp(w http.ResponseWriter) {
	s.say(w, http.StatusBadRequest, "This app cannot be connected",
		"Claude and ChatGPT can, in their web and phone apps. On a computer, "+brand.Cmd("login")+" connects everything that runs there.")
}

// backToApp sends the browser to the app with an answer. It is a page that moves on by itself and no
// redirect: browsers hold a redirect after a form, and all that follow it, to the addresses that the
// policy of this page names, and where an app goes from there is its own business.
func (s *Site) backToApp(w http.ResponseWriter, a appRequest, answer url.Values) {
	if v := a.values; v.Has("state") {
		answer.Set("state", v.Get("state"))
	}
	answer.Set("iss", s.origin)
	u, _ := url.Parse(a.Redirect) // checked before
	q := u.Query()
	for k := range answer {
		q.Set(k, answer.Get(k))
	}
	u.RawQuery = q.Encode()
	w.Header().Set("Refresh", "0; url="+u.String())
	s.page(w, http.StatusOK, "appback", appBackData{Name: a.Name, To: u.String(), Yes: answer.Has("code")})
}

func (s *Site) app(w http.ResponseWriter, r *http.Request) {
	a, ok := readApp(r.URL.Query())
	acc, err := s.Person(r)
	switch {
	case err != nil && api.AsError(err).Code != api.CodeUnauthorized:
		s.fail(w, r, "", err)
	case err != nil && ok:
		s.page(w, http.StatusOK, "signin", signInData{App: a.Name, Query: a.query()})
	case err != nil:
		s.unknownApp(w)
	case acc.Closing:
		s.accountPage(w, r, http.StatusConflict, acc, "")
	case s.checkApp(w, r, a, ok, acc):
		s.page(w, http.StatusOK, "app", appData{Account: acc, appRequest: a})
	}
}

func (s *Site) appAnswer(w http.ResponseWriter, r *http.Request, acc account.Account) {
	if err := r.ParseForm(); err != nil {
		s.unknownApp(w)
		return
	}
	a, ok := readApp(r.PostForm)
	if !s.checkApp(w, r, a, ok, acc) {
		return
	}
	if r.PostForm.Get("answer") != "yes" {
		s.backToApp(w, a, url.Values{"error": {"access_denied"}})
		return
	}
	code, err := s.Accounts.AddAppCode(r.Context(), acc.ID, a.Name, a.values.Get("code_challenge"), account.App{Client: a.Client, Redirect: a.Redirect})
	if err != nil {
		s.fail(w, r, acc.ID, err)
		return
	}
	s.backToApp(w, a, url.Values{"code": {code}})
}

// appToken answers the server of an app. The makers send all their users from few addresses, so a
// wrong code is not held against the address it came from: with 256 random bits nobody guesses one.
func (s *Site) appToken(w http.ResponseWriter, r *http.Request) {
	no := func(status int, code, text string) {
		writeJSON(w, status, map[string]string{"error": code, "error_description": text})
	}
	if err := r.ParseForm(); err != nil {
		no(http.StatusBadRequest, "invalid_request", "send a form")
		return
	}
	f := r.PostForm
	if f.Has("resource") && f.Get("resource") != s.Connector() {
		no(http.StatusBadRequest, "invalid_target", "the connector is "+s.Connector())
		return
	}
	var k account.Key
	var t account.Tokens
	var err error
	did := DidConnectApp
	switch f.Get("grant_type") {
	case "authorization_code":
		k, t, err = s.Accounts.UseAppCode(r.Context(), f.Get("code"), f.Get("code_verifier"), account.App{Client: f.Get("client_id"), Redirect: f.Get("redirect_uri")})
	case "refresh_token":
		did = ""
		k, t, err = s.Accounts.RefreshApp(r.Context(), f.Get("refresh_token"), f.Get("client_id"))
	default:
		no(http.StatusBadRequest, "unsupported_grant_type", "authorization_code and refresh_token are")
		return
	}
	if errors.Is(err, account.ErrCopied) {
		s.log(r, Event{What: DidEndCopied, Account: k.Account, Key: k.ID})
	}
	if err != nil {
		e := api.AsError(err)
		switch e.Code {
		case api.CodeUnauthorized, api.CodeRefused, api.CodeConflict:
			if s.limits.Hit(limitWrongCode, limit.Network(limit.Caller(r))) { // the line, not the answer
				s.log(r, Event{What: RefusedCode})
			}
			no(http.StatusBadRequest, "invalid_grant", e.Message)
		case api.CodeUnavailable:
			no(http.StatusServiceUnavailable, "temporarily_unavailable", "try it again in a moment")
		default:
			s.log(r, Event{What: Failed, Err: e.Message})
			no(http.StatusInternalServerError, "server_error", "the server could not answer")
		}
		return
	}
	if did != "" {
		s.log(r, Event{What: did, Account: k.Account, Key: k.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token":  t.Access,
		"token_type":    "Bearer",
		"expires_in":    int(t.Lasts / time.Second),
		"refresh_token": t.Refresh,
		"scope":         Scope,
	})
}

// App returns the key of the app that sends a request, for the connector. An access token ends each
// hour and the app then fetches another, so a refusal is nothing to hold against an address.
func (s *Site) App(r *http.Request) (account.Key, error) {
	token := bearer(r)
	if token == "" {
		return account.Key{}, api.Errorf(api.CodeUnauthorized, "the request carries no token")
	}
	k, err := s.Accounts.AppKey(r.Context(), token)
	if err != nil {
		return account.Key{}, err
	}
	if !s.allowAccount(r, limitRequests, k.Space) {
		return account.Key{}, api.Errorf(api.CodeUnavailable, "your programs asked this server too often").Hint("wait ten minutes")
	}
	return k, nil
}
