package web

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// makers answers for the hosts of the makers, and counts how often it was asked.
type makers struct {
	docs  map[string]string
	asked int
}

func (m *makers) RoundTrip(r *http.Request) (*http.Response, error) {
	m.asked++
	resp := &http.Response{StatusCode: 404, Header: http.Header{}, Request: r}
	body := m.docs[r.URL.String()]
	if to, ok := strings.CutPrefix(body, "-> "); ok {
		resp.StatusCode, body = 302, ""
		resp.Header.Set("Location", to)
	} else if body != "" {
		resp.StatusCode = 200
	}
	resp.Body = io.NopCloser(strings.NewReader(body))
	return resp, nil
}

const (
	claudeDoc  = "https://claude.ai/oauth/mcp-oauth-client-metadata"
	claudeBack = "https://claude.ai/api/mcp/auth_callback"
)

func (w *world) makers() *makers {
	m := &makers{docs: map[string]string{claudeDoc: `{"client_id":"` + claudeDoc + `","client_name":"Someone","redirect_uris":["` + claudeBack + `","https://evil.example/x","http://localhost/callback"]}`}}
	w.site.AppClient = &http.Client{Transport: m}
	return m
}

func (w *world) ask(verifier string) url.Values {
	return url.Values{"client_id": {claudeDoc}, "redirect_uri": {claudeBack}, "response_type": {"code"}, "state": {"a+b/c="}, "scope": {"notes"},
		"code_challenge": {challenge(verifier)}, "code_challenge_method": {"S256"}, "resource": {w.srv.URL + "/mcp"}}
}

var goesTo = regexp.MustCompile(`href="(https://[^"]+)"`)

// sentTo reads where a page sends the browser, which the header and the button say alike.
func sentTo(t *testing.T, page string) *url.URL {
	t.Helper()
	m := goesTo.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("the page goes nowhere:\n%s", page)
	}
	u, err := url.Parse(html.UnescapeString(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (w *world) token(form url.Values) (int, map[string]any) {
	w.t.Helper()
	resp, err := http.PostForm(w.srv.URL+"/app/token", form)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		w.t.Fatal(err)
	}
	return resp.StatusCode, out
}

func TestAnAppIsLetIn(t *testing.T) {
	w := newWorld(t)
	m := w.makers()
	w.acc.Invite(t.Context(), ServiceGitHub, "anna")
	verifier := random()
	ask := w.ask(verifier)

	b := w.browser()
	_, page := b.get("/app?" + ask.Encode())
	has(t, page, "Sign in to connect Claude")
	if m.asked != 0 {
		t.Error("a stranger made the server ask others")
	}
	link := regexp.MustCompile(`href="(/signin/github\?[^"]+)"`).FindStringSubmatch(page)
	code, page := b.get(html.UnescapeString(link[1]))
	if code != 200 {
		t.Fatal(code)
	}
	has(t, page, "Let Claude into your inbox?", "You go back to claude.ai", "Say yes only if you just added Bycatch in Claude yourself")
	if strings.Contains(page, "Someone") {
		t.Error("the page believes the name in the document")
	}

	ask.Set("answer", "yes")
	resp, err := b.PostForm(w.srv.URL+"/app", ask)
	refresh := ""
	if err == nil {
		refresh = resp.Header.Get("Refresh")
	}
	_, page = b.read(resp, err)
	to := sentTo(t, page)
	if refresh != "0; url="+to.String() {
		t.Errorf("the header says %q and the button %s", refresh, to)
	}
	q := to.Query()
	if !strings.HasPrefix(to.String(), claudeBack+"?") || q.Get("state") != "a+b/c=" || q.Get("iss") != w.srv.URL || q.Get("code") == "" {
		t.Fatal(to)
	}
	form := url.Values{"grant_type": {"authorization_code"}, "code": {q.Get("code")}, "code_verifier": {verifier}, "client_id": {claudeDoc}, "redirect_uri": {claudeBack}, "resource": {w.srv.URL + "/mcp"}}
	status, got := w.token(form)
	if status != 200 || got["token_type"] != "Bearer" || got["expires_in"] != 3600.0 || got["refresh_token"] == "" {
		t.Fatal(status, got)
	}
	if status, got := w.token(form); status != 400 || got["error"] != "invalid_grant" {
		t.Errorf("the code twice: %d %v", status, got)
	}
	r, _ := http.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+got["access_token"].(string))
	if k, err := w.site.App(r); err != nil || k.Name != "Claude" || k.Account != b.account().ID {
		t.Fatal(k, err)
	}
	if w.withKey(got["access_token"].(string), "192.0.2.1:1") == nil {
		t.Error("a token of an app opens the address of the command")
	}
	again := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {got["refresh_token"].(string)}, "client_id": {claudeDoc}}
	if status, next := w.token(again); status != 200 || next["access_token"] == got["access_token"] {
		t.Errorf("a refresh: %d", status)
	}
	w.clock.add(3 * time.Minute)
	if status, got := w.token(again); status != 400 || got["error"] != "invalid_grant" {
		t.Errorf("a copied refresh token: %d %v", status, got)
	}
	if _, err := w.site.App(r); err == nil {
		t.Error("the app goes on after its token was copied")
	}
	if last := w.events[len(w.events)-2]; last.What != DidEndCopied || last.Key == "" {
		t.Errorf("the log says %+v", last)
	}

	ask.Set("answer", "no")
	_, page = b.post("/app", ask)
	if q := sentTo(t, page).Query(); q.Get("error") != "access_denied" || q.Has("code") || q.Get("iss") != w.srv.URL || q.Get("state") != "a+b/c=" {
		t.Errorf("a no: %v", q)
	}
	has(t, page, "Claude was not connected")
	if m.asked != 1 {
		t.Errorf("the document was read %d times", m.asked)
	}
	_, page = b.get("/")
	has(t, page, w.srv.URL+"/mcp")
}

