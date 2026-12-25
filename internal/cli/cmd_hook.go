package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:    "hook",
		Summary: "harness hooks: session-start, file, stop, session-end (JSON input)",
		Help:    hookHelp,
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

  session-start    renews the session's claims; prints the block {cmd} prime
                   prints, kept under 2,000 characters
  file             after a tool read or changed a file: gives a session the one
                   note that fits it, once, where the rules say show_fitting
  stop             where there is a {rules}: asks the session
                   once, as {"decision":"block",...}, to sort what it noted
  session-end      gives back every claim of the session; prints nothing
  --harness NAME   who runs the hook, and acts in it: claude-code or codex
  --below          where cwd is above its repositories, use those directly in it

A hook never fails its session: the exit code is always 0. Without a project
file it prints nothing. When the backlog cannot be reached, session-start says
so in one line. With --json it prints the result, or {"error":{...}}.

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

// hookMaxChars is the size the session-start text stays under (DESIGN section 9). Both
// harnesses would take five times as much; the block is paid for in the context of
// every session, whether or not that session uses the backlog.
const hookMaxChars = 2000

// hookTokens is the budget the hook asks the core for. The block's fixed lines take
// about 650 of the 2,000 characters and the ids, priorities and ages on its rows a few
// hundred more; the rest, about 1,000 characters or 250 tokens, is free text. Asking
// for that much lets the core do the cutting, in its own order, in the usual case;
// hookPrimeText enforces the size whatever comes back.
const hookTokens = 250

// hookMaxInput bounds what is read from stdin. A hook's JSON is a few hundred bytes.
const hookMaxInput = 1 << 20

// hookReasonChars bounds the reason on the one line a failed session-start prints.
const hookReasonChars = 300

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
			// Not a repository with a backlog. A hook installed for every session runs
			// here too, and has nothing to say. With --json the caller asked for one
			// document, so it gets the error, which says no project was found.
			return nil
		}
	}

	// Once for each event, however many of our hooks a session has. With --json somebody asks for
	// one document, and gets it.
	if err == nil && !c.JSON && (hookFormerActs(c, cfg, harness) || !hookFirst(cfg, event, harness, in)) {
		return nil
	}

	if event == hookStop {
		// The end of a turn belongs to the loop alone: the tracker has nothing to do then.
		if err != nil {
			return err
		}
		return hookStopRun(ctx, c, cfg, below, harness, in)
	}

	var res any
	detached := false
	switch {
	case err != nil:
	case !cfg.Derived:
		res, detached, err = hookRun(ctx, c, cfg, event, harness, in)
	case event == hookStart: // no files of ours, so no tracker either
		start := primeNothing(c)
		res = &start
	default:
		res = &api.SessionEndResult{}
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = api.Errorf(api.CodeUnavailable, "the backlog did not answer within %s", budget).
			Hint("%s", brand.Cmd("prime"))
	}

	// What the loop adds, where the repository is on it: the buffer's state for a
	// session that starts, and one record for a session that ends. It is read beside
	// the tracker's operation, and a failure of one does not keep the other back.
	var left hookLeft
	if cfg != nil {
		left = hookLeftovers(ctx, c, cfg, event, harness, in)
	}

	if c.JSON {
		// One document: the operation's typed result, or the error, which the
		// framework prints as {"error":{...}} with the exit code still 0.
		if err == nil {
			err = left.err
		}
		if err != nil {
			return err
		}
		return c.PrintJSON(left.with(res))
	}
	text := ""
	if left.on && refused(left.err) {
		// Nobody has let the repository in, which holds for tracker and inbox: one line says it.
		detached, left.held = true, heldNotes(cfg)
		if refused(err) {
			err = nil
		}
	}
	if err != nil && event == hookStart {
		// What a session-start hook prints is all the session learns about its backlog.
		// A missing block would read as "no backlog"; one line says the state exists
		// and could not be read.
		text, err = hookUnavailable(err, detached), nil
	}
	if start, ok := res.(*api.PrimeResult); ok && start != nil && err == nil && !(left.on && primeEmpty(*start)) {
		text = hookPrimeText(*start, left.on)
	}
	if event == hookStart {
		text = left.text() + c.loopCopied() + text
		if below != nil && text != "" {
			text = belowWhere(below) + text
		}
	}
	hookPrint(c, text)
	if err == nil {
		err = left.err
	}
	return err
}

