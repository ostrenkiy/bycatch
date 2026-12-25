package scenario

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
)

// Scenario 7 of docs/SPEC.md, "Two harnesses, one backlog":
//
//	A task filed from a Claude Code setup is claimed and closed from a Codex setup in
//	another worktree of the same repo. Tests can simulate this with two actors and two
//	working directories.
//
// The two actors are the harness's ClaudeCode and Codex. Their processes carry what
// those harnesses set in the commands they run and none of the tool's own identity
// variables, so that who is calling is worked out by the binary (DESIGN section 2,
// "Identity"). Each has a directory of its own that holds the same committed project
// file, which is what makes two worktrees one backlog:
//
//	A small committed file in the repo [...] names the project. Every clone, worktree
//	and sandbox then resolves to the same backlog.

// The session ids have the form the harnesses give theirs.
const (
	s7ClaudeSession = "0b0f6a52-7c1e-4a5e-9a55-1c2d3e4f5a6b"
	s7CodexSession  = "019b2f3c-8d4e-7f60-a1b2-c3d4e5f60718"
)

func TestS7FiledFromClaudeCodeClaimedAndClosedFromCodex(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s7FiledByOneClosedByTheOther(t, w, s7ClaudeCode(w, s7ClaudeSession), s7Codex(w, s7CodexSession))
	})
}

// The spec names one direction. The backlog has no reason to care which harness files
// and which one does the work, so the same holds the other way round.
func TestS7FiledFromCodexClaimedAndClosedFromClaudeCode(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s7FiledByOneClosedByTheOther(t, w, s7Codex(w, s7CodexSession), s7ClaudeCode(w, s7ClaudeSession))
	})
}

