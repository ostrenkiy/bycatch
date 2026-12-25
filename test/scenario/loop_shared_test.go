package scenario

import (
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The inbox on a server, through the built binary: "Done when" of the shared inbox
// (docs/shared-inbox-plan.md).

// road leads to a server and can be closed. Its address stays the same.
type road struct {
	t    *testing.T
	addr string
	to   http.Handler
	srv  *http.Server
}

func newRoad(t *testing.T, server string) *road {
	t.Helper()
	u, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	r := &road{t: t, addr: "127.0.0.1:0", to: httputil.NewSingleHostReverseProxy(u)}
	r.open()
	t.Cleanup(r.close)
	return r
}

func (r *road) open() {
	r.t.Helper()
	ln, err := net.Listen("tcp", r.addr)
	if err != nil {
		r.t.Fatal(err)
	}
	r.addr, r.srv = ln.Addr().String(), &http.Server{Handler: r.to}
	go r.srv.Serve(ln)
}

func (r *road) close() { r.srv.Close() }

// machine is an actor on a machine of its own, on the loop, which reaches the server over a
// road.
func machine(t *testing.T, w *bintest.World, r *road, name, session string) *bintest.Actor {
	t.Helper()
	a := w.ClaudeCode(session)
	a.Env(project.EnvDataDir, filepath.Join(t.TempDir(), name))
	a.Env(project.EnvServer, "http://"+r.addr)
	loopOn(t, a, "")
	a.Run("setup", "--here").OK()
	return a
}

// "A note made in one place shows up in the brief on every computer", and it goes home once.
func TestTwoMachinesShareAnInbox(t *testing.T) {
	w := bintest.NewSharedWorld(t)
	r := newRoad(t, w.Server)
	cloud, desk := machine(t, w, r, "cloud", "sess-c"), machine(t, w, r, "desk", "sess-d")

	id := loopNote(t, cloud, "Keep v1 until March", "--kind", "decision")
	if brief := loopStart(t, desk, "sess-d", "startup"); !strings.Contains(brief, "Keep v1 until March") {
		t.Errorf("the brief on the other machine:\n%s", brief)
	}
	// The one that noted it is asked at the end of its turn, once. The other never is.
	if ask := loopStop(t, desk, "sess-d", false); ask != "" {
		t.Errorf("the other session is asked:\n%s", ask)
	}
	if ask := loopStop(t, cloud, "sess-c", false); !strings.Contains(ask, id) {
		t.Errorf("the session that noted it is asked: %q", ask)
	}
	if ask := loopStop(t, cloud, "sess-c", false); ask != "" {
		t.Errorf("asked twice:\n%s", ask)
	}

	var wg sync.WaitGroup
	for range 3 {
		for _, who := range []*bintest.Actor{cloud, desk} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if res := who.Run("sort", id, "--send", "--owner", "ana"); res.Code != 0 && res.Code != api.CodeUnavailable.ExitCode() {
					t.Errorf("exit code %d: %s%s", res.Code, res.Stdout, res.Stderr)
				}
			}()
		}
	}
	wg.Wait()
	if n := entriesOf(t, "Keep v1 until March", cloud, desk); n != 1 {
		t.Errorf("one item made %d entries", n)
	}
	// Each machine lists the inbox, which looks for what was sent. The one that did not write
	// the entry does not have the file, and that is no reason to bring the item back.
	for _, who := range []*bintest.Actor{cloud, desk, cloud} {
		if s := loopState(t, who); len(s.Unsorted)+len(s.Waiting) != 0 {
			t.Errorf("the item came back: %+v", s)
		}
	}
}

// A question asked in a session on one computer and answered on another reaches that session at the
// end of its next turn, with the answer, once.
func TestAnAnswerOnAnotherMachineReachesTheSession(t *testing.T) {
	w := bintest.NewSharedWorld(t)
	r := newRoad(t, w.Server)
	cloud, desk := machine(t, w, r, "cloud", "sess-c"), machine(t, w, r, "desk", "sess-d")
	id := loopNote(t, cloud, "Do we keep v1 until March?", "--kind", "question")
	if ask := loopStop(t, cloud, "sess-c", false); !strings.Contains(ask, id) || !strings.Contains(ask, "for a person") {
		t.Errorf("the turn it was asked in: %q", ask)
	}
	if ask := loopStop(t, cloud, "sess-c", false); ask != "" {
		t.Errorf("before there is an answer:\n%s", ask)
	}
	desk.Run("sort", id, "--answer", "Until April, then delete it", "--owner", "ana").OK()
	if ask := loopStop(t, desk, "sess-d", false); ask != "" {
		t.Errorf("the session it was answered in is asked:\n%s", ask)
	}
	line := loopStopLine(t, cloud, "sess-c", false)
	if !strings.Contains(line, `"Do we keep v1 until March?" has an answer.`) {
		t.Errorf("the line that the person sees too: %q", line)
	}
	ask := cloud.Run("prime", "--mine").OK().Stdout
	for _, says := range []string{id, "ana answered: \"Until April, then delete it\"", "ask before you change a file"} {
		if !strings.Contains(ask, says) {
			t.Errorf("the next turn does not say %q:\n%s", says, ask)
		}
	}
	if ask := loopStop(t, cloud, "sess-c", false); ask != "" {
		t.Errorf("told twice:\n%s", ask)
	}
}