// hookLeft is what the loop added to a session-start or a session-end.
type hookLeft struct {
	on    bool        // the repository is on the loop
	state *loop.State // session-start: what the buffer holds
	end   *buffer.End // session-end: the record that was written, if any
	held  int         // how many notes wait until somebody lets the repository in
	err   error
}

// hookLeftovers does the loop's part of a session-start or a session-end, as the
// session the harness named.
func hookLeftovers(ctx context.Context, c *Context, cfg *project.Config, event, harness string, in hookInput) (left hookLeft) {
	session, err := hookSession(in.SessionID)
	if err != nil {
		// The tracker's part reports a session id that is none; here it only means
		// that there is nobody to act as.
		return hookLeft{}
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
		// Once a day: every session starts with this block, and one line is not to become a nag.
		if tally := loopTally(cfg); l.Rules.OfferAfter > 0 {
			if t := tally.Read(); t.Offered.UTC().Format(time.DateOnly) != c.Now().UTC().Format(time.DateOnly) {
				if state.Groom = l.GroomDue(ctx, t); state.Groom != nil {
					tally.Offered(c.Now())
				}
			}
		}
		left.state = &state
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
		return leftHookText(*l.state)
	}
	return ""
}

// with adds what the loop has to the tracker's result, for --json: the same document
// as ever, with one more key in a repository on the loop.
func (l hookLeft) with(res any) any {
	switch r := res.(type) {
	case *api.PrimeResult:
		if l.state != nil {
			return primeWithLeftovers{*r, l.state}
		}
	case *api.SessionEndResult:
		if l.end != nil {
			return hookEndWithLeftovers{*r, l.end}
		}
	}
	return res
}

// hookEndWithLeftovers is the result of a session-end in a repository on the loop.
type hookEndWithLeftovers struct {
	api.SessionEndResult
	Leftovers *buffer.End `json:"leftovers,omitempty"`
}

// hookStopResult is what `hook stop --json` prints: whether the session was asked, and
// about what.
type hookStopResult struct {
	Asked  bool     `json:"asked"`
	Reason string   `json:"reason,omitempty"` // what the session is told
	Ask    loop.Ask `json:"ask"`
	Told   bool     `json:"told,omitempty"` // asked what it told the person and did not note
}

// hookStopRun is the stop hook: the end of a turn. below is the project when it lies below
// the session's directory, and nil otherwise.
func hookStopRun(ctx context.Context, c *Context, cfg, below *project.Config, harness string, in hookInput) error {
	res, err := hookAsk(ctx, c, cfg, harness, in, below == nil)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = api.Errorf(api.CodeUnavailable, "the buffer of leftovers did not answer in time").Hint("%s", brand.Cmd("sort"))
	}
	if err != nil {
		return err
	}
	if res.Asked && below != nil {
		res.Reason = belowWhereStop(below) + res.Reason
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	if !res.Asked {
		return nil
	}
	return hookBlock(c, res.Reason)
}