func s7FiledByOneClosedByTheOther(t *testing.T, w *bintest.World, filer, worker *s7Setup) {
	const (
		title    = "Export CSV with a header row"
		outcome  = "CSV export starts with a header row"
		evidence = "go test ./internal/export -run TestHeader passes at 9c2e"
	)
	// "two actors and two working directories"
	if filer.Dir == worker.Dir {
		t.Fatalf("the two setups share the directory %s", filer.Dir)
	}
	// The worker runs its commands, and its harness reports to the hooks, from a
	// directory deep inside its worktree rather than from the root that holds the
	// project file. DESIGN section 2: "walk up from the working directory to the nearest
	// .bycatch.toml".
	worker.Dir = filepath.Join(worker.worktree, "internal", "export")
	if err := os.MkdirAll(worker.Dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// The filing session starts. Its harness runs the session-start hook and puts
	// what the hook prints into the session's context: the state of the backlog, as
	// this session sees it. The backlog is empty so far.
	state := filer.sessionStart(t, "startup")
	s7CheckState(t, w, filer, state)
	if p := s7Prime(t, filer); len(p.Claims) != 0 || p.ReadyTotal != 0 {
		t.Errorf("a new backlog should hold nothing: %d claims, %d ready", len(p.Claims), p.ReadyTotal)
	}

	// "A task filed from a Claude Code setup ..."
	var added api.AddResult
	filer.JSON(&added, "add", title,
		"--why", "Importers reject the file without one.",
		"--done-when", "the first line of an export names the columns").OK()
	if added.Created == nil || added.Created.State != api.StateReady {
		t.Fatalf("add should have created a ready task: %+v", added)
	}
	task := added.Created.ID
	filedAt := w.Now()

	// "... is claimed and closed from a Codex setup in another worktree of the same
	// repo." That session starts an hour and a half later. Its hook prints the state
	// for its own session, with the task the other harness filed at the top of the
	// ready queue.
	w.Advance(90 * time.Minute)
	state = worker.sessionStart(t, "startup")
	s7CheckState(t, w, worker, state)
	if !s7ListsTask(state, task, title) {
		t.Errorf("the worker's session-start text should list the ready task %s:\n%s", task, state)
	}
	if p := s7Prime(t, worker); len(p.Claims) != 0 || len(p.Ready) != 1 || p.Ready[0].ID != task {
		t.Errorf("the worker's briefing should show no claims and %s ready: %d claims, ready %+v", task, len(p.Claims), p.Ready)
	}

	var claimed api.ClaimResult
	worker.JSON(&claimed, "claim", "--next").OK()
	if !claimed.Claimed || claimed.Brief == nil || claimed.Brief.Task.ID != task {
		t.Fatalf("claim --next from the other worktree should hand out %s: %+v", task, claimed)
	}
	claimedAt := w.Now()
	if cl := claimed.Brief.Task.Claim; cl == nil || !cl.Yours || cl.Actor != worker.harness || cl.Session != worker.session {
		t.Errorf("the claim should be held by %s, session %s: %+v", worker.harness, worker.session, cl)
	}
	// The brief tells the worker where the task came from: the other harness's session.
	if o := claimed.Brief.Task.Origin; o.Kind != api.KindAgent || o.Actor != filer.harness || o.Session != filer.session {
		t.Errorf("the task's origin should be the agent %s, session %s: %+v", filer.harness, filer.session, o)
	}

	// One backlog: seen from the filer's worktree the task is held by the other
	// harness's session, and it cannot be taken a second time.
	if cl := s7Show(t, filer, task).Task.Claim; cl == nil || cl.Yours || cl.Actor != worker.harness || cl.Session != worker.session {
		t.Errorf("from the filer's worktree the task should show as held by %s, session %s: %+v", worker.harness, worker.session, cl)
	}
	refusal := filer.Run("claim", task).Exit(api.ExitConflict)
	// In the shape of DESIGN section 7:
	//
	//	error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago
	//	  try: bycatch claim --next
	message, hints, _ := strings.Cut(refusal.Stderr, "\n")
	if !strings.HasPrefix(message, "error: ") || !strings.Contains(message, task) || !strings.Contains(message, s7Short(worker.session)) || !strings.Contains(message, "("+worker.harness+")") {
		t.Errorf("the refusal should name the task, the holding session and its harness:\n%s", refusal.Stderr)
	}
	if !strings.HasPrefix(hints, "  try: ") || refusal.Stdout != "" {
		t.Errorf("the refusal should be followed by what to try, and stdout should stay empty:\nstdout %q\nstderr %s", refusal.Stdout, refusal.Stderr)
	}
	// Nor can the filer close it from under the worker. DESIGN section 5, done: "Held by
	// another session: conflict."
	early := filer.JSON(nil, "done", task, "--outcome", "header row added", "--evidence", "looked at one export").Exit(api.ExitConflict)
	if e := early.Err(); e == nil || e.Code != api.CodeConflict || !strings.Contains(e.Message, s7Short(worker.session)) {
		t.Errorf("done on a task another session holds should fail as a conflict that names the holding session: %+v", e)
	}
	if got := s7Show(t, worker, task).Task; got.Status != api.StatusActive || got.Claim == nil || got.Claim.Session != worker.session || got.Outcome != "" {
		t.Errorf("after the refused done the task should still be active and held by the worker, with no outcome: %+v", got)
	}

	// Later both harnesses run their session-start hook again, as they do when a
	// session's context is compacted. Each prints the state of its own session: the
	// worker holds the task, the filer holds nothing and has nothing ready.
	w.Advance(30 * time.Minute)
	state = worker.sessionStart(t, "compact")
	s7CheckState(t, w, worker, state)
	if !s7ListsTask(state, task, title) {
		t.Errorf("the worker's session-start text should list the task it holds, %s:\n%s", task, state)
	}
	if p := s7Prime(t, worker); len(p.Claims) != 1 || p.Claims[0].Task.ID != task || p.ReadyTotal != 0 {
		t.Errorf("the worker's briefing should show its claim on %s and nothing ready: claims %+v, %d ready", task, p.Claims, p.ReadyTotal)
	}
	state = filer.sessionStart(t, "compact")
	s7CheckState(t, w, filer, state)
	if strings.Contains(state, title) {
		t.Errorf("the filer's session-start text should not list a task that another session holds:\n%s", state)
	}
	if p := s7Prime(t, filer); len(p.Claims) != 0 || p.ReadyTotal != 0 || p.Queue.Active != 1 {
		t.Errorf("the filer's briefing should show no claims, nothing ready and one active task: claims %+v, %d ready, queue %+v", p.Claims, p.ReadyTotal, p.Queue)
	}

	// The worker closes the task.
	w.Advance(15 * time.Minute)
	var done api.DoneResult
	worker.JSON(&done, "done", task, "--outcome", outcome, "--evidence", evidence).OK()
	closedAt := w.Now()
	if done.Task.ID != task || done.Task.Status != api.StatusDone {
		t.Fatalf("done should have closed %s: %+v", task, done.Task)
	}
	// The filer's worktree sees the result and who produced it.
	if got := s7Show(t, filer, task).Task; got.Status != api.StatusDone || got.Outcome != outcome || got.Evidence != evidence || got.ClosedBy != worker.session || got.Claim != nil {
		t.Errorf("from the filer's worktree the task should be done with its outcome and evidence, closed by session %s: %+v", worker.session, got)
	}

	// Both sessions end. Neither holds anything, so the hooks have nothing to give back.
	worker.sessionEnd(t)
	filer.sessionEnd(t)

	// "Every change is logged with actor, session and time." Three changes were made:
	// each is in the log once, under the harness and the session that made it, at the
	// time the world's clock showed. The hooks changed nothing and logged nothing.
	var dump api.ExportResult
	filer.JSON(&dump, "export").OK()
	steps := []struct {
		op   string
		by   *s7Setup
		when time.Time
	}{
		{"add", filer, filedAt},
		{"claim", worker, claimedAt},
		{"done", worker, closedAt},
	}
	if len(dump.Events) != len(steps) {
		t.Fatalf("the log holds %d events, want %d:\n%s", len(dump.Events), len(steps), s7Events(dump.Events))
	}
	for i, want := range steps {
		got := dump.Events[i]
		if got.Op != want.op || got.Task != task || got.Actor != want.by.harness || got.ActorKind != api.KindAgent || got.Session != want.by.session || !got.At.Equal(want.when) {
			t.Errorf("event %d should be %s on %s by %s (agent), session %s, at %s\ngot: %s", i+1,
				want.op, task, want.by.harness, want.by.session, want.when.Format(time.RFC3339), s7Events(dump.Events[i:i+1]))
		}
	}
}

// s7Setup is one harness with one session at work in a worktree of its own.
type s7Setup struct {
	*bintest.Actor
	worktree string // the root of its worktree, which holds the project file
	harness  string // what its hooks pass as --harness, and the actor the log is to record
	session  string // the harness's own session id
	// hookLacks names the variable that carries the session id in the commands the
	// harness runs but not in its hook processes; empty when the hooks carry it too.
	hookLacks string
	// quits is the reason the harness gives its session-end hook when the session is closed.
	quits string
}

// s7ClaudeCode is a Claude Code session. DESIGN section 9: the session id reaches shell
// commands as CLAUDE_CODE_SESSION_ID and hooks as "stdin JSON session_id (and the env var)".
func s7ClaudeCode(w *bintest.World, session string) *s7Setup {
	a := w.ClaudeCode(session)
	return &s7Setup{Actor: a, worktree: a.Dir, harness: "claude-code", session: session, quits: "prompt_input_exit"}
}

// s7Codex is a Codex session. DESIGN section 9: the session id reaches shell commands
// as CODEX_SESSION_ID and hooks as "stdin JSON session_id only".
func s7Codex(w *bintest.World, session string) *s7Setup {
	a := w.Codex(session)
	return &s7Setup{Actor: a, worktree: a.Dir, harness: "codex", session: session, hookLacks: "CODEX_SESSION_ID", quits: "other"}
}

// hook runs `hook EVENT --harness NAME` as the harness does, with the event's JSON on
// stdin. The JSON holds more than the tool reads, as the real one does. DESIGN section
// 2: the hook "takes the actor from --harness and the session from the session_id on
// stdin, because hook processes do not reliably carry the variables" that commands get.
func (s *s7Setup) hook(t *testing.T, event, name, field, value string) bintest.Result {
	t.Helper()
	input, err := json.Marshal(map[string]string{
		"session_id":      s.session,
		"transcript_path": "/home/dev/." + s.harness + "/sessions/" + s.session + ".jsonl",
		"cwd":             s.Dir,
		"hook_event_name": name,
		field:             value,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s.hookLacks != "" {
		s.Env(s.hookLacks, "")
		defer s.Env(s.hookLacks, s.session)
	}
	return s.RunStdin(string(input), "hook", event, "--harness", s.harness)
}

// sessionStart runs the session-start hook and returns what it printed: the text the
// harness puts into the session's context.
func (s *s7Setup) sessionStart(t *testing.T, source string) string {
	t.Helper()
	r := s.hook(t, "session-start", "SessionStart", "source", source).OK()
	if r.Stderr != "" {
		t.Errorf("the session-start hook of %s wrote to stderr:\n%s", s.harness, r.Stderr)
	}
	return r.Stdout
}

// sessionEnd runs the session-end hook. DESIGN section 9: it "prints nothing, exits 0 always".
func (s *s7Setup) sessionEnd(t *testing.T) {
	t.Helper()
	r := s.hook(t, "session-end", "SessionEnd", "reason", s.quits).OK()
	if r.Stdout != "" || r.Stderr != "" {
		t.Errorf("the session-end hook of %s should print nothing:\nstdout %q\nstderr %q", s.harness, r.Stdout, r.Stderr)
	}
}

// s7CheckState holds the text a session-start hook printed to what DESIGN section 9
// says of it, and to the session it was printed for.
func s7CheckState(t *testing.T, w *bintest.World, s *s7Setup, text string) {
	t.Helper()
	// "One header line that says what the block is (project, time in UTC, actor, kind,
	// session)." Whose state it is: the project's, as this harness's session sees it.
	header, _, _ := strings.Cut(text, "\n")
	for _, fact := range []string{w.Project, s.harness, api.KindAgent, s7Short(s.session)} {
		if !strings.Contains(header, fact) {
			t.Errorf("the first line of the session-start text of %s should name %q:\n%s", s.harness, fact, header)
		}
	}
	// "plain text that never starts with { or ["; "under 2,000 characters by default"
	if text == "" || text[0] == '{' || text[0] == '[' {
		t.Errorf("the session-start text of %s should be plain text:\n%s", s.harness, text)
	}
	if n := utf8.RuneCountInString(text); n >= 2000 {
		t.Errorf("the session-start text of %s has %d characters, want fewer than 2,000", s.harness, n)
	}
	// "no colour, no absolute paths"
	for what, part := range map[string]string{"an escape sequence": "\x1b", "the worktree's path": s.worktree, "the data directory": w.DataDir} {
		if strings.Contains(text, part) {
			t.Errorf("the session-start text of %s holds %s:\n%s", s.harness, what, text)
		}
	}
	// SPEC, "Plugin": "A session-start hook that injects bycatch prime output."
	if prime := s.Run("prime").OK().Stdout; prime != text {
		t.Errorf("the session-start hook of %s should print what prime prints for that session.\n--- hook\n%s--- prime\n%s", s.harness, text, prime)
	}
}

// s7Prime returns the session briefing and checks that the binary took the caller for
// who it is: DESIGN section 2 has the harness's name as the actor, agent as the kind and
// the harness's own session id as the session.
func s7Prime(t *testing.T, s *s7Setup) api.PrimeResult {
	t.Helper()
	var res api.PrimeResult
	s.JSON(&res, "prime").OK()
	if want := (api.Meta{Actor: s.harness, Kind: api.KindAgent, Session: s.session}); res.Actor != want {
		t.Errorf("the binary took the caller for %+v, want %+v", res.Actor, want)
	}
	return res
}

// s7Show returns the brief of a task as the given setup sees it.
func s7Show(t *testing.T, s *s7Setup, task string) *api.Brief {
	t.Helper()
	var res api.ShowResult
	s.JSON(&res, "show", task).OK()
	if res.Brief == nil {
		t.Fatalf("show %s returned no brief", task)
	}
	return res.Brief
}

// s7ListsTask reports whether a text has a task line for the task. DESIGN section 9:
// "One task per line: id, priority, the title in quotes".
func s7ListsTask(text, task, title string) bool {
	for _, line := range strings.Split(text, "\n") {
		if f := strings.Fields(line); len(f) > 2 && f[0] == task && f[1] == "p2" && strings.Contains(line, `"`+title+`"`) {
			return true
		}
	}
	return false
}

// s7Short is a session id as a line of text may abbreviate it.
func s7Short(session string) string { return session[:8] }

// s7Events renders log entries for a failure message.
func s7Events(events []api.Event) string {
	var b strings.Builder
	for _, e := range events {
		b.WriteString(e.Op + " on " + e.Task + " by " + e.Actor + " (" + e.ActorKind + "), session " + e.Session + ", at " + e.At.Format(time.RFC3339) + "\n")
	}
	return b.String()
}