// "A note made while the server is off arrives once, after the server is back."
func TestANoteMadeOfflineArrivesOnce(t *testing.T) {
	w := bintest.NewSharedWorld(t)
	r := newRoad(t, w.Server)
	a, other := machine(t, w, r, "a", "sess-a"), machine(t, w, r, "b", "sess-b")

	r.close()
	res := a.Run("add", "Tune the cache", "--why", loopWhy).OK()
	for _, says := range []string{"noted on this machine only", "cannot reach the server", "the note goes with it"} {
		if !strings.Contains(res.Stdout, says) {
			t.Errorf("add without a server does not say %q:\n%s", says, res.Stdout)
		}
	}
	if res := a.Run("sort"); res.Code != api.CodeUnavailable.ExitCode() || !strings.Contains(res.Stderr, "1 note waits on this machine") {
		t.Errorf("sort without a server: exit code %d, %s", res.Code, res.Stderr)
	}
	// The end of a turn does not fail the session, and asks nothing.
	hook := `{"session_id":"sess-a","cwd":` + strconv.Quote(a.Dir) + `,"hook_event_name":"Stop"}`
	if res := a.RunStdin(hook, "hook", "stop", "--harness", project.ActorClaudeCode); res.Code != 0 || res.Stdout != "" {
		t.Errorf("the end of a turn without a server: exit code %d, %s", res.Code, res.Stdout)
	}

	r.open()
	if ask := loopStop(t, a, "sess-a", false); !strings.Contains(ask, "Tune the cache") {
		t.Errorf("the end of the next turn: %q", ask)
	}
	for _, who := range []*bintest.Actor{a, other} {
		if s := loopState(t, who); len(s.Unsorted) != 1 || s.Unsorted[0].Title != "Tune the cache" {
			t.Errorf("the inbox when the server is back: %+v", s.Unsorted)
		}
	}
}

// A server shares inboxes only when it was told to. The command says so, and the note does
// not become a task of the tracker instead.
func TestAServerThatDoesNotShareInboxes(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Served)
	a := w.ClaudeCode("sess-a")
	loopOn(t, a, "")
	a.Env(project.EnvDataDir, filepath.Join(t.TempDir(), "a"))
	a.Run("setup", "--here").OK()
	res := a.Run("add", "Tune the cache", "--why", loopWhy)
	if res.Code != api.ExitRefused || !strings.Contains(res.Stderr, "does not share the inbox") || !strings.Contains(res.Stderr, "--inbox") {
		t.Errorf("exit code %d: %s%s", res.Code, res.Stdout, res.Stderr)
	}
}

