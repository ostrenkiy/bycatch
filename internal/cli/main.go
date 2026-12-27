package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/clock"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Version is the binary's version. The linker sets it (see the Makefile); a binary
// built any other way says "dev".
var Version = "dev"

// Main runs one command line and returns the process exit code. args are the arguments
// after the program name and env is the environment as os.Environ returns it.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer, env []string) int {
	// The first interrupt asks the command to stop cleanly (the server finishes its
	// requests and closes its stores); after that the default applies again, so a
	// second one ends the process at once.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)

	app := &App{Args: args, Stdin: stdin, Stdout: stdout, Stderr: stderr, Env: project.EnvFrom(env)}
	return app.Run(ctx)
}

// ClientFactory opens the client for a configuration.
type ClientFactory func(cfg *project.Config) (client.Client, error)

// App is one invocation with everything it depends on spelt out. Main fills it from the
// process; tests fill it with fakes.
type App struct {
	Args   []string
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Env    project.Env

	// Dir is the working directory; empty means the process's own.
	Dir string

	// Client opens the client a command uses; nil means the real one, for the
	// server the configuration names.
	Client ClientFactory

	// Clock is where "now" comes from; nil means the clock the environment selects.
	Clock clock.Clock

	// Host says what identity needs to know about the machine; nil means detect it.
	Host *project.Host

	// Homes gives the adapters a repository on the loop sends its leftovers to; nil
	// means the real ones (those of the list, package homes).
	Homes func(r *rules.Rules) loop.Homes

	// Browse opens a page in the person's browser and reports whether it could; nil means the
	// real one.
	Browse func(page string) bool

	// CodexHooks is what Codex says about the hooks it knows in a directory; nil means ask it.
	CodexHooks func(ctx context.Context, dir string) (json.RawMessage, error)

	// System is the operating system as Go names it; empty means the one this runs on.
	System string

	// Has says whether a program that a home works through is on PATH, and Interactive
	// whether a person can be asked something; nil means find out.
	Has         func(program string) bool
	Interactive func() bool

	// Started is the program that a shell finds under our name, and what it says its version is;
	// nil means look and ask it.
	Started func(ctx context.Context) (path, version string, err error)

	// Newest asks the download page for the newest version; nil means the real one.
	Newest func(ctx context.Context) (string, error)

	// Screen is the width of the terminal that stdout is, or 0 where it is none; nil means
	// find out.
	Screen func() int

	// Zone is the time zone a calendar day is taken in, for the date on an item that
	// is sent home; nil means the machine's own.
	Zone *time.Location

	// whole is set in the App a command sees (forCommand): the invocation as Main or a
	// test made it, with the process's own streams.
	whole *App
}

// forCommand returns the App as a command reaches it through its Context: the same
// invocation, except that Stdout and Stderr are writers of out, the ones the Context
// carries itself. A command file therefore holds no handle to the process's own
// streams, and nothing it prints, by whatever route, goes around the sanitizer or the
// --json switch.
func (a *App) forCommand(out *output, stderr io.Writer) *App {
	view := *a
	view.Stdout, view.Stderr, view.whole = out.direct(), stderr, a
	return &view
}

func (a *App) clock() clock.Clock {
	if a.whole != nil {
		return a.whole.clock()
	}
	if a.Clock == nil {
		a.Clock = project.Clock(a.Env)
	}
	return a.Clock
}

// checkClock reads the test clock once before anything else does. The seam's own way
// of failing is a panic, which is right for a core that must not fall back to the wall
// clock; here it becomes an error that says which file and what to do.
func (a *App) checkClock() (e *api.Error) {
	path := a.Env.Get(project.EnvClockFile)
	if a.Clock != nil || path == "" {
		return nil
	}
	defer func() {
		if v := recover(); v != nil {
			e = api.Errorf(api.CodeUsage, "the test clock cannot be read: %v", v).
				Hint("write unix seconds into %s, or unset %s to use the real clock", path, project.EnvClockFile)
		}
	}()
	a.clock().Now()
	return nil
}

func (a *App) host() project.Host {
	if a.whole != nil {
		// Whether a person sits at the terminal is a fact about the real streams, not
		// about the writers a command is given in their place.
		return a.whole.host()
	}
	if a.Host == nil {
		h := project.DetectHost(a.Stdin, a.Stderr)
		a.Host = &h
	}
	return *a.Host
}

// line makes the client and asks nobody whether the repository may use it. That is for the
// check alone, which has looked itself (project.WouldAllow); everybody else uses newClient.
func (a *App) line(cfg *project.Config) (client.Client, error) {
	if a.Client != nil {
		return a.Client(cfg)
	}
	return client.New(client.Config{
		Project: cfg.Project,
		Meta:    cfg.Meta,
		Server:  cfg.Server,
		Token:   cfg.Token,
		People:  cfg.People,
	})
}

