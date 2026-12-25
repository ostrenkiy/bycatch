//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/account"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/inbox"
)

// These run deploy/server-update.sh as it ships, against real servers, with archives and a
// formula made by release. Only systemctl is a stand-in, because a test cannot count on systemd.

const updateKey = "a-key-for-this-test-only"

// systemctl of the stand-in: one service, whose process id is in a file.
const fakeSystemctl = `#!/bin/sh
here=$(dirname "$0")
pid=$(cat "$here/pid" 2>/dev/null)
alive() { [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; }
case $1 in
start)
	alive && exit 0
	. "$here/serve.conf"
	setsid "$program" serve ${serve:---inbox --addr "$addr" --token-file "$here/keys"} --data "$data" >>"$here/serve.log" 2>&1 </dev/null &
	echo $! >"$here/pid" ;;
stop)
	alive || exit 0
	kill "$pid"
	while alive; do sleep 0.05; done ;;
is-active) alive ;;
show) if alive; then echo "$pid"; else echo 0; fi ;;
esac
`

// builds are the two programs the tests update between: the tree as it is, and one whose
// inbox has a format that the first cannot open.
var builds struct {
	once        sync.Once
	dir         string
	today, next string
	err         error
}

func TestMain(m *testing.M) {
	code := m.Run()
	os.RemoveAll(builds.dir)
	os.Exit(code)
}

func programs(t *testing.T) (today, next string) {
	t.Helper()
	builds.once.Do(func() {
		if builds.dir, builds.err = os.MkdirTemp("", "bycatch-update-test-"); builds.err != nil {
			return
		}
		builds.today, builds.next = filepath.Join(builds.dir, "today"), filepath.Join(builds.dir, "next")
		file, err := filepath.Abs("../internal/buffer/file.go")
		if err != nil {
			builds.err = err
			return
		}
		source, err := os.ReadFile(file)
		if err != nil {
			builds.err = err
			return
		}
		const list = "var upgrades = []string{"
		at := bytes.Index(source, []byte(list))
		end := at + bytes.Index(source[max(at, 0):], []byte("\n}"))
		if at < 0 || end <= at {
			builds.err = fmt.Errorf("%s has no %q", file, list)
			return
		}
		changed := string(source[:end]) + "\n\t\"CREATE TABLE from_the_future (x); UPDATE format SET readable_from = 1000;\"," + string(source[end:])
		changedFile, overlay := filepath.Join(builds.dir, "file.go"), filepath.Join(builds.dir, "overlay.json")
		names, _ := json.Marshal(map[string]any{"Replace": map[string]string{file: changedFile}})
		if err := os.WriteFile(changedFile, []byte(changed), 0o600); err != nil {
			builds.err = err
			return
		}
		if err := os.WriteFile(overlay, names, 0o600); err != nil {
			builds.err = err
			return
		}
		for out, flags := range map[string][]string{builds.today: nil, builds.next: {"-overlay", overlay}} {
			args := append([]string{"build", "-o", out}, flags...)
			cmd := exec.Command("go", append(args, "./cmd/bycatch")...)
			cmd.Dir = ".."
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOPROXY=off")
			if text, err := cmd.CombinedOutput(); err != nil {
				builds.err = fmt.Errorf("%w\n%s", err, text)
				return
			}
		}
	})
	if builds.err != nil {
		t.Fatal(builds.err)
	}
	return builds.today, builds.next
}

// named is a program that says it is a version, and otherwise does what body says.
func named(version, body string) string {
	return "#!/bin/sh\nif [ \"$1\" = version ]; then echo \"bycatch " + version + " (schema 1)\"; exit; fi\n" + body + "\n"
}

// real is a version that is program in all else.
func real(version, program string) string { return named(version, "exec "+program+` "$@"`) }

type machine struct {
	t                          *testing.T
	dir, data, program, script string
	url                        string
}

