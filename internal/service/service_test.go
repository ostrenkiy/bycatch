package service

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/account/web"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/buffer/buffertest"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

type movable struct {
	mu sync.Mutex
	t  time.Time
}

func (m *movable) Now() time.Time      { m.mu.Lock(); defer m.mu.Unlock(); return m.t }
func (m *movable) add(d time.Duration) { m.mu.Lock(); defer m.mu.Unlock(); m.t = m.t.Add(d) }

type running struct {
	t                *testing.T
	dir              string
	programs, people string
	accounts         *account.Accounts // a second connection to the same file
	stop             func() error

	mu  sync.Mutex
	log []string
}

func start(t *testing.T, dir string, limits Limits) *running {
	t.Helper()
	return startAt(t, dir, limits, nil)
}

// startAt starts it with a clock that the test can turn; nil is that of the system.
func startAt(t *testing.T, dir string, limits Limits, now clock.Clock) *running {
	t.Helper()
	r := &running{t: t, dir: dir}
	ctx, cancel := context.WithCancel(context.Background())
	ready, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		ended <- Run(ctx, Config{DataDir: dir, ProgramsAddr: "127.0.0.1:0", PeopleAddr: "127.0.0.1:0", Limits: limits, Clock: now,
			ProgramsURL: "https://api.example", PeopleURL: "https://app.example", GitHub: web.GitHub{ClientID: "id", ClientSecret: "s"},
			Ready: func(a, b string) { r.programs, r.people = a, b; close(ready) },
			Log: func(f string, a ...any) {
				r.mu.Lock()
				defer r.mu.Unlock()
				r.log = append(r.log, fmt.Sprintf(f, a...))
			}})
	}()
	select {
	case <-ready:
	case err := <-ended:
		t.Fatal(err)
	}
	var once sync.Once
	var err error
	r.stop = func() error { once.Do(func() { cancel(); err = <-ended }); return err }
	t.Cleanup(func() { r.stop() })
	if r.accounts, err = account.Open(t.Context(), dir, now); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.accounts.Close() })
	return r
}

// person makes an account with a key and a browser.
func (r *running) person(name string) (acc account.Account, key, browser string) {
	r.t.Helper()
	ctx := r.t.Context()
	r.accounts.Invite(ctx, "github", name)
	acc, browser, err := r.accounts.SignIn(ctx, account.Identity{Service: "github", Subject: name, Name: name})
	if err != nil {
		r.t.Fatal(err)
	}
	_, key, err = r.accounts.AddKey(ctx, acc.ID, account.KindComputer, "laptop of "+name)
	if err != nil {
		r.t.Fatal(err)
	}
	return acc, key, browser
}

func (r *running) inbox(key, project string) buffer.Buffer {
	return inbox.New(client.NewHTTP(r.programs, key, project, api.Meta{Actor: "a", Kind: api.KindAgent, Session: "s"}))
}

func note(title string) buffer.Note {
	return buffer.Note{Title: title, Actor: "a", Session: "s", At: time.Unix(1.8e9, 0)}
}