func (a *App) newClient(cfg *project.Config) (client.Client, error) {
	cl, err := a.line(cfg)
	if err != nil || a.Client != nil {
		return cl, err
	}
	// A project is used only from a repository that belongs to it. A client is opened right before
	// its first operation, so this is the last thing that happens before that, for every command
	// and for the hooks. A project that the environment named is held to it inside a git repository and
	// not outside one. The token of a server does not answer this: it is in the environment
	// of every session, whichever repository that is in.
	if err := cfg.Allowed(); err != nil {
		cl.Close()
		return nil, err
	}
	return cl, nil
}

// Run executes the command line and returns the exit code.
func (a *App) Run(ctx context.Context) (code int) {
	out := newOutput(a.Stdout)
	stderr := out.behind(a.Stderr)
	// --json decides how even an early failure is reported, so look for it before
	// anything can fail.
	out.setJSON(wantsJSON(a.Args))

	var cmd *Command
	defer func() {
		// A panic is a bug, but the caller still gets an error it can read and a
		// non-zero exit instead of a stack trace in its context.
		if v := recover(); v != nil {
			e := api.Errorf(api.CodeInternal, "%s failed unexpectedly: %v", brand.Title, v).
				Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
			if a.Env.Get(brand.Env("DEBUG")) != "" {
				fmt.Fprintf(stderr, "%s\n", debug.Stack())
			}
			code = a.fail(out, stderr, cmd, e)
		}
		// Output that cannot be written is a failure, not a silent success: except for
		// a command that must never fail its caller, whose reader may simply be gone.
		if err := out.flush(); err != nil && code == api.ExitOK && (cmd == nil || !cmd.NeverFail) {
			fmt.Fprintf(stderr, "error: cannot write the output: %v\n", err)
			code = api.ExitFailure
		}
	}()

	// The command is found before anything else can fail, so that what it promises its
	// caller holds for the failures below too: a hook exits 0 even when its working
	// directory is gone.
	name, rest, e := a.route(ctx)
	if e != nil {
		return a.fail(out, stderr, nil, e)
	}
	if name == "" {
		return a.help(out, "", rootHelp())
	}
	cmd = registry[name]

	if a.Dir == "" {
		dir, err := os.Getwd()
		if err != nil {
			return a.fail(out, stderr, cmd, api.Errorf(api.CodeInternal, "cannot tell the working directory: %v", err).
				Hint("change to a directory that exists and run the command again"))
		}
		a.Dir = dir
	}

	if e := a.checkClock(); e != nil {
		return a.fail(out, stderr, cmd, e)
	}
	return a.runCommand(ctx, cmd, rest, out, stderr)
}

// route finds the command in the arguments. An empty name means the root help.
func (a *App) route(ctx context.Context) (name string, rest []string, e *api.Error) {
	// --json is the one flag that makes sense before the command as well: it is the
	// same for all of them, and a caller who starts with it means it.
	args := a.Args
	var lead []string
	for len(args) > 0 && (args[0] == "--"+flagJSON || strings.HasPrefix(args[0], "--"+flagJSON+"=")) {
		lead, args = append(lead, args[0]), args[1:]
	}
	if len(args) == 0 {
		return "", nil, nil
	}
	first := args[0]
	rest = append(append([]string(nil), args[1:]...), lead...)
	switch first {
	case "-h", "--help":
		return "", nil, nil
	case "help":
		// `help add` is `add --help`; plain `help`, or help with flags only, is the root help.
		for _, arg := range rest {
			if !strings.HasPrefix(arg, "-") {
				first, rest = arg, []string{"--" + flagHelp}
				if wantsJSON(a.Args) {
					rest = append(rest, "--"+flagJSON)
				}
				break
			}
		}
		if first == "help" {
			return "", nil, nil
		}
	case "--version":
		first = "version"
	}
	if first == "homes" && homesTested(rest) {
		return "", nil, homesTestGone()
	}
	if registry[first] != nil {
		return first, rest, nil
	}
	if oldCommands[first] != "" {
		return "", nil, a.oldCommand(ctx, first)
	}
	if first == "health" {
		return "", nil, healthGone()
	}
	if first == "night" {
		return "", nil, nightGone()
	}
	if first == "digest" {
		return "", nil, digestGone()
	}
	if strings.HasPrefix(first, "-") {
		// A flag in front of the command: say what comes first rather than guess.
		for _, arg := range rest {
			if registry[arg] != nil {
				return "", nil, usagef("the command comes first, then its flags: found %s before %s", first, arg).
					Hint("%s", brand.Cmd(arg, "...", first))
			}
		}
		return "", nil, usagef("unknown flag %s before a command", first)
	}
	var names []string
	for _, cmd := range commands() {
		names = append(names, cmd.Name)
	}
	e = usagef("unknown command %s", quote(first))
	if guess := commandGuesses[strings.ToLower(first)]; guess != "" {
		e.Hint("%s", brand.Cmd(guess))
	} else if near := nearest(first, names); near != "" {
		e.Hint("the nearest command is %s", brand.Cmd(near))
	}
	return "", nil, e
}