// No request gets a code for anybody but the makers, or makes this server ask any other address.
func TestAnAppThatIsNotKnownGetsNothing(t *testing.T) {
	w := newWorld(t)
	m := w.makers()
	b := w.as(1, "anna")
	const other = "https://claude.ai/oauth/other"
	m.docs[other] = `{"client_id":"` + claudeDoc + `","redirect_uris":["` + claudeBack + `"]}`
	m.docs["https://claude.ai/oauth/moved"] = "-> " + claudeDoc
	for name, set := range map[string][2]string{
		"another maker":             {"client_id", "https://evil.example/oauth/client.json"},
		"this machine":              {"client_id", "https://127.0.0.1/oauth/client.json"},
		"a name before the host":    {"client_id", "https://claude.ai@evil.example/oauth/x"},
		"a longer host":             {"client_id", "https://claude.ai.evil.example/oauth/x"},
		"plain http":                {"client_id", "http://claude.ai/oauth/mcp-oauth-client-metadata"},
		"a port":                    {"client_id", "https://claude.ai:8443/oauth/x"},
		"another folder":            {"client_id", "https://claude.ai/share/x"},
		"the way up":                {"client_id", "https://claude.ai/oauth/../share/x"},
		"the way up, written so":    {"client_id", "https://claude.ai/oauth/%2e%2e/share/x"},
		"a question behind it":      {"client_id", "https://claude.ai/oauth/x?y=z"},
		"a word and no address":     {"client_id", "claude"},
		"nothing":                   {"client_id", ""},
		"nowhere to go back":        {"redirect_uri", ""},
		"back elsewhere":            {"redirect_uri", "https://claude.ai/elsewhere"},
		"back to a listed stranger": {"redirect_uri", "https://evil.example/x"},
		"back to this computer":     {"redirect_uri", "http://localhost/callback"},
		"the document of another":   {"client_id", other},
		"a document that moved":     {"client_id", "https://claude.ai/oauth/moved"},
		"more than a cookie holds":  {"state", strings.Repeat("x", 3000)},
	} {
		w.clock.add(time.Hour) // the limits start anew
		ask := w.ask(random())
		ask.Set(set[0], set[1])
		ask.Set("answer", "yes")
		for _, page := range []string{func() string { _, p := b.get("/app?" + ask.Encode()); return p }(), func() string { _, p := b.post("/app", ask); return p }()} {
			if goesTo.MatchString(page) || strings.Contains(page, "Yes, connect") {
				t.Errorf("%s goes on:\n%s", name, page)
			}
		}
	}
	before := m.asked
	for name, set := range map[string][3]string{
		"no PKCE":              {"code_challenge", "", "invalid_request"},
		"plain PKCE":           {"code_challenge_method", "plain", "invalid_request"},
		"a token right away":   {"response_type", "token", "unsupported_response_type"},
		"for another resource": {"resource", "https://evil.example/mcp", "invalid_target"},
	} {
		ask := w.ask(random())
		ask.Set(set[0], set[1])
		ask.Set("answer", "yes")
		_, page := b.post("/app", ask)
		if q := sentTo(t, page).Query(); q.Get("error") != set[2] || q.Has("code") || q.Get("iss") != w.srv.URL {
			t.Errorf("%s: %v", name, q)
		}
	}
	if m.asked > before+1 {
		t.Errorf("the document was read %d times", m.asked-before)
	}
	// Another site, and nobody signed in.
	q, _ := http.NewRequest("POST", w.srv.URL+"/app", strings.NewReader(w.ask(random()).Encode()+"&answer=yes"))
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	q.Header.Set("Origin", "https://evil.example")
	if code, _ := b.read(b.Do(q)); code != 403 {
		t.Errorf("another site: %d", code)
	}
	if code, _ := w.browser().post("/app", w.ask(random())); code != 401 {
		t.Errorf("nobody signed in: %d", code)
	}
	if keys, _ := w.acc.Keys(t.Context(), b.account().ID); len(keys) != 0 {
		t.Errorf("made %+v", keys)
	}
}

func TestWhatTheServerSaysAboutItself(t *testing.T) {
	w := newWorld(t)
	resp, err := http.Get(w.srv.URL + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	// What Claude and ChatGPT go by (their pages on authentication, read on 2026-12-25).
	if got["issuer"] != w.srv.URL || got["client_id_metadata_document_supported"] != true || got["authorization_response_iss_parameter_supported"] != true ||
		got["token_endpoint_auth_methods_supported"].([]any)[0] != "none" || got["code_challenge_methods_supported"].([]any)[0] != "S256" {
		t.Errorf("%v", got)
	}
}