// hookAsk works out what a session is to be asked at the end of a turn. Where it noted
// leftovers it has not been asked about, it marks them as asked and gives the reason to go on,
// once. Once in a session it also asks what the session told the person and did not note
// (hook_told.go), and again after some hours. It asks about no item twice, and never when the session is already going on at
// a stop hook's word. told is false for a project that lies below the session's directory: a
// session above several would get the question once for each.
func hookAsk(ctx context.Context, c *Context, cfg *project.Config, harness string, in hookInput, told bool) (hookStopResult, error) {
	var res hookStopResult
	res.Ask = loop.Ask{Sort: []loop.Entry{}, Waiting: []loop.Entry{}}
	if in.StopHookActive || cfg.Server == "" && cfg.DataDir == "" {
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
	if !empty {
		found, err := l.Stop(ctx)
		if err != nil {
			return res, err
		}
		if !found.Empty() {
			res.Asked, res.Ask, res.Reason = true, found, hookStopReason(l.Rules, found)
		}
	}
	if told {
		if due, again := hookToldDue(c, cfg, l.Rules, session, in); due {
			if res.Asked {
				res.Reason += "\n\n"
			}
			res.Asked, res.Told, res.Reason = true, true, res.Reason+hookToldReason(again)
		}
	}
	return res, nil
}

// hookBlock prints what a harness reads from a stop hook: one JSON document that says to go
// on, and why.
func hookBlock(c *Context, reason string) error {
	doc, err := encodeJSON(struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{"block", reason}, "")
	if err != nil {
		return err
	}
	hookPrint(c, string(doc))
	return nil
}

// hookStopItems is how many items of each kind the stop hook's question lists.
const hookStopItems = 8

// hookStopReason is what a session is told at the end of a turn in which it left
// something behind: which items, where their kinds go by the rules file, and the ways each
// can leave. It is asked once, so the
// text ends by saying what happens to what stays.
func hookStopReason(r *rules.Rules, ask loop.Ask) string {
	var b strings.Builder
	items := func(entries []loop.Entry) {
		for _, e := range readFirst(entries, hookStopItems) {
			kind := ""
			if e.Kind != "" {
				kind = loopKindName(e.Kind) + " "
			}
			b.WriteString("  " + e.Ref + "  " + kind + title(e.Title) + "\n")
		}
		if more := len(entries) - hookStopItems; more > 0 {
			b.WriteString(fmt.Sprintf("  +%d more\n", more))
		}
	}
	// one picks the word for one item or the word for several.
	one := func(n int, single, several string) string {
		if n == 1 {
			return single
		}
		return several
	}
	if n := len(ask.Sort); n > 0 {
		ref := ask.Sort[0].Ref
		say := func(when string, args ...string) {
			b.WriteString(when + ": " + brand.Cmd(append([]string{"sort", ref}, args...)...))
		}
		// What sends nothing is allowed by how the command begins (setup.sortRules).
		free := func(when, way string) { b.WriteString(when + ": " + brand.Cmd("sort", way, ref)) }
		b.WriteString(fmt.Sprintf("This session noted %s that %s not sorted yet. ", plural(n, "leftover", "leftovers"), one(n, "is", "are")))
		if r.Details == rules.DetailsEntry {
			b.WriteString("Sort each before you stop: do it, send it home, or drop it.\n")
			items(ask.Sort)
			free("Done on the spot", "--done")
			b.WriteString("\n")
			say("Worth keeping", "--send", "--kind", "KIND", "--owner", "NAME")
			b.WriteString(hookNeeds(r) + "\n")
			free("Not worth keeping", "--drop")
			b.WriteString("\n")
		} else {
			b.WriteString("Sort each before you stop, by its weight.\n")
			items(ask.Sort)
			free("Done on the spot", "--done")
			b.WriteString("\n")
			say("Somebody would act or decide differently because of it, so it gets an entry of its own", "--send", "--kind", "KIND", "--owner", "NAME")
			b.WriteString(hookNeeds(r) + ".\n")
			b.WriteString("  Before that, search the project's tools for what it is for, under two or three names; " + brand.Cmd("sort", "--show", ref) + " shows only entries worded like it. " +
				"If one is for that already, add to it. If it is part of a larger one, say so with --part-of PLACE.\n")
			if r.Details == rules.DetailsQuiet {
				say("A smaller detail, and whatever you are in doubt about", "--under", "PLACE")
				b.WriteString(" puts one line under the larger item it belongs to (an address, or a document)\n")
				free("Said already where its reader will meet it, or only a status", "--drop")
			} else {
				free("A smaller detail, or said already, or only a status", "--drop")
			}
			b.WriteString(". Name in your reply what you dropped.\n")
			b.WriteString("What a person decided or asked for is not yours alone to lower or drop: ask them.\n")
		}
		b.WriteString(hookHomes(r, ask))
		b.WriteString(hookAsksFirst(r, ask))
		b.WriteString(brand.Cmd("sort") + " lists them with their reasons and the kinds there are.\n")
	}
	if n := len(ask.Waiting); n > 0 {
		b.WriteString(fmt.Sprintf("This session noted %s for a person. Put %s to them in your reply; %s in the buffer until a person answers.\n",
			plural(n, "question", "questions"), one(n, "it", "them"), one(n, "it stays", "they stay")))
		items(ask.Waiting)
	}
	if n := len(ask.Proposed); n > 0 {
		b.WriteString(fmt.Sprintf("This session prepared %s for a person's yes. Unless your reply did it already, put %s to them by number and title, with where %s.\n",
			plural(n, "item", "items"), one(n, "it", "them"), one(n, "it goes", "each goes")))
		items(ask.Proposed)
		b.WriteString("Pass their word on: " + sayYes(ask.Proposed[0].Ref) + ". Several ids can stand in one command.\n")
	}
	b.WriteString("You are asked about these items once. What is still unsorted shows in the next session's brief.")
	return b.String()
}

// hookNeeds names the kinds that a send has to say more about.
func hookNeeds(r *rules.Rules) string {
	var kinds []string
	for _, k := range r.Kinds {
		if k.NeedsDoneWhen() {
			kinds = append(kinds, k.Name)
		}
	}
	if len(kinds) == 0 {
		return ""
	}
	return " (" + strings.Join(kinds, ", ") + ": also --done-when TEXT)"
}

// hookAsksFirst says for which kinds a send only prepares the item, where one of the listed items
// is of such a kind or can still become one.
func hookAsksFirst(r *rules.Rules, ask loop.Ask) string {
	kinds := r.AsksFirst()
	concerned := false
	for _, e := range ask.Sort {
		k, ok := r.Kind(e.Kind)
		concerned = concerned || e.Approved == "" && (!ok || k.AskFirst)
	}
	if len(kinds) == 0 || !concerned {
		return ""
	}
	return "A person is asked first here (" + cut(strings.Join(kinds, ", "), 200) + "): for these, write " + brand.Cmd("sort", "--ask", "ID") + " in place of ID --send, which only prepares the item. " +
		"Put what you prepared to them in your reply, by number and title, with where it goes, and pass their word on: " + sayYes("ID", "ID") + ".\n"
}

// hookStopKinds is how many kinds the question names the home of.
const hookStopKinds = 4

// hookHomes says where the kinds of the listed items go, and what to put to the person where
// that is not chosen yet.
func hookHomes(r *rules.Rules, ask loop.Ask) string {
	var b strings.Builder
	var goes []string
	seen := map[string]bool{}
	for _, e := range ask.Sort {
		k, ok := r.Kind(e.Kind)
		if !ok || seen[k.Name] || k.Home == rules.HomeUndecided {
			continue
		}
		seen[k.Name] = true
		if len(goes) < hookStopKinds {
			goes = append(goes, k.Name+": "+loopGoes(k))
		}
	}
	if len(goes) > 0 {
		b.WriteString("Where it goes: " + strings.Join(goes, "; ") + "\n")
	}
	for _, u := range ask.Undecided {
		b.WriteString("Nobody has chosen yet where " + u.Words + " go; until then they stay in the buffer.\n" + loopAsk(u))
	}
	return b.String()
}

// hookRun runs the hook's operation as the session the harness named and returns its
// typed result: *api.PrimeResult for session-start (the result its text is rendered
// from), *api.SessionEndResult for session-end.
//
// detached says that the error is the refusal of a repository the backlog is not
// attached to (project.Admit). That is decided when the client is opened, before any
// operation, and nothing else refuses there: the operations' own refusals come later.
func hookRun(ctx context.Context, c *Context, cfg *project.Config, event, harness string, in hookInput) (res any, detached bool, err error) {
	session, err := hookSession(in.SessionID)
	if err != nil {
		return nil, false, err
	}
	// Identity comes from the flag and from stdin, not from the environment the
	// configuration was resolved with: hook processes do not reliably carry it.
	cfg.Meta = api.Meta{Actor: harness, Kind: api.KindAgent, Session: session}
	cl, err := c.Client(cfg)
	if err != nil {
		return nil, api.AsError(err).Code == api.CodeRefused, err
	}

	if event == hookEnd {
		var res api.SessionEndResult
		if err := cl.Call(ctx, api.OpSessionEnd, api.SessionEndArgs{Reason: strings.TrimSpace(in.Reason)}, &res); err != nil {
			return nil, false, err
		}
		return &res, false, nil
	}

	var start api.PrimeResult
	args := api.SessionStartArgs{Source: strings.TrimSpace(in.Source), MaxTokens: hookTokens}
	if err := cl.Call(ctx, api.OpSessionStart, args, &start); err != nil {
		return nil, false, err
	}
	if start.Now.IsZero() {
		start.Now = c.Now()
	}
	return &start, false, nil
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

// hookViews are the forms of the briefing that session-start tries, from everything the
// core returned down to the least that still names every task the session answers for.
// The steps follow the core's own order of cuts (lessons, then the queue beyond three,
// then questions beyond one, then the bodies of notes) and then go on past it.
func hookViews() []primeView {
	views := []primeView{
		primeFull(""),
		{lessons: 0, ready: -1, questions: -1},
		{lessons: 0, ready: 3, questions: -1},
		{lessons: 0, ready: 3, questions: 1},
		{lessons: 0, ready: 3, questions: 1, note: 300},
		{lessons: 0, ready: 3, questions: 1, note: 120, title: 60},
		{lessons: 0, ready: 1, questions: 0, note: 80, title: 40},
		{lessons: 0, ready: 0, questions: 0, note: -1, title: 40},
		{lessons: 0, ready: 0, questions: 0, note: -1, title: 40, ids: 20},
	}
	for i := range views {
		// The command has no size to stay under, only the core's budget.
		views[i].more = brand.Cmd("prime")
		views[i].reduced = i > 0
	}
	return views
}

// hookPrimeText is the briefing as session-start prints it: the largest view that
// stays under hookMaxChars characters. loop says that the repository is on the loop.
func hookPrimeText(res api.PrimeResult, loop bool) string {
	for _, v := range hookViews() {
		v.loop = loop
		if text := primeText(res, v); utf8.RuneCountInString(text) < hookMaxChars {
			return text
		}
	}
	// The last view lists at most a few dozen ids on fixed lines, so this is reached
	// only with ids far longer than the tool issues. The limit holds even then.
	return fmt.Sprintf("%s\nthe state does not fit %d characters (%s prints it)\n",
		cut(primeHeader(res), 200), hookMaxChars, brand.Cmd("prime"))
}

// hookUnavailable is the one line session-start prints when the project resolved but
// its backlog could not be read: a fact and its reason, no advice.
//
// One reason comes with its way out: the backlog is not attached to the repository the
// session works in (detached). Nothing of the backlog is shown there, and the line is
// all the session learns of why. The way out is a person's step and is worded as one,
// so that a session hands it on.
func hookUnavailable(err error, detached bool) string {
	e := api.AsError(err)
	reason := cut(readPlain(e.Message), hookReasonChars)
	if detached && len(e.Hints) > 0 {
		reason += ": " + cut(readPlain(e.Hints[0]), hookReasonChars)
	}
	return fmt.Sprintf("%s backlog state unavailable: %s\n", brand.Title, reason)
}

// hookPrint writes what the hook has to say straight to stdout, past the buffer every
// other command prints through: a failed flush of that buffer would become a non-zero
// exit, and a hook must exit 0 even when nobody reads it.
func hookPrint(c *Context, text string) {
	if text != "" {
		io.WriteString(c.app.Stdout, text)
	}
}