func (a *App) runCommand(ctx context.Context, cmd *Command, args []string, out *output, stderr io.Writer) int {
	c := &Context{
		Cmd:    cmd,
		Stdout: out.text(),
		Stderr: stderr,
		Stdin:  a.Stdin,
		Env:    a.Env,
		Dir:    a.Dir,
		app:    a.forCommand(out, stderr),
		ctx:    ctx,
		out:    out,
	}
	if c.Stdin == nil {
		c.Stdin = strings.NewReader("")
	}
	defer c.closeClients()
	defer c.closeBuffers()

	f := flagSet(cmd)
	c.flags = f
	p := prepass(args, f)
	out.setJSON(p.json)
	c.JSON = p.json
	if p.help {
		text := commandHelp(cmd)
		if cmd.HelpAlso != nil && !p.json {
			text += cmd.HelpAlso(c)
		}
		return a.help(out, cmd.Name, text)
	}
	if p.err != nil {
		return a.fail(out, stderr, cmd, p.err)
	}
	if err := f.Parse(p.flags); err != nil {
		return a.fail(out, stderr, cmd, flagError(err))
	}
	c.pos = p.pos
	return a.finish(c, out, stderr, cmd.Run(c))
}

// help prints a help text and succeeds. With --json it is still one JSON document.
func (a *App) help(out *output, command, text string) int {
	if jsonSet, _ := out.state(); jsonSet {
		doc := struct {
			Command string `json:"command,omitempty"`
			Help    string `json:"help"`
		}{command, text}
		if err := out.printJSON(doc); err != nil {
			return api.ExitFailure
		}
		return api.ExitOK
	}
	out.writeRaw(text)
	return api.ExitOK
}

// finish turns what a command returned into output and an exit code.
func (a *App) finish(c *Context, out *output, stderr io.Writer, err error) int {
	if err == nil {
		return api.ExitOK
	}
	var exit *exitError
	if errors.As(err, &exit) {
		if c.Cmd.NeverFail {
			return api.ExitOK
		}
		return exit.code
	}
	// An error from resolving the configuration is about the environment or the
	// project file, not about how the command was typed.
	fromConfig := c.cfgErr != nil && err == c.cfgErr
	return a.report(out, stderr, c.Cmd, api.AsError(err), !fromConfig)
}

// fail reports an error and returns its exit code.
//
// Text mode: "error: …" and one "try: …" line per hint, on stderr. With --json the
// error is the one document on stdout; if the command had already printed its result,
// the error goes to stderr instead, so stdout still holds exactly one document.
func (a *App) fail(out *output, stderr io.Writer, cmd *Command, e *api.Error) int {
	return a.report(out, stderr, cmd, e, true)
}

// report is fail with the choice of whether a usage error points at the command's help.
func (a *App) report(out *output, stderr io.Writer, cmd *Command, e *api.Error, helpful bool) int {
	if e.Code == api.CodeInternal && project.InCodexSandbox(a.Env) {
		e = sandboxed(e, cmd, cmp.Or(a.System, runtime.GOOS))
	}
	e = complete(e, cmd, helpful)
	if cmd != nil && cmd.NeverFail {
		// The harness session goes on: with --json the error is still the one
		// document on stdout, otherwise one factual line goes to stderr.
		if jsonSet, printed := out.state(); jsonSet && !printed {
			if err := out.printJSON(api.Response{Error: e}); err == nil {
				return api.ExitOK
			}
		}
		fmt.Fprintf(stderr, "%s %s: %s\n", brand.Name, cmd.Name, oneLine(e.Message))
		return api.ExitOK
	}
	if jsonSet, printed := out.state(); jsonSet && !printed {
		if err := out.printJSON(api.Response{Error: e}); err == nil {
			return e.Code.ExitCode()
		}
	}
	writeError(stderr, e)
	return e.Code.ExitCode()
}

// sandboxed gives an error that Codex's sandbox most likely caused the one way out there
// is, in place of hints that lead a session to look for a fault in its paths. A command
// that is joined with another one is named, because the rules that let the everyday
// commands out hold only for a command that stands alone.
//
// On Windows Codex reads a command by a small grammar of its own, and holds one back that it can't
// read, whatever the rules say. A value that begins with a digit, such as a day, is one of these.
// See docs/decisions/2026-12-26-values-stand-in-quotes.md.
func sandboxed(e *api.Error, cmd *Command, system string) *api.Error {
	name := "COMMAND"
	if cmd != nil {
		name = cmd.Name
	}
	out := *e
	out.Hints = []string{fmt.Sprintf("Codex ran this inside its sandbox, which keeps %s from the inbox: ask for approval to run `%s` outside the sandbox, as a command of its own and not joined with others",
		brand.Title, brand.Cmd(name, "..."))}
	if system == "windows" {
		out.Hints = append([]string{"write it in the plain form that Codex lets run without asking: every value in quotes, a day and an id too, and in the values no $, no backtick, and only the plain signs ' and - for quotes and dashes"}, out.Hints...)
	}
	return &out
}

// wantsJSON reports whether the arguments ask for JSON. It is the cheap look taken
// before parsing, so that a failure to parse is itself reported in the right form;
// what follows a bare -- is text, not flags.
func wantsJSON(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case "--json", "--json=true":
			return true
		}
	}
	return false
}
