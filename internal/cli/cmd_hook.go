package cli

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

func init() {
	register(&Command{
		Name:     "hook",
		Unlisted: true,
		Summary:  "harness hooks: session-start, file, stop, session-end (JSON input)",
		Help:     hookHelp,
		Flags: func(f *pflag.FlagSet) {
			f.String("harness", "", "")
			f.Bool("below", false, "")
		},
		Run:       runHook,
		NeverFail: true,
	})
}

const hookHelp = `usage: {cmd} hook session-start | file | stop | session-end
         --harness NAME [--below]

The entry point for harness hooks; {cmd} init installs them. Their JSON is
on stdin. The project is the one its cwd belongs to, the session its session_id.

  session-start    prints what waits in the inbox, as {cmd} prime does
  file             after a tool read or changed a file: gives a session the one
                   note that fits it, once, where the rules say show_fitting
  stop             where there is a {rules}: asks the session
                   once, as {"decision":"block",...}, to sort what it noted
  session-end      records what the session left unsorted; prints nothing
  --harness NAME   who runs the hook, and acts in it: claude-code or codex
  --below          where cwd is above its repositories, use those directly in it

A hook never fails its session: the exit code is always 0. Without a project
it prints nothing. When the inbox cannot be reached, session-start says so in
one line. With --json it prints the result, or {"error":{...}}.

example: echo '{"session_id":"abc","cwd":"/repo","source":"startup"}' |
           {cmd} hook session-start --harness codex
`

// The hooks, as the command line names them.
const (
	hookStart = "session-start"
	hookFile  = "file"
	hookStop  = "stop"
	hookEnd   = "session-end"
)

// hookMaxInput bounds what is read from stdin. A hook's JSON is a few hundred bytes.
const hookMaxInput = 1 << 20

// hookReasonChars bounds the reason on the one line a failed session-start prints.
const hookReasonChars = 300

// hookStepChars bounds the next step on that line. It holds a command and the path of a repository,
// and a half of either is of no use.
const hookStepChars = 600

// hookStep is the next step of an error, for that line. What is too long loses a whole command at its
// end, never a part of one.
func hookStep(hint string) string {
	text := cut(readPlain(hint), hookStepChars)
	if strings.Count(text, "`")%2 == 1 {
		text = strings.TrimRight(text[:strings.LastIndex(text, "`")], " ") + "…"
	}
	return text
}

// hookBudget is how long a hook may take. The harness kills a hook at its own timeout
// (DESIGN section 9: 10 s for session start; for session end 5 s in Claude Code and
// 3 s in Codex) and then shows a failed hook; stopping a little earlier leaves time to
// say why instead. A variable so that a test can shorten it.
var hookBudget = func(event, harness string) time.Duration {
	switch {
	case event == hookStart:
		return 8 * time.Second
	case event == hookFile:
		// It runs after every look at a file.
		return 2 * time.Second
	case event == hookStop:
		// It runs at the end of every turn, and a session waits for it.
		return 4 * time.Second
	case harness == project.ActorClaudeCode:
		return 4 * time.Second
	default:
		// Codex, and any harness whose timeout is not known: the shortest one.
		return 2500 * time.Millisecond
	}
}

// hookInput is the part of a hook's JSON that is used. Both harnesses send more
// (the transcript path, the event name, the permission mode); the rest is ignored.
type hookInput struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Source    string `json:"source"` // session start: startup, resume, clear, compact, fork
	Reason    string `json:"reason"` // session end: clear, logout, prompt_input_exit, other, ...

	// StopHookActive is set on a stop when the session is already going on because a
	// stop hook asked it to: the hook then never asks again.
	StopHookActive bool `json:"stop_hook_active"`

	// TurnID names the turn that ends. Codex sends it.
	TurnID string `json:"turn_id"`

	// LastMessage is the reply a turn ended with, and Transcript the path of the session's record,
	// both on a stop. Codex may leave either out.
	LastMessage string `json:"last_assistant_message"`
	Transcript  string `json:"transcript_path"`

	// What a tool did, after it was used. AgentID is set in a helper that the session started.
	Tool      string    `json:"tool_name"`
	ToolInput hookTools `json:"tool_input"`
	AgentID   string    `json:"agent_id"`
}

