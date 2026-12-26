package service

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// app lets Claude into an account. The pages for that are tested in package web.
func (r *running) app(acc account.Account) (account.Key, string) {
	k, t := r.letIn(acc)
	return k, t.Access
}

func (r *running) letIn(acc account.Account) (account.Key, account.Tokens) {
	r.t.Helper()
	app := account.App{Client: "https://claude.ai/oauth/x", Redirect: "https://claude.ai/back"}
	verifier := strings.Repeat("v", 43)
	sum := sha256.Sum256([]byte(verifier))
	code, err := r.accounts.AddAppCode(r.t.Context(), acc.ID, "Claude", base64.RawURLEncoding.EncodeToString(sum[:]), app)
	if err != nil {
		r.t.Fatal(err)
	}
	k, tokens, err := r.accounts.UseAppCode(r.t.Context(), code, verifier, app)
	if err != nil {
		r.t.Fatal(err)
	}
	return k, tokens
}

// use calls a tool of the connector and returns the status and what the app reads.
func (r *running) use(token, tool string, args map[string]any) (int, string) {
	r.t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	q, _ := http.NewRequest("POST", r.programs+"/mcp", strings.NewReader(string(body)))
	if token != "" {
		q.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Result struct{ Content []struct{ Text string } }
	}
	data, _ := io.ReadAll(resp.Body)
	if json.Unmarshal(data, &out) != nil || len(out.Result.Content) == 0 {
		return resp.StatusCode, string(data)
	}
	return resp.StatusCode, out.Result.Content[0].Text
}