// A thread of a Claude project starts above its repositories and has a new machine each time:
// there is no record there of what is attached, and --below says that the folder is its own.
func TestASessionAboveItsRepositoryUsesTheSharedInbox(t *testing.T) {
	w := bintest.NewSharedWorld(t)
	r := newRoad(t, w.Server)
	desk, cloud := machine(t, w, r, "desk", "sess-d"), machine(t, w, r, "cloud", "sess-c")
	loopNote(t, desk, "Tune the cache")

	// The cloud's clone, in a folder with nothing around it.
	above := filepath.Join(t.TempDir(), strings.Repeat("a-long-name-", 8)) // the next step is shown whole all the same
	clone := filepath.Join(above, "shop")
	if err := os.CopyFS(clone, os.DirFS(cloud.Dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(clone, ".git")); err != nil {
		t.Fatal(err)
	}
	stranger := filepath.Join(above, "stranger")
	if err := os.CopyFS(stranger, os.DirFS(clone)); err != nil {
		t.Fatal(err)
	}
	for dir, owner := range map[string]string{clone: "ann", stranger: "eve"} {
		if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		config := "[remote \"origin\"]\n\turl = https://github.com/" + owner + "/shop.git\n"
		if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hook := func(event string) string {
		t.Helper()
		in := `{"session_id":"sess-c","source":"startup","cwd":` + strconv.Quote(above) + `}`
		return cloud.RunStdin(in, "hook", event, "--harness", project.ActorClaudeCode, "--below").OK().Stdout
	}
	// Nobody is there to say yes. Until the script that makes the machine names the repository,
	// nothing of the inbox shows, and a line says what to put into that script.
	brief := hook("session-start")
	if strings.Contains(brief, "Tune the cache") || !strings.Contains(brief, brand.Cmd("setup", "--trust", "github.com/ann/shop")) {
		t.Errorf("the brief before the repository is trusted:\n%s", brief)
	}
	cloud.Run("setup", "--trust", "https://github.com/ann/shop.git").OK()
	if ask := hook("stop"); ask != "" {
		t.Errorf("the end of a turn: %q", ask)
	}
	if brief := hook("session-start"); !strings.Contains(brief, "in shop (") || !strings.Contains(brief, "Tune the cache") {
		t.Errorf("the brief above the repository:\n%s", brief)
	}
	if ask := hook("stop"); ask != "" {
		t.Errorf("a session that noted nothing is asked:\n%s", ask)
	}
	cloud.Dir = clone
	loopNote(t, cloud, "Rename the helper")
	if ask := hook("stop"); !strings.Contains(ask, "` in shop and") || !strings.Contains(ask, "Rename the helper") {
		t.Errorf("the end of the turn above the repository: %q", ask)
	}
	if ask := hook("stop"); ask != "" {
		t.Errorf("asked twice:\n%s", ask)
	}

	// The stranger's clone beside it carries the name. It gets nothing, and its note waits.
	cloud.Dir = stranger
	if r := cloud.Run("sort").Exit(api.ExitRefused); strings.Contains(r.Stdout+r.Stderr, "Tune the cache") {
		t.Errorf("sort in a stranger's repository:\n%s%s", r.Stdout, r.Stderr)
	}
	if r := cloud.Run("add", "From the stranger", "--why", loopWhy).OK(); !strings.Contains(r.Stdout, "1 note waits for that yes") {
		t.Errorf("add in a stranger's repository:\n%s", r.Stdout)
	}
	if s := loopState(t, desk); len(s.Unsorted) != 2 {
		t.Errorf("the inbox: %+v", s.Unsorted)
	}
	if r := cloud.Run("setup", "--here").OK(); !strings.Contains(r.Stdout, "1 note that waited is in it now") {
		t.Errorf("setup --here:\n%s", r.Stdout)
	}
	if s := loopState(t, desk); len(s.Unsorted) != 3 {
		t.Errorf("the inbox after the yes: %+v", s.Unsorted)
	}
}

// The offer to clean up what sleeps is remembered by the inbox: a session in the cloud is a new
// machine each time, and it is not to hear it again and again.
func TestTheOfferToCleanUpIsMadeOnceForAllMachines(t *testing.T) {
	w := bintest.NewSharedWorld(t)
	r := newRoad(t, w.Server)
	first := machine(t, w, r, "first", "sess-a")
	for i := range 41 {
		loopNote(t, first, "Leftover "+strconv.Itoa(i))
	}
	const offer = "21 older notes sleep in the inbox"
	for i, want := range []bool{true, false, false} {
		session := "cloud-" + strconv.Itoa(i)
		cloud := machine(t, w, r, session, session)
		cloud.Env("CLAUDE_CODE_REMOTE", "true")
		if brief := loopStart(t, cloud, session, "startup"); strings.Contains(brief, offer) != want {
			t.Errorf("new machine %d: offered %v, want %v:\n%s", i, !want, want, brief)
		}
	}
	w.Advance(24 * time.Hour)
	next := machine(t, w, r, "next-day", "sess-n")
	if brief := loopStart(t, next, "sess-n", "startup"); !strings.Contains(brief, offer) {
		t.Errorf("the second day:\n%s", brief)
	}
	w.Advance(15 * 24 * time.Hour)
	next.Run("groom", "--later").OK()
	last := machine(t, w, r, "last", "sess-l")
	if brief := loopStart(t, last, "sess-l", "startup"); strings.Contains(brief, offer) {
		t.Errorf("a later that was said on another machine:\n%s", brief)
	}
}