// hookTools is what the tools that read and change files are given. Every tool has a form of its
// own, so one that does not fit is as good as empty.
type hookTools struct{ File, Notebook, Command string }

func (t *hookTools) UnmarshalJSON(data []byte) error {
	var in struct {
		File     string `json:"file_path"`
		Notebook string `json:"notebook_path"`
		Command  string `json:"command"`
	}
	if json.Unmarshal(data, &in) == nil {
		*t = hookTools(in)
	}
	return nil
}

func runHook(c *Context) error {
	// A harness that has stopped reading the hook's output must not get a hook killed
	// by a signal for it: with SIGPIPE ignored, the write fails and nothing else does.
	signal.Ignore(syscall.SIGPIPE)

	event := c.Args().Word("event", hookStart, hookFile, hookStop, hookEnd)
	harness := c.Str("harness")
	if err := c.Err(); err != nil {
		return err
	}
	// The harness is the actor of everything the hook does. init writes the two names
	// that a command run inside those harnesses is given, so that a session's own
	// commands and its hooks are one actor in the log; any other harness that sends the
	// same JSON is taken at its word.
	harness, err := hookName(harness, "--harness")
	if err != nil {
		if !c.Has("harness") {
			err = api.Errorf(api.CodeUsage, "--harness is missing: it names the harness that runs the hook, such as %s or %s", project.ActorClaudeCode, project.ActorCodex)
		}
		return api.AsError(err).Hint("%s", brand.Cmd("hook", event, "--harness", project.ActorClaudeCode))
	}

	budget := hookBudget(event, harness)
	ctx, cancel := context.WithTimeout(c.Context(), budget)
	defer cancel()

	in, err := hookReadInput(ctx, c.Stdin, budget)
	if event == hookFile {
		if err == nil {
			hookFileRun(ctx, c, harness, in)
		}
		return nil // whatever went wrong would be said after every file
	}
	if err != nil {
		return err
	}

	// The directory comes from stdin: the hook process itself may run in the main
	// checkout while the session works in another worktree.
	dir := in.Cwd
	if dir == "" {
		dir = c.Dir
	}
	cfg, err := c.ConfigAt(dir)
	var below *project.Config // the project, when it is in the one repository below dir
	if e := api.AsError(err); e != nil && e.Code == api.CodeNotFound {
		var found []*project.Config
		if c.Bool("below") {
			var asked []string
			if found, asked = hookBelow(c, dir); event == hookStart && !c.JSON {
				hookPrint(c, strings.Join(asked[:min(len(asked), belowAsked)], ""))
			}
		}
		switch {
		case len(found) == 1:
			below, cfg, err = found[0], found[0], nil
		case len(found) > 1 && !c.JSON && !hookFirst(found[0], event, harness, in):
			return nil
		case len(found) > 1:
			return hookSeveral(ctx, c, found, event, harness, in)
		case !c.JSON:
			// Not a repository with an inbox. A hook installed for every session runs
			// here too, and has nothing to say. With --json the caller asked for one
			// document, so it gets the error, which says no project was found.
			if event == hookStart {
				hookPrint(c, hookPluginAlone(c))
			}
			return nil
		}
	}

	if err == nil && !c.JSON && cfg.Off() {
		return nil // nobody chose this repository, or a person said no to it: not a word
	}

	// Once for each event, however many of our hooks a session has. With --json somebody asks for
	// one document, and gets it.
	if err == nil && !c.JSON && (hookFormerActs(c, cfg, harness) || !hookFirst(cfg, event, harness, in)) {
		return nil
	}

	if event == hookStop {
		if err != nil {
			return err
		}
		return hookStopRun(ctx, c, cfg, below, harness, in)
	}

	if err != nil {
		if event == hookStart && !c.JSON {
			hookPrint(c, leftUnavailable(err, 0))
			return nil
		}
		return err
	}
	left := hookLeftovers(ctx, c, cfg, event, harness, in)
	if left.err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		left.err = api.Errorf(api.CodeUnavailable, "the inbox did not answer within %s", budget).
			Hint("%s", brand.Cmd("prime"))
	}
	if c.JSON {
		if left.err != nil {
			return left.err
		}
		doc := startResult{Leftovers: left.state, End: left.end}
		if old, there := oldLeft(ctx, cfg); there && event == hookStart {
			doc.OldTracker = &old
		}
		return c.PrintJSON(doc)
	}
	if event == hookEnd {
		return left.err
	}
	if refused(left.err) {
		// Nobody has let the repository in: one line says it, and what waits for that.
		left.held = heldNotes(cfg)
	}
	text := left.text() + c.loopCopied()
	if left.on && text != "" && !refused(left.err) { // refused, there is nothing to run before a person's yes
		text += shellHint(cmp.Or(c.app.System, runtime.GOOS), harness)
	}
	text += oldStart(ctx, cfg)
	// One offer at a time: the next session makes this one.
	if left.on && left.err == nil && !left.offer && left.state != nil && left.state.Groom == nil && offerFits(in.Source) {
		text += newerLine(ctx, c, cfg)
	}
	if below != nil && text != "" {
		text = belowWhere(below) + text
	}
	hookPrint(c, text)
	return nil // the text says why nothing could be read
}