func (r *running) press(path, browser string, form string) (int, []byte) {
	r.t.Helper()
	q, _ := http.NewRequest("POST", r.people+path, strings.NewReader(form))
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	q.AddCookie(&http.Cookie{Name: "__Host-browser", Value: browser})
	resp, err := http.DefaultClient.Do(q)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

func classOf(err error) api.Code {
	if err == nil {
		return ""
	}
	return api.AsError(err).Code
}

// The contract of an inbox holds in a space as it does everywhere. The way over http is tested
// with it in package server.
func TestTheInboxContract(t *testing.T) {
	s := newSpaces(t.TempDir(), DefaultLimits, time.Now)
	defer s.close()
	n := 0
	buffertest.Run(t, func(t *testing.T) func() buffer.Buffer {
		n++
		b, done, err := s.take(fmt.Sprintf("%032x", n))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(done)
		return func() buffer.Buffer { return inbox.New(line{b, "shop"}) }
	})
}

func TestNobodyReachesTheSpaceOfSomebodyElse(t *testing.T) {
	r := start(t, t.TempDir(), Limits{})
	ctx := t.Context()
	anna, annaKey, annaBrowser := r.person("anna")
	ben, benKey, benBrowser := r.person("ben")
	it, err := r.inbox(annaKey, "shop").Add(ctx, note("only for anna"))
	if err != nil {
		t.Fatal(err)
	}
	if it.By != "laptop of anna" {
		t.Errorf("the note says it came with %q", it.By)
	}
	// The same project name is another inbox.
	theirs := r.inbox(benKey, "shop")
	if items, err := theirs.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("ben reads %+v, %v", items, err)
	}
	if _, err := theirs.Get(ctx, it.ID); !errors.Is(err, buffer.ErrNotFound) {
		t.Fatalf("ben gets the note: %v", err)
	}
	// No name of a project leads out of a space.
	for _, name := range []string{anna.Space, anna.Space + "%2Fshop", "..%2F" + anna.Space, ".."} {
		q, _ := http.NewRequest("POST", r.programs+"/v1/"+name+"/inbox_list", strings.NewReader(`{"meta":{"actor":"a","kind":"agent","session":"s"},"args":{}}`))
		q.Header.Set("Authorization", "Bearer "+benKey)
		resp, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if bytes.Contains(body, []byte("only for anna")) {
			t.Fatalf("%s: %s", name, body)
		}
	}
	if _, body := r.press("/export", benBrowser, ""); bytes.Contains(body, []byte("shop")) {
		t.Error("ben's export has a project of anna")
	}
	if code, _ := r.press("/delete", benBrowser, "name=anna"); code != 400 {
		t.Errorf("ben deletes anna: %d", code)
	}
	if code, _ := r.press("/delete", benBrowser, "name=ben"); code != 200 {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(r.dir, ben.Space)); !os.IsNotExist(err) {
		t.Errorf("a folder of ben is left: %v", err)
	}
	if items, err := r.inbox(annaKey, "shop").List(ctx); err != nil || len(items) != 1 {
		t.Errorf("anna lost something: %v, %v", items, err)
	}

	// A cookie opens no inbox, and no page is at the programs' address.
	q, _ := http.NewRequest("POST", r.programs+"/v1/shop/inbox_list", strings.NewReader("{}"))
	q.AddCookie(&http.Cookie{Name: "__Host-browser", Value: annaBrowser})
	if resp, _ := http.DefaultClient.Do(q); resp.StatusCode != 401 {
		t.Errorf("a cookie at the programs' address: %d", resp.StatusCode)
	}
	if _, err := r.inbox(annaBrowser, "shop").List(ctx); classOf(err) != api.CodeUnauthorized {
		t.Errorf("a browser's secret as a key: %v", err)
	}
	for _, at := range []string{r.programs + "/", r.programs + "/keys", r.people + "/v1/shop/inbox_list"} {
		if resp, _ := http.Get(at); resp.StatusCode != 404 {
			t.Errorf("%s: %d", at, resp.StatusCode)
		}
	}
	for _, at := range []string{r.programs, r.people} {
		if resp, _ := http.Get(at + "/healthz"); resp.StatusCode != 200 {
			t.Errorf("%s/healthz: %d", at, resp.StatusCode)
		}
	}
}