func TestAnAppWorksWithTheNotesOfItsPersonOnly(t *testing.T) {
	r := start(t, t.TempDir(), DefaultLimits)
	ctx := t.Context()
	ann, annKey, _ := r.person("ann")
	ben, benKey, browser := r.person("ben")
	_, annApp := r.app(ann)
	k, benApp := r.app(ben)

	yes := true
	it, err := r.inbox(annKey, "shop").Add(ctx, note("a secret of ann"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.inbox(annKey, "shop").Update(ctx, it.ID, buffer.Change{Waits: &yes, Prepared: &yes}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.inbox(benKey, "blog").Add(ctx, note("of ben")); err != nil {
		t.Fatal(err)
	}

	all := map[string]any{"everything": true}
	_, seen := r.use(annApp, "show_net", all)
	var list struct {
		Waiting []struct{ Note string } `json:"waits_for_the_person"`
	}
	if err := json.Unmarshal([]byte(seen), &list); err != nil || len(list.Waiting) != 1 {
		t.Fatal(seen, err)
	}
	if _, s := r.use(benApp, "show_net", all); strings.Contains(s, "ann") || strings.Contains(s, "shop") || !strings.Contains(s, "of ben") {
		t.Errorf("ben sees %s", s)
	}
	yesTo := map[string]any{"note": list.Waiting[0].Note, "answer": "yes"}
	if _, s := r.use(benApp, "answer_note", yesTo); !strings.Contains(s, "no such note") {
		t.Errorf("ben answers for ann: %s", s)
	}
	if _, s := r.use(benApp, "note_idea", map[string]any{"title": "x", "why": "y", "project": "shop"}); !strings.Contains(s, "no project") {
		t.Errorf("ben notes in ann's project: %s", s)
	}

	// The notes say what came through the app, whatever a computer calls itself.
	if _, s := r.use(annApp, "answer_note", yesTo); !strings.HasPrefix(s, "Saved") {
		t.Fatal(s)
	}
	if got, err := r.inbox(annKey, "shop").Get(ctx, it.ID); err != nil || got.Approved != "ann" || got.AnswerBy != "the app Claude" {
		t.Errorf("%+v, %v", got, err)
	}
	if _, s := r.use(annApp, "note_idea", map[string]any{"title": "x", "why": "y"}); !strings.HasPrefix(s, "Noted in shop") {
		t.Fatal(s)
	}
	items, err := r.inbox(annKey, "shop").List(ctx)
	if err != nil || len(items) != 2 || items[1].By != "the app Claude" || items[1].Actor != "ann" {
		t.Errorf("%+v, %v", items, err)
	}

	// Each door has its own key.
	if _, err := r.inbox(annApp, "shop").List(ctx); classOf(err) != api.CodeUnauthorized {
		t.Errorf("a token of an app opens the address of the command: %v", err)
	}
	for _, token := range []string{annKey, "", "x"} {
		if status, s := r.use(token, "show_net", nil); status != 401 || strings.Contains(s, "ann") {
			t.Errorf("%q opens the connector: %d %s", token, status, s)
		}
	}

	// Taken back, and the account deleted.
	if status, _ := r.press("/keys/"+k.ID+"/remove", browser, ""); status != 200 {
		t.Errorf("the page took the app back with %d", status)
	}
	if status, _ := r.use(benApp, "show_net", nil); status != 401 {
		t.Errorf("an app that was taken back: %d", status)
	}
	_, benApp = r.app(ben)
	if status, _ := r.use(benApp, "show_net", nil); status != 200 {
		t.Fatal(status)
	}
	if status, _ := r.press("/delete", browser, "name=ben"); status != 200 {
		t.Errorf("deleted with %d", status)
	}
	if status, _ := r.use(benApp, "show_net", nil); status != 401 {
		t.Errorf("an app of an account that is gone: %d", status)
	}
}

func TestAnAppIsLedToTheSignIn(t *testing.T) {
	r := start(t, t.TempDir(), DefaultLimits)
	resp, err := http.Post(r.programs+"/mcp", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if h := resp.Header.Get("WWW-Authenticate"); resp.StatusCode != 401 || !strings.Contains(h, `resource_metadata="https://api.example`+metadataPath+`/mcp"`) {
		t.Fatalf("%d %s", resp.StatusCode, h)
	}
	for _, path := range []string{metadataPath, metadataPath + "/mcp"} {
		resp, err := http.Get(r.programs + path)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Resource string
			Servers  []string `json:"authorization_servers"`
		}
		err = json.NewDecoder(resp.Body).Decode(&got)
		resp.Body.Close()
		if err != nil || got.Resource != "https://api.example/mcp" || len(got.Servers) != 1 || got.Servers[0] != "https://app.example" {
			t.Errorf("%s: %+v, %v", path, got, err)
		}
	}
}

// Nobody passes a key off as an app.
func TestTheNameOfAnApp(t *testing.T) {
	for want, k := range map[string]account.Key{
		"the app Claude":              {Kind: account.KindApp, Name: "Claude"},
		"a key called The app Claude": {Kind: account.KindComputer, Name: "The app Claude"},
		"laptop":                      {Kind: account.KindComputer, Name: "laptop"},
	} {
		if got := keyName(k); got != want {
			t.Errorf("%+v: %q", k, got)
		}
	}
}

// Whoever copied a refresh token and uses it later ends the app, for themselves as well.
func TestACopiedRefreshTokenDisconnectsTheApp(t *testing.T) {
	now := &movable{t: time.Now()}
	r := startAt(t, t.TempDir(), DefaultLimits, now)
	ann, _, _ := r.person("ann")
	_, first := r.letIn(ann)
	refresh := func(token string) (int, map[string]any) {
		resp, err := http.PostForm(r.people+"/app/token", url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {"https://claude.ai/oauth/x"}})
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, out
	}
	status, second := refresh(first.Refresh)
	if status != 200 {
		t.Fatal(status, second)
	}
	access := second["access_token"].(string)
	if status, s := r.use(access, "show_net", nil); status != 200 {
		t.Fatal(status, s)
	}
	now.add(3 * time.Minute)
	if status, out := refresh(first.Refresh); status != 400 || out["error"] != "invalid_grant" {
		t.Errorf("the copy: %d %v", status, out)
	}
	if status, _ := r.use(access, "show_net", nil); status != 401 {
		t.Errorf("the app goes on: %d", status)
	}
	if status, out := refresh(second["refresh_token"].(string)); status != 400 {
		t.Errorf("the app comes back: %d %v", status, out)
	}
}

// The tools for a session in a repository keep to the space of the account and within its limits.
func TestASessionKeepsToItsAccount(t *testing.T) {
	limits := DefaultLimits
	limits.Projects = 2
	r := start(t, t.TempDir(), limits)
	ann, annKey, _ := r.person("ann")
	ben, _, _ := r.person("ben")
	_, annApp := r.app(ann)
	_, benApp := r.app(ben)
	in := func(repository string) map[string]any {
		return map[string]any{"title": "a secret of ann", "why": "y", "repository": repository}
	}
	here := map[string]any{"repository": "https://github.com/ann/shop"}
	if _, s := r.use(annApp, "use_here", here); !strings.Contains(s, "is used in this repository") {
		t.Fatal(s)
	}
	_, s := r.use(annApp, "note_idea", in("https://github.com/ann/shop"))
	var note string
	for _, w := range strings.Fields(s) {
		if strings.Contains(w, "/B-") {
			note = strings.TrimSuffix(w, ".")
		}
	}
	if note == "" {
		t.Fatal(s)
	}
	// The same repository is another inbox for somebody else.
	if _, s := r.use(benApp, "show_net", here); !strings.Contains(s, "not used in this repository") {
		t.Error(s)
	}
	for tool, args := range map[string]map[string]any{
		"prepare_note": {"note": note, "kind": "idea", "owner": "ben"},
		"settle_note":  {"note": note, "how": "solved", "where": "commit 1a2b3c4"},
		"answer_note":  {"note": note, "answer": "no"},
	} {
		if _, s := r.use(benApp, tool, args); !strings.Contains(s, "no such note") {
			t.Errorf("%s: %s", tool, s)
		}
	}
	if items, err := r.inbox(annKey, strings.Split(note, "/")[0]).List(t.Context()); err != nil || len(items) != 1 || items[0].By != "the app Claude" || items[0].Waits {
		t.Errorf("%+v, %v", items, err)
	}
	r.use(annApp, "use_here", map[string]any{"repository": "github.com/ann/blog"})
	if _, s := r.use(annApp, "use_here", map[string]any{"repository": "github.com/ann/third"}); !strings.Contains(s, "the most it can have") {
		t.Errorf("over the limit: %s", s)
	}
}