// shellHint tells a session of Claude Code on Windows which of its two shells to use. Claude prefers
// PowerShell there, and what runs without a prompt is allowed for Bash. A rule for PowerShell is no way
// out: it switches that tool on again for somebody who forbade a command in Bash
// (docs/decisions/2026-12-25-no-rules-for-powershell.md).
func shellHint(system, harness string) string {
	if system != "windows" || harness != "claude-code" {
		return ""
	}
	return "Run " + brand.Name + " with the Bash tool if you have one: only there it runs without a permission prompt.\n"
}

// hookLeft is what the loop added to a session-start or a session-end.
type hookLeft struct {
	on    bool        // the repository is on the loop
	state *loop.State // session-start: what the buffer holds
	told  bool        // session-start: the session is to look back before its last message
	offer bool        // session-start: the session offers the person to go through what waits
	end   *buffer.End // session-end: the record that was written, if any
	held  int         // how many notes wait until somebody lets the repository in
	err   error
}

// hookLeftovers does the loop's part of a session-start or a session-end, as the
// session the harness named.
func hookLeftovers(ctx context.Context, c *Context, cfg *project.Config, event, harness string, in hookInput) (left hookLeft) {
	session, err := hookSession(in.SessionID)
	if err != nil {
		return hookLeft{on: hasRules(cfg), err: err}
	}
	own := *cfg
	own.Meta = api.Meta{Actor: harness, Kind: api.KindAgent, Session: session}
	l, err := c.LoopAt(&own)
	if err != nil {
		return hookLeft{on: true, err: err}
	}
	if l == nil {
		return hookLeft{}
	}
	left.on = true
	if event == hookStart {
		state, err := l.State(ctx)
		if err != nil {
			left.err = err
			return left
		}
		state = loopInView(l, cfg, state)
		// Once a day: every session starts with this block, and one line is not to become a nag.
		if tally := loopTally(cfg); l.Rules.OfferAfter > 0 {
			if t := tally.Read(); t.Offered.UTC().Format(time.DateOnly) != c.Now().UTC().Format(time.DateOnly) {
				state.Groom = l.GroomDue(ctx, t, state.Asleep)
				// Nothing on a cloud machine remembers that a session has looked, so each would do it anew.
				if state.Groom != nil && state.Groom.Look != "" && c.Env.Get(envCloud) != "" {
					state.Groom = nil
				}
				switch {
				case state.Groom == nil:
				case state.Groom.Asleep > 0:
					// The inbox remembers it, for every machine. Where it cannot, nothing is offered.
					if l.CleanUp(ctx, loop.CleanUpOffered) != nil {
						state.Groom = nil
					}
				default:
					tally.Offered(c.Now())
				}
			}
		}
		// One offer at a time: the next session makes the other.
		left.offer = !(state.Groom != nil && state.Groom.Asleep > 0) && offerFits(in.Source) && offerDue(c, cfg, state)
		left.state, left.told = &state, l.Rules.AskTold
		return left
	}
	end, err := l.SessionEnd(ctx, in.Reason)
	if err != nil {
		left.err = err
		return left
	}
	if !end.At.IsZero() {
		left.end = &end
	}
	return left
}