// newMachine is a server that runs v1.0.0 and holds one note.
func newMachine(t *testing.T) *machine {
	t.Helper()
	t.Parallel()
	for _, need := range []string{"curl", "setpriv", "flock", "setsid", "sqlite3"} {
		if _, err := exec.LookPath(need); err != nil {
			t.Skipf("%s is not on this computer", need)
		}
	}
	today, _ := programs(t)
	dir := t.TempDir()
	m := &machine{t: t, dir: dir, data: filepath.Join(dir, "data"), program: filepath.Join(dir, "bin", "bycatch")}
	// The script and the program on trial run as the same user here.
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	m.url = "http://" + addr
	script, err := os.ReadFile("../deploy/server-update.sh")
	if err != nil {
		t.Fatal(err)
	}
	m.script = filepath.Join(dir, "bin", "bycatch-update")
	m.write("bin/bycatch-update", string(script))
	m.write("bin/systemctl", fakeSystemctl)
	m.write("bin/keys", "laptop: "+updateKey+"\n")
	m.write("bin/serve.conf", "program="+m.program+"\naddr="+addr+"\ndata="+m.data+"\n")
	m.write("bin/bycatch", real("v1.0.0", today))
	m.write("update.conf", strings.Join([]string{
		"user=" + me.Username, "program=" + m.program, "data=" + m.data, "url=" + m.url,
		"state=" + filepath.Join(dir, "state"), "settle=1", "patience=5", "report_to=site",
		"self=" + m.script, "protocols='=file'", "published=file://" + filepath.Join(dir, "bycatch.rb"), "",
	}, "\n"))
	if err := os.Mkdir(m.data, 0o700); err != nil {
		t.Fatal(err)
	}
	m.systemctl("start")
	t.Cleanup(func() { m.systemctl("stop") })
	m.add("Before the update")
	return m
}

func (m *machine) write(name, text string) {
	m.t.Helper()
	path := filepath.Join(m.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		m.t.Fatal(err)
	}
	// Another test that starts a program right now would hand it this open file, and Linux
	// starts no file that somebody can still write: "text file busy". So nobody starts one
	// meanwhile (https://go.dev/issue/22315).
	syscall.ForkLock.RLock()
	err := os.WriteFile(path, []byte(text), 0o755)
	syscall.ForkLock.RUnlock()
	if err != nil {
		m.t.Fatal(err)
	}
}

func (m *machine) command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(m.dir, "bin")+":"+os.Getenv("PATH"),
		"BYCATCH_UPDATE_CONF="+filepath.Join(m.dir, "update.conf"))
	return cmd
}

func (m *machine) systemctl(verb string) {
	m.t.Helper()
	if out, err := m.command(filepath.Join(m.dir, "bin", "systemctl"), verb, "bycatch").CombinedOutput(); err != nil {
		m.t.Fatalf("systemctl %s: %v\n%s", verb, err, out)
	}
}

// publish makes the archives and the formula of a version whose program is the one given.
func (m *machine) publish(version, program string) {
	m.t.Helper()
	out := filepath.Join(m.dir, "dl", version)
	build := func(_, version, goos, goarch, to string) error {
		data := fakeProgram(version, goos, goarch)
		if goos == runtime.GOOS && goarch == runtime.GOARCH {
			data = []byte(program)
		}
		return os.WriteFile(to, data, 0o600)
	}
	if err := release("..", version, out, "file://"+out, build); err != nil {
		m.t.Fatal(err)
	}
	formula, err := os.ReadFile(filepath.Join(out, "bycatch.rb"))
	if err != nil {
		m.t.Fatal(err)
	}
	m.write("bycatch.rb", string(formula))
}

// update runs the script and returns what it said.
func (m *machine) update(ok bool, args ...string) string {
	m.t.Helper()
	out, err := m.command("sh", append([]string{m.script}, args...)...).CombinedOutput()
	if (err == nil) != ok {
		m.t.Fatalf("the update ended with %v, want success: %v\n%s", err, ok, out)
	}
	if left := m.trials(); len(left) != 0 {
		m.t.Errorf("servers on trial still run after the update: %q", left)
	}
	return string(out)
}

// trials are the programs that run on a copy the script made. Nothing ends them for a person
// who starts the script by hand; in a unit, systemd does.
func (m *machine) trials() []string {
	var found []string
	files, _ := filepath.Glob("/proc/[0-9]*/cmdline")
	for _, f := range files {
		line, _ := os.ReadFile(f)
		if bytes.Contains(line, []byte(filepath.Join(m.dir, "state", "work."))) {
			found = append(found, strings.ReplaceAll(string(line), "\x00", " "))
		}
	}
	return found
}