func TestAKeyTakenBackStopsAndAsksForACopy(t *testing.T) {
	r := start(t, t.TempDir(), Limits{})
	acc, key, browser := r.person("anna")
	b := r.inbox(key, "shop")
	if _, err := b.Add(t.Context(), note("x")); err != nil {
		t.Fatal(err)
	}
	// The scripts of the hosted machine wait for this very name.
	for _, script := range []string{"copy.sh", "setup.sh"} {
		text, err := os.ReadFile(filepath.Join("..", "..", "deploy", "hosted", script))
		if err != nil || !strings.Contains(string(text), "/"+CopyAskedFile+"\n") && !strings.Contains(string(text), "/"+CopyAskedFile+"\"") {
			t.Errorf("deploy/hosted/%s does not look for %s (%v)", script, CopyAskedFile, err)
		}
	}
	asked := filepath.Join(r.dir, CopyAskedFile)
	if _, err := os.Stat(asked); err == nil {
		t.Fatal("a copy is asked for without a reason")
	}
	keys, _ := r.accounts.Keys(t.Context(), acc.ID)
	r.press("/keys/"+keys[0].ID+"/remove", browser, "")
	if _, err := b.List(t.Context()); classOf(err) != api.CodeUnauthorized {
		t.Errorf("the key still works: %v", err)
	}
	if _, err := os.Stat(asked); err != nil {
		t.Error(err)
	}
	if log := strings.Join(r.log, "\n"); !strings.Contains(log, web.DidRemoveKey) || strings.Contains(log, "anna") || strings.Contains(log, key) {
		t.Error(log)
	}
}