// text is the leftovers block of a session-start, or the line that stands in for it.
func (l hookLeft) text() string {
	switch {
	case !l.on:
		return ""
	case l.err != nil:
		return leftUnavailable(l.err, l.held)
	case l.state != nil:
		text := leftHookText(*l.state)
		if l.told {
			text += leftLook + "\n"
		}
		if l.offer {
			text += waitsLine(*l.state)
		}
		return text
	}
	return ""
}

// hookStopResult is what `hook stop --json` prints: whether the session was asked, and
// about what.
type hookStopResult struct {
	Asked  bool     `json:"asked"`
	Reason string   `json:"reason,omitempty"` // what the session is told
	Ask    loop.Ask `json:"ask"`
	Told   bool     `json:"told,omitempty"` // asked what it told the person and did not note
	Look   bool     `json:"look,omitempty"` // asked to have the finished change read by a fresh agent
	// Cleanup says that it is asked to send the message of a clean-up, which its reply lacks.
	Cleanup bool `json:"cleanup,omitempty"`
	// Closed is what it closed as solved without a person's yes, and did not tell them.
	Closed []buffer.Item `json:"closed,omitempty"`
}

// hookStopRun is the stop hook: the end of a turn. below is the project when it lies below
// the session's directory, and nil otherwise.
func hookStopRun(ctx context.Context, c *Context, cfg, below *project.Config, harness string, in hookInput) error {
	where := ""
	if below != nil {
		where = belowName(below)
	}
	res, err := hookAsk(ctx, c, cfg, harness, in, where)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = api.Errorf(api.CodeUnavailable, "the buffer of leftovers did not answer in time").Hint("%s", brand.Cmd("sort"))
	}
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	if !res.Asked {
		return nil
	}
	return hookGoOn(c, harness, in, res.Reason)
}