func (m *machine) inbox() buffer.Buffer {
	for range 200 {
		if resp, err := http.Get(m.url + "/healthz"); err == nil {
			resp.Body.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return inbox.New(client.NewHTTP(m.url, updateKey, "site", api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s"}))
}

func (m *machine) add(title string) {
	m.t.Helper()
	b := m.inbox()
	defer b.Close()
	if _, err := b.Add(context.Background(), buffer.Note{Title: title, Why: "a reason", Actor: "ana", Session: "s", At: time.Now()}); err != nil {
		m.t.Fatalf("adding %q: %v", title, err)
	}
}

// holds checks the titles in the inbox, in their order.
func (m *machine) holds(want ...string) {
	m.t.Helper()
	b := m.inbox()
	defer b.Close()
	items, err := b.List(context.Background())
	if err != nil {
		m.t.Fatalf("the inbox cannot be read: %v", err)
	}
	var got []string
	for _, it := range items {
		got = append(got, it.Title)
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		m.t.Errorf("the inbox holds %q, want %q", got, want)
	}
}

func (m *machine) runs(want string) {
	m.t.Helper()
	out, err := exec.Command(m.program, "version").Output()
	if err != nil || !strings.HasPrefix(string(out), "bycatch "+want+" ") {
		m.t.Errorf("the program is %q (%v), want %s", out, err, want)
	}
}

func (m *machine) glob(pattern string) []string {
	found, _ := filepath.Glob(filepath.Join(m.dir, "state", pattern))
	return found
}

func says(t *testing.T, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Errorf("it does not say %q:\n%s", want, out)
	}
}

func TestAServerUpdatesItself(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	m.publish("v1.1.0", real("v1.1.0", next)) // and changes the format of the inbox
	says(t, m.update(true), "updated from v1.0.0 to v1.1.0")
	m.runs("v1.1.0")
	m.holds("Before the update")
	m.add("After the update")
	m.holds("Before the update", "After the update")
	if got := m.glob("copies/*/data/site/buffer.db"); len(got) != 1 {
		t.Errorf("copies: %q, want one", got)
	}
	if got := m.glob("work.*"); len(got) != 0 {
		t.Errorf("left behind: %q", got)
	}
	says(t, m.update(true), "v1.1.0 is the newest")

	// Never back to an older one, and only the newest copies stay.
	m.publish("v1.0.5", named("v1.0.5", "exit 1"))
	says(t, m.update(true), "newer than the published v1.0.5")
	for _, v := range []string{"v1.2.0", "v1.3.0", "v1.10.0"} {
		m.publish(v, real(v, next))
		m.update(true)
		m.runs(v)
	}
	if got := m.glob("copies/*"); len(got) != 3 {
		t.Errorf("%d copies are kept, want 3: %q", len(got), got)
	}
	m.holds("Before the update", "After the update")
}

// Where many people depend on a server, whoever can publish must not reach it with that alone.
func TestAPublishedVersionWaitsForAnApproval(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	conf := must(os.ReadFile(filepath.Join(m.dir, "update.conf")))
	m.write("update.conf", string(conf)+"approve=yes\n")
	m.publish("v1.1.0", real("v1.1.0", next))
	sum := m.checksum()

	out := m.update(true)
	says(t, out, "v1.1.0 is published and waits")
	says(t, out, "--to v1.1.0 "+sum)
	m.runs("v1.0.0")
	if got := m.glob("copies/*"); len(got) != 0 {
		t.Errorf("something was done before the approval: %q", got)
	}

	// Neither another version nor another download goes in with it.
	says(t, m.update(false, "--to", "v1.2.0", sum), "not the published one")
	says(t, m.update(false, "--to", "v1.1.0", strings.Repeat("0", 64)), "not the published one")
	for _, bad := range [][]string{{"--to"}, {"--to", "v1.1.0"}, {"--to", "1.1.0", sum}, {"--to", "v1.1.0", "$(id)"}, {"--to", "v1.1.0", sum, "more"}} {
		m.update(false, bad...)
	}
	m.runs("v1.0.0")

	m.update(true, "--to", "v1.1.0", sum)
	m.runs("v1.1.0")
	m.holds("Before the update")

	// It was for that one. The next one waits again, also when its download is changed later.
	m.publish("v1.2.0", real("v1.2.0", next))
	says(t, m.update(true), "v1.2.0 is published and waits")
	seen := m.checksum()
	m.publish("v1.2.0", real("v1.2.0", next)+"# changed after somebody looked at it\n")
	says(t, m.update(false, "--to", "v1.2.0", seen), "not the published one")
	m.runs("v1.1.0")
}

// checksum is the published one of the download for this machine.
func (m *machine) checksum() string {
	m.t.Helper()
	formula := string(must(os.ReadFile(filepath.Join(m.dir, "bycatch.rb"))))
	_, rest, ok := strings.Cut(formula, "-linux-"+runtime.GOARCH+".tar.gz\"")
	_, rest, ok2 := strings.Cut(rest, "sha256 \"")
	sum, _, ok3 := strings.Cut(rest, "\"")
	if !ok || !ok2 || !ok3 {
		m.t.Fatalf("no checksum in the formula:\n%s", formula)
	}
	return sum
}

func TestAVersionThatFailsOnTheCopyChangesNothing(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	m.publish("v1.1.0", named("v1.1.0", "echo it is broken >&2; exit 1"))
	says(t, m.update(false), "it is broken")
	m.runs("v1.0.0")
	const note = "The Bycatch server did not take the update to v1.1.0"
	m.holds("Before the update", note)
	// It is not tried every hour, and not reported every hour.
	says(t, m.update(true), "failed here before")
	m.holds("Before the update", note)
	m.update(false, "--again") // whoever says that sees it, so there is no second note
	m.holds("Before the update", note)

	m.publish("v1.1.1", real("v1.1.1", next))
	m.update(true)
	m.runs("v1.1.1")
	m.holds("Before the update", note)

	// A later failure is reported as well.
	m.publish("v1.1.2", named("v1.1.2", "echo it is broken >&2; exit 1"))
	m.update(false)
	m.holds("Before the update", note, "The Bycatch server did not take the update to v1.1.2")
}

// failsLater is a version that passes on the copy and stops as the service once the file is there.
func (m *machine) failsLater(version, program string) string {
	return named(version, `case "$*" in *"--addr 127.0.0.1:0 "*|*" --try "*) exec `+program+` "$@" ;; esac
`+program+` "$@" &
trap 'kill $!; exit' TERM
while [ ! -f `+filepath.Join(m.dir, "stop")+` ]; do sleep 0.05; done
kill $!`)
}

// updateAndAdd updates to a version that fails later, with a note made while it is up.
func (m *machine) updateAndAdd(title string) string {
	m.t.Helper()
	m.write("update.conf", string(must(os.ReadFile(filepath.Join(m.dir, "update.conf"))))+"settle=4\n")
	done := make(chan string)
	go func() {
		out, _ := m.command("sh", m.script).CombinedOutput()
		done <- string(out)
	}()
	m.waitForPhase("switching")
	m.add(title)
	m.write("stop", "")
	return <-done
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func (m *machine) waitForPhase(want string) {
	m.t.Helper()
	for range 3000 {
		if data, _ := os.ReadFile(filepath.Join(m.dir, "state", "phase")); strings.HasPrefix(string(data), want+" ") {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.t.Fatalf("the update did not get to %q", want)
}

func TestANoteBetweenTheUpdateAndGoingBackStays(t *testing.T) {
	m := newMachine(t)
	today, _ := programs(t)
	m.publish("v1.1.0", m.failsLater("v1.1.0", today))
	out := m.updateAndAdd("In between")
	m.runs("v1.0.0")
	m.holds("Before the update", "In between", "The Bycatch server took back the update to v1.1.0")
	if strings.Contains(out, "set-aside") {
		t.Errorf("something was set aside although v1.0.0 can read it:\n%s", out)
	}
}

func TestANoteInAFormatTheOldVersionCannotReadIsSetAsideAndReported(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	m.publish("v1.1.0", m.failsLater("v1.1.0", next))
	out := m.updateAndAdd("In between")
	says(t, out, "Look for notes that came in after the copy")
	m.runs("v1.0.0")
	m.holds("Before the update", "The Bycatch server took back the update to v1.1.0")
	var kept []byte
	for _, f := range m.glob("copies/*.set-aside/site/buffer.db*") {
		kept = append(kept, must(os.ReadFile(f))...)
	}
	if !bytes.Contains(kept, []byte("In between")) {
		t.Error("the note is gone from what was set aside")
	}
}

// The folder of the inbox belongs to the user of the server, and this script is root. What a
// server that somebody took over left there must not lead it to another place.
// A server where people sign in has no key that opens everything, and its accounts and spaces go
// back together.
func TestAServerWithAccountsIsTriedAndGoesBackAsAWhole(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	m.systemctl("stop")
	if err := os.RemoveAll(m.data); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(m.data, 0o700); err != nil {
		t.Fatal(err)
	}
	m.write("service.toml", "people = \"https://app.example\"\nprograms = \"https://api.example\"\ngithub_id = \"i\"\ngithub_secret = \"s\"\npeople_addr = \"127.0.0.1:0\"\n")
	conf := string(must(os.ReadFile(filepath.Join(m.dir, "bin", "serve.conf"))))
	m.write("bin/serve.conf", conf+"serve=\"--addr $addr --accounts "+filepath.Join(m.dir, "service.toml")+"\"\n")

	// ana has an account, and a key for a computer.
	ctx := context.Background()
	sign := func(name string) string {
		t.Helper()
		a := must(account.Open(ctx, m.data, nil))
		defer a.Close()
		if err := a.Invite(ctx, "github", name); err != nil {
			t.Fatal(err)
		}
		acc, _, err := a.SignIn(ctx, account.Identity{Service: "github", Subject: name, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		_, key, err := a.AddKey(ctx, acc.ID, account.KindCloud, "laptop")
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	key := sign("ana")
	taken, carl := sign("dora"), sign("carl")
	m.systemctl("start")
	m.inbox().Close() // waits until it answers
	titles := func() string {
		t.Helper()
		b := inbox.New(client.NewHTTP(m.url, key, "site", api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s"}))
		defer b.Close()
		var all []string
		for _, it := range must(b.List(ctx)) {
			all = append(all, it.Title)
		}
		return strings.Join(all, "|")
	}
	note := func(title string) {
		t.Helper()
		b := inbox.New(client.NewHTTP(m.url, key, "site", api.Meta{Actor: "ana", Kind: api.KindPerson, Session: "s"}))
		defer b.Close()
		must(b.Add(ctx, buffer.Note{Title: title, Why: "a reason", Actor: "ana", Session: "s", At: time.Now()}))
	}
	note("One")

	// One that cannot open the accounts changes nothing.
	m.publish("v1.1.0", named("v1.1.0", "echo it cannot >&2; exit 1"))
	says(t, m.update(false), "it cannot")
	m.runs("v1.0.0")

	// One that changes the format and dies later: everything goes back together, somebody who
	// signed in meanwhile is set aside, and what stands in the folder is only what was there.
	m.publish("v1.2.0", m.failsLater("v1.2.0", next))
	m.write("update.conf", string(must(os.ReadFile(filepath.Join(m.dir, "update.conf"))))+"settle=4\n")
	done := make(chan string)
	go func() {
		out, _ := m.command("sh", m.script).CombinedOutput()
		done <- string(out)
	}()
	m.waitForPhase("switching")
	m.inbox().Close()
	note("In between")
	sign("bob")
	func() { // dora takes a key back, and carl deletes his account
		a := must(account.Open(ctx, m.data, nil))
		defer a.Close()
		k := must(a.Key(ctx, taken))
		if err := a.RemoveKey(ctx, k.Account, k.ID); err != nil {
			t.Fatal(err)
		}
		if err := a.Delete(ctx, must(a.Key(ctx, carl)).Account, func(context.Context, string) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}()
	m.write("stop", "")
	says(t, <-done, "took back the update to v1.2.0")
	m.runs("v1.0.0")
	m.inbox().Close()
	if got := titles(); got != "One" {
		t.Errorf("ana's inbox holds %q, want One", got)
	}
	func() {
		a := must(account.Open(ctx, m.data, nil))
		defer a.Close()
		for who, k := range map[string]string{"dora's key, which was taken back,": taken, "carl's key, whose account was deleted,": carl} {
			if _, err := a.Key(ctx, k); err == nil {
				t.Errorf("%s works again", who)
			}
		}
		if ids := must(a.Try(ctx)); len(ids) != 2 { // ana and dora
			t.Errorf("%d accounts are there, want 2", len(ids))
		}
	}()
	if _, err := os.Stat(filepath.Join(m.data, ".copy-asked")); err != nil {
		t.Errorf("no copy was asked for: %v", err)
	}
	if got := m.glob("copies/*.set-aside/accounts.db"); len(got) != 1 {
		t.Errorf("the accounts of the newer version were not set aside: %q", got)
	}
	spaces, _ := filepath.Glob(filepath.Join(m.data, "*", "site", "buffer.db"))
	if stray, _ := filepath.Glob(filepath.Join(m.data, "site")); len(spaces) != 1 || len(stray) != 0 {
		t.Errorf("spaces %q, and a folder that is none %q", spaces, stray)
	}

	// The power fails while the accounts are out, and the service starts with an empty folder. And: nobody can
	// read what there was. Neither may cost anybody the account or the notes.
	copied := m.glob("copies/*/data/accounts.db")
	if len(copied) != 1 {
		t.Fatalf("copies: %q", copied)
	}
	from := filepath.Dir(filepath.Dir(copied[0]))
	for _, c := range []struct {
		name, now string
		works     bool // ana's key
		people    int
	}{
		{"cut off after it was written down", "", true, 1},
		{"the accounts are there, and the key was taken back after the list", "", false, 1},
		{"nothing could be read", "\n", false, 3},
		{"a list that ends in the middle", "key 1\nperson 2\n", false, 3},
		{"an empty server's list", "whole\n", false, 3},
	} {
		there := c.people == 1 && !c.works
		if c.now == "" {
			a := must(account.Open(ctx, m.data, nil))
			k := must(a.Key(ctx, key))
			a.Close()
			c.now = "key " + k.ID + "\nperson " + k.Account + "\nwhole\n"
			if there {
				a := must(account.Open(ctx, m.data, nil))
				err := a.RemoveKey(ctx, k.Account, k.ID)
				a.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		m.systemctl("stop")
		if !there {
			if err := os.RemoveAll(m.data); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(m.data, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		m.write(must(filepath.Rel(m.dir, filepath.Join(from, "now"))), c.now)
		m.write("state/phase", "switching "+from+"\n")
		m.systemctl("start")
		m.inbox().Close() // it has made an empty accounts.db by now
		out := m.update(true)
		m.inbox().Close()
		a := must(account.Open(ctx, m.data, nil))
		_, err := a.Key(ctx, key)
		n := len(must(a.Try(ctx)))
		a.Close()
		if (err == nil) != c.works {
			t.Errorf("%s: ana's key: %v, want it to work: %v\n%s", c.name, err, c.works, out)
		}
		if n != c.people {
			t.Errorf("%s: %d accounts, want %d\n%s", c.name, n, c.people, out)
		}
		notes, _ := filepath.Glob(filepath.Join(m.data, "*", "site", "buffer.db"))
		if len(notes) != 1 {
			t.Errorf("%s: ana's notes: %q", c.name, notes)
		}
		if c.people == 3 {
			says(t, out, "Look at once")
		}
		if _, err := os.Stat(filepath.Join(from, "now")); err == nil {
			t.Errorf("%s: the list was left, so the next run would do it again", c.name)
		}
	}
	key = func() string { // ana connects again
		a := must(account.Open(ctx, m.data, nil))
		defer a.Close()
		acc, _, err := a.SignIn(ctx, account.Identity{Service: "github", Subject: "ana", Name: "ana"})
		if err != nil {
			t.Fatal(err)
		}
		_, k, err := a.AddKey(ctx, acc.ID, account.KindCloud, "laptop")
		if err != nil {
			t.Fatal(err)
		}
		return k
	}()
	if got := titles(); got != "One" {
		t.Errorf("after all of it ana's inbox holds %q, want One", got)
	}

	// And one that is good comes in.
	m.publish("v1.3.0", real("v1.3.0", next))
	m.update(true)
	m.runs("v1.3.0")
	m.inbox().Close()
	if got := titles(); got != "One" {
		t.Errorf("after the update ana's inbox holds %q, want One", got)
	}
}

func TestGoingBackFollowsNoLinkOutOfTheInbox(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	outside := filepath.Join(m.dir, "outside")
	m.write("outside/keep", "as it was")
	for _, name := range []string{".back", "linked"} {
		if err := os.Symlink(outside, filepath.Join(m.data, name)); err != nil {
			t.Fatal(err)
		}
	}
	m.publish("v1.1.0", m.failsLater("v1.1.0", next))
	m.updateAndAdd("In between")
	m.runs("v1.0.0")
	m.holds("Before the update", "The Bycatch server took back the update to v1.1.0")
	files, err := os.ReadDir(outside)
	if err != nil || len(files) != 1 || string(must(os.ReadFile(filepath.Join(outside, "keep")))) != "as it was" {
		t.Errorf("the folder outside was changed: %v, %v", files, err)
	}
}

// The log of the workflow is public, and GitHub hides a secret only where it stands as a whole.
func TestTheWorkflowNeverPrintsWhereTheServerIs(t *testing.T) {
	text := string(must(os.ReadFile("tell-server.yml")))
	_, step, found := strings.Cut(text, "        run: |\n")
	if !found {
		t.Fatal("tell-server.yml has no step to run")
	}
	dir := t.TempDir()
	m := &machine{t: t, dir: dir}
	curl, err := exec.LookPath("curl")
	if err != nil {
		t.Skip("curl is not on this computer")
	}
	// The real curl, but for the public entry, which needs the network.
	m.write("bin/curl", "#!/bin/sh\ncase \"$*\" in *raw.githubusercontent.com*) echo '  version \"1.2.3\"'; exit;; esac\nexec "+curl+" \"$@\"\n")
	m.write("bin/sleep", "#!/bin/sh\n")
	const host = "inbox-of-nobody.invalid"
	cmd := exec.Command("bash", "-e", "-c", step)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"),
		"HTTPS_PROXY=", "https_proxy=", "KEY=a-key", "SERVER=https://"+host, "GITHUB_REPOSITORY=a/b", "GITHUB_SHA=c")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "no answer") {
		t.Fatalf("want a server that does not answer: %v\n%s", err, out)
	}
	if strings.Contains(string(out), host) {
		t.Errorf("the log names the server:\n%s", out)
	}
}

func TestAnotherDownloadThanThePublishedOneIsRefused(t *testing.T) {
	m := newMachine(t)
	_, next := programs(t)
	m.publish("v1.1.0", real("v1.1.0", next))
	archive := filepath.Join(m.dir, "dl", "v1.1.0", "bycatch-v1.1.0-linux-"+runtime.GOARCH+".tar.gz")
	if err := os.WriteFile(archive, append(must(os.ReadFile(archive)), 'x'), 0o600); err != nil {
		t.Fatal(err)
	}
	says(t, m.update(false), "does not have the published checksum")
	m.runs("v1.0.0")
	m.holds("Before the update", "The Bycatch server refused the download of v1.1.0")
}

// cutOff kills the update in a phase, as a machine that goes down does, and starts the server.
func (m *machine) cutOff(phase string) {
	m.t.Helper()
	cmd := m.command("sh", m.script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.waitForPhase(phase)
	time.Sleep(300 * time.Millisecond)
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	cmd.Wait()
	m.systemctl("stop")
	m.systemctl("start")
}

func TestAnUpdateThatWasCutOffIsLookedAfter(t *testing.T) {
	t.Run("while it copied", func(t *testing.T) {
		m := newMachine(t)
		_, next := programs(t)
		m.publish("v1.1.0", real("v1.1.0", next))
		m.cutOff("copying")
		m.runs("v1.0.0")
		m.holds("Before the update")
		m.update(true) // starts again
		m.runs("v1.1.0")
		m.holds("Before the update")
	})
	t.Run("after it switched", func(t *testing.T) {
		m := newMachine(t)
		_, next := programs(t)
		m.write("update.conf", string(must(os.ReadFile(filepath.Join(m.dir, "update.conf"))))+"settle=2\n")
		m.publish("v1.1.0", real("v1.1.0", next))
		m.cutOff("switching")
		out := m.update(true)
		says(t, out, "the last update was cut off")
		says(t, out, "updated from v1.0.0 to v1.1.0")
		m.holds("Before the update")
	})
	t.Run("and the new version does not run", func(t *testing.T) {
		m := newMachine(t)
		_, next := programs(t)
		m.write("update.conf", string(must(os.ReadFile(filepath.Join(m.dir, "update.conf"))))+"settle=2\n")
		m.publish("v1.1.0", m.failsLater("v1.1.0", next))
		m.cutOff("switching")
		m.add("In between")
		m.write("stop", "")
		time.Sleep(200 * time.Millisecond)
		out := m.update(true)
		says(t, out, "took back the update to v1.1.0")
		m.runs("v1.0.0")
		m.holds("Before the update", "The Bycatch server took back the update to v1.1.0")
	})
}