func TestThereIsNoTracker(t *testing.T) {
	r := start(t, t.TempDir(), Limits{})
	_, key, _ := r.person("anna")
	line := client.NewHTTP(r.programs, key, "shop", api.Meta{Actor: "a", Kind: api.KindAgent, Session: "s"})
	for op, want := range map[string]api.Code{"add": api.CodeRefused, "ready": api.CodeRefused, "export": api.CodeRefused, "prime": "", "session_end": ""} {
		if err := line.Call(t.Context(), op, struct{}{}, &struct{}{}); classOf(err) != want {
			t.Errorf("%s: %v", op, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(r.dir, "*", "*")); len(left) != 0 {
		t.Errorf("made %v", left)
	}
}

func TestLimitsOfASpace(t *testing.T) {
	r := start(t, t.TempDir(), Limits{Projects: 2, Open: 3, Bytes: 1 << 20})
	ctx := t.Context()
	_, key, _ := r.person("anna")
	_, other, _ := r.person("ben")
	b := r.inbox(key, "one")
	for range 3 {
		if _, err := b.Add(ctx, note("x")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Add(ctx, note("x")); classOf(err) != api.CodeRefused {
		t.Errorf("one note too many: %v", err)
	}
	if _, err := b.Sort(ctx, 1, buffer.Sorting{Outcome: buffer.Dropped, At: time.Now()}); err != nil {
		t.Errorf("sorting has to work at the limit: %v", err)
	}
	if _, err := b.Add(ctx, note("x")); err != nil {
		t.Errorf("after making room: %v", err)
	}
	if _, err := b.Put(ctx, []buffer.Whole{{Item: buffer.Item{Ref: "B-9", Key: "k", Title: "x", Actor: "a", Session: "s", NotedAt: time.Unix(1.8e9, 0)}}}); classOf(err) != api.CodeRefused {
		t.Errorf("a note that is moved: %v", err)
	}
	// Many at once count one by one, also where the project is new. What was sorted takes no room, and
	// what is there already comes in once.
	moved := func(from, to int, sorted bool) (all []buffer.Whole) {
		for i := from; i < to; i++ {
			it := buffer.Item{Ref: buffer.Ref(int64(100 + i)), Key: fmt.Sprint("m", i), Title: "x", Actor: "a", Session: "s", NotedAt: time.Unix(1.8e9, 0)}
			if sorted {
				it.Title, it.Outcome, it.SortedAt = "", buffer.Done, it.NotedAt
			}
			all = append(all, buffer.Whole{Item: it})
		}
		return all
	}
	two := r.inbox(key, "two")
	if _, err := two.Put(ctx, moved(0, 4, false)); classOf(err) != api.CodeRefused {
		t.Errorf("too many at once for a new project: %v", err)
	}
	if n, err := two.Put(ctx, append(moved(0, 3, false), moved(10, 20, true)...)); err != nil || n != 13 {
		t.Errorf("as many as fit: %d, %v", n, err)
	}
	if n, err := two.Put(ctx, moved(0, 3, false)); err != nil || n != 0 {
		t.Errorf("the same again at the limit: %d, %v", n, err)
	}
	if _, err := r.inbox(key, "three").Add(ctx, note("x")); classOf(err) != api.CodeRefused {
		t.Errorf("one project too many: %v", err)
	}
	if _, err := r.inbox(other, "three").Add(ctx, note("x")); err != nil {
		t.Errorf("the limit of one holds up another: %v", err)
	}
}

func TestAFullSpace(t *testing.T) {
	c := &movable{t: time.Now()}
	s := newSpaces(t.TempDir(), Limits{Projects: 9, Open: 999, Bytes: 100 << 10}, c.Now)
	defer s.close()
	b, done, err := s.take(strings.Repeat("a", 32))
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	add := func() error {
		args, _ := json.Marshal(map[string]any{"note": buffer.Note{Title: "x", Why: strings.Repeat("y", 1500), Actor: "a", Session: "s", At: c.Now()}})
		_, err := b.Dispatch(t.Context(), "shop", "inbox_add", api.Meta{}, args)
		return err
	}
	for range 200 {
		c.add(measureEvery)
		if err = add(); err != nil {
			break
		}
	}
	if classOf(err) != api.CodeRefused || !strings.Contains(err.Error(), "full") {
		t.Fatalf("never full: %v", err)
	}
	if _, err := b.Dispatch(t.Context(), "shop", "inbox_list", api.Meta{}, []byte("{}")); err != nil {
		t.Errorf("reading a full space: %v", err)
	}
}

func TestUnusedSpacesAreClosed(t *testing.T) {
	c := &movable{t: time.Now()}
	s := newSpaces(t.TempDir(), DefaultLimits, c.Now)
	defer s.close()
	id, busy := strings.Repeat("a", 32), strings.Repeat("b", 32)
	b, done, _ := s.take(id)
	b.inbox("shop").Add(t.Context(), note("x"))
	done()
	done() // a second call counts once
	_, still, _ := s.take(busy)
	c.add(closeAfter)
	if err := s.closeUnused(); err != nil || s.open[id] != nil || s.open[busy] == nil {
		t.Fatalf("%v, open: %v", err, s.open)
	}
	still()
	b, done, _ = s.take(id)
	defer done()
	if items, err := b.inbox("shop").List(t.Context()); err != nil || len(items) != 1 {
		t.Fatalf("after opening again: %v, %v", items, err)
	}
}

// Whoever began before a deletion is waited for, and nobody comes after.
func TestDeleteWaitsForWhatIsRunning(t *testing.T) {
	s := newSpaces(t.TempDir(), DefaultLimits, time.Now)
	defer s.close()
	id := strings.Repeat("a", 32)
	b, done, _ := s.take(id)
	b.inbox("shop").Add(t.Context(), note("x"))
	ended := make(chan error, 1)
	go func() { ended <- s.Delete(t.Context(), id) }()
	for {
		if _, d, err := s.take(id); err != nil {
			break
		} else {
			d()
		}
	}
	if _, err := b.inbox("shop").Add(t.Context(), note("still allowed")); err != nil {
		t.Errorf("a request that began before was cut off: %v", err)
	}
	select {
	case err := <-ended:
		t.Fatalf("deleted while a request runs: %v", err)
	default:
	}
	done()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.dir, id)); !os.IsNotExist(err) {
		t.Error("the folder is left")
	}
	if err := s.Delete(t.Context(), id); err != nil {
		t.Errorf("a second time: %v", err)
	}
}

func TestTheExportOpensElsewhere(t *testing.T) {
	r := start(t, t.TempDir(), Limits{})
	_, key, browser := r.person("anna")
	for i := range 5 {
		if _, err := r.inbox(key, "shop").Add(t.Context(), note(fmt.Sprint("note ", i))); err != nil {
			t.Fatal(err)
		}
	}
	code, body := r.press("/export", browser, "")
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if code != 200 || err != nil {
		t.Fatal(code, err)
	}
	to := t.TempDir()
	if err := os.CopyFS(to, z); err != nil {
		t.Fatal(err)
	}
	hub := inbox.NewHub(filepath.Join(to, "projects"))
	defer hub.Close()
	items, err := inbox.New(line{hub, "shop"}).List(t.Context())
	if err != nil || len(items) != 5 || items[4].Title != "note 4" {
		t.Fatalf("%+v, %v", items, err)
	}
}

func TestADeletionThatWasCutOffIsEnded(t *testing.T) {
	dir := t.TempDir()
	r := start(t, dir, Limits{})
	acc, key, _ := r.person("anna")
	r.inbox(key, "shop").Add(t.Context(), note("x"))
	r.stop()
	r.accounts.Delete(t.Context(), acc.ID, func(context.Context, string) error { return errors.New("the power is gone") })
	if _, err := os.Stat(filepath.Join(dir, acc.Space)); err != nil {
		t.Fatal(err)
	}
	r = start(t, dir, Limits{})
	if _, err := os.Stat(filepath.Join(dir, acc.Space)); !os.IsNotExist(err) {
		t.Errorf("the notes are left: %v", err)
	}
	if ids, _ := r.accounts.Unfinished(t.Context()); len(ids) != 0 {
		t.Error(ids)
	}
}

func TestTry(t *testing.T) {
	dir := t.TempDir()
	if _, err := Try(t.Context(), dir); classOf(err) != api.CodeNotFound {
		t.Errorf("an empty directory: %v", err)
	}
	r := start(t, dir, Limits{})
	acc, key, _ := r.person("anna")
	r.person("ben")
	r.inbox(key, "shop").Add(t.Context(), note("x"))
	r.inbox(key, "blog").Add(t.Context(), note("x"))
	r.stop()
	if got, err := Try(t.Context(), dir); err != nil || got != (Tried{Accounts: 2, Spaces: 1, Projects: 2, Notes: 2}) {
		t.Errorf("%+v, %v", got, err)
	}
	file := buffer.Path(filepath.Join(dir, acc.Space, "blog"))
	os.Remove(file + "-wal")
	os.WriteFile(file, []byte("broken, and long enough to be no empty file"), 0o600)
	if _, err := Try(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "blog") {
		t.Errorf("a broken inbox: %v", err)
	}
}

func TestLoad(t *testing.T) {
	file := filepath.Join(t.TempDir(), "service.toml")
	whole := "people = \"https://app.example\"\nprograms = \"https://api.example/\"\ngithub_id = \"id\"\ngithub_secret = \"hidden\"\n"
	for text, says := range map[string]string{
		whole: "",
		whole + "people_addr = \"127.0.0.1:1\"\n":    "",
		whole + "tokens = \"hidden\"\n":              "tokens",
		whole + "hidden\n":                           "line 5",
		strings.Replace(whole, "hidden", "", 1):      "github_secret is missing",
		strings.Replace(whole, "\"hidden\"", "7", 1): "not a text",
	} {
		os.WriteFile(file, []byte(text), 0o600)
		cfg, err := Load(file)
		if says == "" {
			if err != nil || cfg.GitHub.ClientSecret != "hidden" || cfg.ProgramsURL != "https://api.example" || cfg.PeopleURL != "https://app.example" {
				t.Errorf("%q: %+v, %v", text, cfg, err)
			}
			continue
		}
		if classOf(err) != api.CodeUsage || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%q: %v, want it to say %q", text, err, says)
		}
	}
}