// hookAsk works out what a session is to be asked at the end of a turn. Where it noted
// leftovers it has not been asked about, it marks them as asked and gives the reason to go on,
// once. Once in a session it also asks what the session told the person and did not note
// (hook_told.go), and again after some hours. It asks about no item twice, and never when the session is already going on at
// a stop hook's word. A question or a prepared item that the reply names already is not asked about:
// the person has it. What they asked to have noted in this turn is not asked about either, once the reply says that it is (sort_mine.go). The same holds for an item with a kind whose home nobody has chosen yet. What the session closed as solved without a yes, and its reply does not name, comes first (hook_closed.go),
// also where the session is going on already. A turn that put a clean-up to the person ends without a question, and one that lost it is asked for it (hook_cleanup.go).
// Where the rules switch it on, a turn that finished a change is asked to have it read (hook_look.go).
// A session that noted something for the person is not asked what it only told. below names a
// project that lies below the session's directory, which is not
// asked what was told: a session above several would get that question once for each.
func hookAsk(ctx context.Context, c *Context, cfg *project.Config, harness string, in hookInput, below string) (hookStopResult, error) {
	var res hookStopResult
	res.Ask = loop.Ask{Sort: []loop.Entry{}, Waiting: []loop.Entry{}}
	// An agent that goes on because it was asked can put notes to the person on the way. They are
	// taken as asked then, so that the next end of a turn does not bring them up again.
	put := strings.Contains(in.LastMessage, waitMark)
	if in.StopHookActive {
		// A message that was asked for a second time is not asked for a third time.
		if session, err := hookSession(in.SessionID); err == nil {
			cleanupEnd(c, cfg, session, in)
		}
	}
	closed := false
	if session, err := hookSession(in.SessionID); err == nil {
		ids, _ := closedMarks(cfg, session)
		closed = len(ids) > 0
	}
	if in.StopHookActive && !put && !closed || cfg.Server == "" && cfg.DataDir == "" {
		return res, nil
	}
	// Nothing was ever noted here: there is no buffer, and nothing to look into. With a
	// server the buffer itself knows whether this session noted something, and asks the
	// server only then.
	empty := false
	if cfg.Server == "" {
		_, err := os.Stat(loopBufferPath(cfg))
		empty = err != nil
	}
	session, err := hookSession(in.SessionID)
	if err != nil {
		return res, err
	}
	shown, lost := cleanupEnd(c, cfg, session, in)
	own := *cfg
	own.Meta = api.Meta{Actor: harness, Kind: api.KindAgent, Session: session}
	l, err := c.LoopAt(&own)
	if err != nil && (empty || refused(err)) {
		// It would be said after every turn. Where nothing was noted nothing is lost, and that
		// nobody has let the repository in is said at the start of the session.
		return res, nil
	}
	if err != nil || l == nil {
		return res, err
	}
	if closed && !shown && !lost {
		if res.Closed = closedUntold(ctx, c, cfg, l, session, in); len(res.Closed) > 0 {
			res.Asked, res.Reason = true, closedLine(res.Closed)
		}
	}
	if in.StopHookActive && !put {
		return res, nil
	}
	if shown || lost {
		// Everything the session found is in that message. What it noted besides is asked about at the
		// end of the next turn.
		if below == "" {
			hookToldSettled(c, cfg, l.Rules, session, in)
		}
		if lost {
			res.Asked, res.Cleanup, res.Reason = true, true, cleanupLost(below)
		}
		return res, nil
	}
	if !empty {
		found, err := l.Stop(ctx)
		if err != nil {
			return res, err
		}
		// A session that noted something for the person has looked back already. Asked again it would
		// send the same list twice, so this counts as the question about what was only told.
		if len(found.Sort) > 0 && in.LastMessage != "" {
			if said := saidLast(in.Transcript); said != "" {
				found.Sort = notTheirs(found.Sort, said, in.LastMessage)
			}
		}
		homeless, unsorted := splitHomeless(l.Rules, found.Sort)
		if below == "" && len(found.Waiting)+len(found.Proposed)+len(homeless) > 0 {
			hookToldSettled(c, cfg, l.Rules, session, in)
		}
		found.Waiting = notProposal(found.Waiting, loopTally(cfg).Read().Proposal)
		if in.StopHookActive {
			return res, nil
		}
		if put {
			found.Waiting, found.Proposed, homeless = nil, nil, nil
		}
		found.Waiting, found.Proposed = notSaid(found.Waiting, in.LastMessage), notSaid(found.Proposed, in.LastMessage)
		if homeless = notSaid(homeless, in.LastMessage); len(homeless) == 0 {
			found.Sort, found.Undecided = unsorted, nil
		}
		if !found.Empty() {
			res.Asked, res.Ask = true, found
		}
	}
	if in.StopHookActive {
		return res, nil
	}
	// A reply that ends with notes put to the person would only be sent a second time (issue 281). The look
	// back comes at the end of a later turn.
	if below == "" && (!put || res.Asked) && !hereJustNow(c, cfg, session) && hookToldDue(c, cfg, l.Rules, harness, session, in, !res.Asked) {
		res.Asked, res.Told = true, true
	}
	if res.Told || !res.Ask.Empty() {
		res.Asked = true
		res.Reason = strings.TrimSpace(res.Reason + " " + hookStopLine(res.Ask, res.Told, below))
	}
	if below == "" && hookLookDue(ctx, c, cfg, l.Rules, session, in) {
		res.Asked, res.Look = true, true
		res.Reason = strings.TrimSpace(res.Reason + " " + lookLine())
	}
	return res, nil
}

// hookGoOn prints what a harness reads from a stop hook that has something to say: one JSON
// document that makes the session go on. Claude Code has a field for this that it shows as a word
// from the hook. With "decision": "block", the only way in Codex, it would show an error.
//
// A turn that ends without a reply is the exception: in a thread of a Claude project a tool call can
// be the last thing the session does, and nothing goes on after it. Claude Code then loses the text of
// the field, and the items are marked as asked already. The reason of a "block" it keeps for the next
// turn (issue 292).
func hookGoOn(c *Context, harness string, in hookInput, text string) error {
	var answer any = struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{"block", text}
	if harness == project.ActorClaudeCode && in.LastMessage != "" {
		type says struct {
			Event   string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		}
		answer = struct {
			Output says `json:"hookSpecificOutput"`
		}{says{"Stop", text}}
	}
	doc, err := encodeJSON(answer, "")
	if err != nil {
		return err
	}
	hookPrint(c, string(doc))
	return nil
}

// hookReadInput reads and parses the hook's JSON. It gives up when the budget runs out:
// a wrapper that never closes stdin must not hold a session up.
func hookReadInput(ctx context.Context, stdin io.Reader, budget time.Duration) (hookInput, error) {
	var in hookInput
	bad := func(format string, args ...any) (hookInput, error) {
		return in, api.Errorf(api.CodeUsage, format, args...).
			Hint("a harness sends the hook a JSON object on stdin, with session_id and cwd in it")
	}
	if project.IsTerminal(stdin) {
		return bad("the hook's JSON is read from stdin, and stdin is a terminal")
	}

	type read struct {
		data []byte
		err  error
	}
	done := make(chan read, 1)
	go func() {
		data, err := io.ReadAll(io.LimitReader(stdin, hookMaxInput+1))
		done <- read{data, err}
	}()
	var got read
	select {
	case got = <-done:
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return bad("no hook input arrived on stdin within %s", budget)
		}
		return bad("interrupted while reading the hook input from stdin")
	}

	data := bytes.TrimSpace(bytes.TrimPrefix(got.data, []byte("\xef\xbb\xbf")))
	switch {
	case got.err != nil:
		return bad("cannot read the hook input from stdin: %v", got.err)
	case len(data) == 0:
		return bad("there is no hook input on stdin")
	case len(got.data) > hookMaxInput:
		return bad("the hook input on stdin is larger than %d KiB", hookMaxInput/1024)
	}
	if err := json.Unmarshal(data, &in); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return bad("the hook input on stdin is not JSON: %v", syntax)
		}
		return bad("the hook input on stdin is not a hook's JSON: session_id, cwd, source and reason are strings in one object")
	}
	return in, nil
}

// hookSession checks the session id a harness sent.
func hookSession(id string) (string, error) {
	// No fallback when it is missing: an id made up for the hook could be another
	// session's, and a session end under it would give that session's claims away.
	id, err := hookName(id, "the session_id of the hook input")
	if err != nil {
		return "", api.AsError(err).Hint("a harness sends its session id as session_id in the JSON on stdin")
	}
	return id, nil
}

// hookName checks a harness name or a session id. Both are stored with every event the
// hook causes and printed on one line, so the same holds for them as for the identity
// that other commands take from the environment: plain, one line, not long.
func hookName(value, what string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", api.Errorf(api.CodeUsage, "%s is empty", what)
	case len(value) > 128:
		return "", api.Errorf(api.CodeUsage, "%s is longer than 128 bytes", what)
	case !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl):
		return "", api.Errorf(api.CodeUsage, "%s is not plain one-line text", what)
	}
	return value, nil
}

// hookPrint writes what the hook has to say straight to stdout, past the buffer every
// other command prints through: a failed flush of that buffer would become a non-zero
// exit, and a hook must exit 0 even when nobody reads it.
func hookPrint(c *Context, text string) {
	if text != "" {
		io.WriteString(c.app.Stdout, text)
	}
}
