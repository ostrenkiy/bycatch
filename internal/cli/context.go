package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/client"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Context is one invocation of one command: its arguments, its streams, and lazy access
// to the project configuration and the client.
//
// Reading arguments never returns an error. The first problem is remembered instead and
// comes out of Err, which Call checks before it runs anything; a command therefore reads
// what it needs in a row and cannot run an operation on arguments that did not parse.
type Context struct {
	Cmd *Command

	// JSON says --json was given: the command prints its result with PrintJSON and
	// nothing else reaches stdout.
	JSON bool

	// Stdout takes the text output. With --json it discards what is written, so text
	// can never get into the one JSON document; use PrintJSON for that.
	Stdout io.Writer

	// Stderr takes diagnostics that are not the error itself (the framework prints
	// errors). What was written to Stdout before is flushed first, to keep the order.
	//
	// Both writers print text as data: a control character, a bidi control or another
	// invisible character comes out in escaped form, whoever wrote it into the text
	// (see sanitize.go). There is no writer that does not.
	Stderr io.Writer

	// Stdin is the raw input stream. Text arguments given as "-" read it through the
	// accessors below; a command that takes a document on stdin (the harness hook)
	// reads it directly.
	Stdin io.Reader

	// Env is the environment and Dir the working directory of the invocation. Use
	// these, never the process's own, so that tests can fake both.
	Env project.Env
	Dir string

	app   *App
	ctx   context.Context
	flags *pflag.FlagSet
	out   *output

	pos  []string // positional arguments
	next int      // index of the first positional not yet consumed
	args *Args
	err  *api.Error // the first argument problem

	stdinUsed string // what consumed stdin, or ""

	now     time.Time
	cfg     *project.Config
	cfgErr  error
	cfgDone bool
	client  client.Client
	opened  []client.Client
	buffers []buffer.Buffer // the buffers of leftovers the command opened (loop.go)
}

// Context returns the invocation's context. It ends when the process is told to stop.
func (c *Context) Context() context.Context { return c.ctx }

// Now is the time of this invocation, read once from the clock seam, so that every
// relative time in one output agrees.
func (c *Context) Now() time.Time {
	if c.now.IsZero() {
		c.now = c.app.clock().Now().UTC()
	}
	return c.now
}

// Path resolves a file name given on the command line against the working directory.
func (c *Context) Path(name string) string {
	if filepath.IsAbs(name) {
		return filepath.Clean(name)
	}
	return filepath.Join(c.Dir, name)
}

// ---------------------------------------------------------------------------------------
// Flags
// ---------------------------------------------------------------------------------------

// flag finds a flag by name. Asking for a flag the command never declared is a mistake
// in the command, not in the user's input.
func (c *Context) flag(name string) *pflag.Flag {
	def := c.flags.Lookup(name)
	if def == nil {
		panic(fmt.Sprintf("cli: command %q reads flag --%s, which it does not declare", c.Cmd.Name, name))
	}
	return def
}

// Has reports whether the flag was given on the command line.
func (c *Context) Has(name string) bool { return c.flag(name).Changed }

// Bool returns a switch.
func (c *Context) Bool(name string) bool {
	v, err := c.flags.GetBool(name)
	c.mustGet(name, err)
	return v
}

// Str returns a string flag as given.
func (c *Context) Str(name string) string {
	v, err := c.flags.GetString(name)
	c.mustGet(name, err)
	return v
}

// Strs returns every value of a repeatable (StringArray) flag, exactly as given and in
// the order given, or nil when it was not given. The values are read through
// pflag.SliceValue.GetSlice: GetStringArray would encode them as one CSV line and decode
// them again, and on the way a single empty value would become no value at all. An empty
// value is a usage error instead, because `--label ""` is almost always a shell variable
// that was never set, and taking it as "not given" would quietly do something else.
func (c *Context) Strs(name string) []string {
	list, ok := c.flag(name).Value.(pflag.SliceValue)
	if !ok {
		panic(fmt.Sprintf("cli: command %q reads flag --%s as a list, but it is not repeatable", c.Cmd.Name, name))
	}
	values := list.GetSlice()
	for _, v := range values {
		if strings.TrimSpace(v) == "" {
			c.Fail(api.Errorf(api.CodeUsage, "--%s is empty", name).
				Hint("give --%s a value, or leave the flag out", name))
			return nil
		}
	}
	if len(values) == 0 {
		return nil
	}
	return values
}

// Int returns an integer flag.
func (c *Context) Int(name string) int {
	v, err := c.flags.GetInt(name)
	c.mustGet(name, err)
	return v
}

// Ints returns every value of a repeatable integer (IntSlice) flag, or nil.
func (c *Context) Ints(name string) []int {
	v, err := c.flags.GetIntSlice(name)
	c.mustGet(name, err)
	if len(v) == 0 {
		return nil
	}
	return v
}

// Count returns an integer flag that may not be negative, such as --limit.
func (c *Context) Count(name string) int {
	v := c.Int(name)
	if v < 0 {
		c.Fail(api.Errorf(api.CodeUsage, "--%s cannot be negative, got %d", name, v))
		return 0
	}
	return v
}

// Text returns a string flag that holds free text; a lone "-" reads the text from stdin.
func (c *Context) Text(name string) string {
	v := c.Str(name)
	if v == "-" {
		return c.stdinText("--" + name)
	}
	return v
}

// ID returns a flag that holds an id, in canonical form ("T-41" for t41, or for 41 when
// prefix says which kind is meant). It returns "" when the flag was not given.
func (c *Context) ID(name string, prefix byte) string {
	v := c.Str(name)
	if !c.Has(name) {
		return ""
	}
	return c.canonicalID(v, prefix, "--"+name)
}

// IDs is ID for a repeatable flag.
func (c *Context) IDs(name string, prefix byte) []string {
	var out []string
	for _, v := range c.Strs(name) {
		out = append(out, c.canonicalID(v, prefix, "--"+name))
	}
	return out
}

// Duration returns a flag that holds a duration in Go syntax or with d for days. It
// returns 0 when the flag was not given.
func (c *Context) Duration(name string) time.Duration {
	v := c.Str(name)
	if !c.Has(name) {
		return 0
	}
	d, err := project.ParseDuration(v)
	if err != nil {
		e := api.AsError(err)
		e.Message = "--" + name + ": " + e.Message
		c.Fail(e)
		return 0
	}
	return d
}

func (c *Context) mustGet(name string, err error) {
	if err != nil {
		panic(fmt.Sprintf("cli: command %q reads flag --%s with the wrong type: %v", c.Cmd.Name, name, err))
	}
}

// canonicalID parses an id and formats it the one way results print it.
func (c *Context) canonicalID(s string, prefix byte, where string) string {
	p, n, err := api.ParseID(s, prefix)
	if err != nil {
		e := api.AsError(err)
		if where != "" {
			e.Message = where + ": " + e.Message
		}
		c.Fail(e)
		return ""
	}
	return string(p) + "-" + strconv.FormatInt(n, 10)
}

// ---------------------------------------------------------------------------------------
// Positional arguments
// ---------------------------------------------------------------------------------------

// Args is a cursor over the positional arguments. Each method takes the next one; Err
// (and so Call) fails when any are left over.
type Args struct{ c *Context }

// Args returns the cursor. Every call returns the same one.
func (c *Context) Args() *Args {
	if c.args == nil {
		c.args = &Args{c: c}
	}
	return c.args
}

// More reports whether an argument is left.
func (a *Args) More() bool { return a.c.next < len(a.c.pos) }

func (a *Args) take() string {
	v := a.c.pos[a.c.next]
	a.c.next++
	return v
}

// ID takes a required id of one kind and returns it in canonical form. A bare number is
// accepted because the kind is known.
func (a *Args) ID(prefix byte) string {
	if !a.More() {
		a.c.Fail(api.Errorf(api.CodeUsage, "missing %s id", idNoun(prefix)))
		return ""
	}
	return a.c.canonicalID(a.take(), prefix, "")
}

// AnyID takes a required id of any kind (T-, Q- or L-), as `show` does.
func (a *Args) AnyID() string {
	if !a.More() {
		a.c.Fail(api.Errorf(api.CodeUsage, "missing id").
			Hint("ids look like T-41 (task), Q-7 (question) or L-3 (lesson)"))
		return ""
	}
	return a.c.canonicalID(a.take(), 0, "")
}

// OptID takes the id of a `[T] TEXT` command when one is there: the next argument if it
// has the shape of an id, or if it is a bare number with more arguments after it. It
// returns "" and takes nothing otherwise, leaving the argument to be the text.
func (a *Args) OptID(prefix byte) string {
	if !a.More() {
		return ""
	}
	next := a.c.pos[a.c.next]
	bare := isNumber(next) && a.c.next+1 < len(a.c.pos)
	if !api.LooksLikeID(next) && !bare {
		return ""
	}
	return a.c.canonicalID(a.take(), prefix, "")
}

// Text takes a required text argument; a lone "-" reads it from stdin. what names the
// argument in the error, as the help spells it ("text", "title", "SQL").
func (a *Args) Text(what string) string {
	if !a.More() {
		e := api.Errorf(api.CodeUsage, "missing %s", what)
		// The usual way to get here: the only argument was read as the id.
		if a.c.next == 1 && len(a.c.pos) == 1 && api.LooksLikeID(a.c.pos[0]) {
			e.Hint("%s was read as the id; add the %s after it, in quotes", a.c.pos[0], what)
		}
		a.c.Fail(e)
		return ""
	}
	v := a.take()
	if v == "-" {
		return a.c.stdinText(what)
	}
	if strings.TrimSpace(v) == "" {
		a.c.Fail(api.Errorf(api.CodeUsage, "the %s is empty", what))
		return ""
	}
	return v
}

// OptText takes a text argument when one is there; "" otherwise.
func (a *Args) OptText(what string) string {
	if !a.More() {
		return ""
	}
	return a.Text(what)
}

// Word takes a required argument that has to be one of a few fixed words.
func (a *Args) Word(what string, allowed ...string) string {
	choice := strings.Join(allowed, " or ")
	if !a.More() {
		a.c.Fail(api.Errorf(api.CodeUsage, "missing %s: %s", what, choice))
		return ""
	}
	v := a.take()
	for _, w := range allowed {
		if v == w {
			return v
		}
	}
	a.c.Fail(api.Errorf(api.CodeUsage, "unknown %s %q: want %s", what, v, choice))
	return ""
}

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func idNoun(prefix byte) string {
	switch prefix {
	case api.PrefixQuestion:
		return "question"
	case api.PrefixLesson:
		return "lesson"
	default:
		return "task"
	}
}

// ---------------------------------------------------------------------------------------
// Problems with the arguments
// ---------------------------------------------------------------------------------------

// Fail records a problem with the arguments. Only the first one is kept: later ones are
// usually its consequences.
func (c *Context) Fail(err error) {
	if c.err == nil && err != nil {
		c.err = api.AsError(err)
	}
}

// Err returns the first problem with the arguments, or an error for arguments nobody
// took. A command that runs no operation checks it before it does anything; Call checks
// it by itself.
func (c *Context) Err() error {
	if c.err != nil {
		return c.err
	}
	if c.next < len(c.pos) {
		return c.unexpected(c.pos[c.next])
	}
	return nil
}

// unexpected explains a left-over argument. The two usual causes get their own hint:
// text that was not quoted, and a flag written with one dash.
func (c *Context) unexpected(arg string) *api.Error {
	e := api.Errorf(api.CodeUsage, "unexpected argument %s", quote(arg))
	if name, ok := strings.CutPrefix(arg, "-"); ok && !strings.HasPrefix(name, "-") {
		name, _, _ = strings.Cut(name, "=")
		if name != "" && c.flags.Lookup(name) != nil {
			return e.Hint("flags take two dashes: --%s", name)
		}
	}
	if c.next > 0 {
		e.Hint("text with spaces has to arrive as one argument: put it in quotes")
	}
	return e
}

// ---------------------------------------------------------------------------------------
// Stdin
// ---------------------------------------------------------------------------------------

// stdinText reads the whole of stdin as the value of one text argument. Line endings
// are normalised, blank space around the text is dropped and bytes that are not UTF-8
// are replaced, so that what is stored is what every later reader can print.
func (c *Context) stdinText(what string) string {
	if c.stdinUsed != "" {
		c.Fail(api.Errorf(api.CodeUsage, "stdin can supply one text only; it was already read for the %s", c.stdinUsed).
			Hint("pass the %s as an argument instead of -", what))
		return ""
	}
	c.stdinUsed = what
	data, err := io.ReadAll(c.Stdin)
	if err != nil {
		c.Fail(api.Errorf(api.CodeUsage, "cannot read the %s from stdin: %v", what, err).
			Hint("pass the %s as an argument instead of -", what))
		return ""
	}
	text := strings.ToValidUTF8(string(data), string(unicode.ReplacementChar))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.TrimSpace(text)
	if text == "" {
		c.Fail(api.Errorf(api.CodeUsage, "stdin is empty: - reads the %s from it", what).
			Hint("pipe the text in, or pass it as an argument instead of -"))
		return ""
	}
	return text
}

// ---------------------------------------------------------------------------------------
// Configuration and the client
// ---------------------------------------------------------------------------------------

// Config resolves the project, the store or server, and who is calling, once.
func (c *Context) Config() (*project.Config, error) {
	if !c.cfgDone {
		c.cfg, c.cfgErr = project.Load(c.Env, c.Dir, c.app.host())
		c.cfgDone = true
	}
	return c.cfg, c.cfgErr
}

// ConfigAt resolves the configuration as if the command had been run in dir. The
// harness hook uses it: it is told the session's directory on stdin, and its own
// working directory may be another checkout.
func (c *Context) ConfigAt(dir string) (*project.Config, error) {
	return project.Load(c.Env, c.Path(dir), c.app.host())
}

// Call runs one operation on the project's backlog: args is an api.*Args value, result
// points to the matching api.*Result. It refuses to run when the arguments did not
// parse or some were left over.
func (c *Context) Call(op string, args, result any) error {
	if err := c.Err(); err != nil {
		return err
	}
	if c.client == nil {
		cfg, err := c.Config()
		if err != nil {
			return err
		}
		if cfg.Derived {
			return noTracker(cfg)
		}
		cl, err := c.Client(cfg)
		if err != nil {
			return err
		}
		c.client = cl
	}
	return c.client.Call(c.ctx, op, args, result)
}

// Client opens a client for a configuration other than the invocation's own: the
// harness hook, which is told its directory and session on stdin. The framework closes
// it when the command returns.
func (c *Context) Client(cfg *project.Config) (client.Client, error) {
	cl, err := c.app.newClient(cfg)
	if err != nil {
		return nil, api.AsError(err)
	}
	c.opened = append(c.opened, cl)
	return cl, nil
}

// closeClients releases every client the command opened.
func (c *Context) closeClients() {
	for _, cl := range c.opened {
		cl.Close()
	}
	c.opened, c.client = nil, nil
}

// ---------------------------------------------------------------------------------------
// Output
// ---------------------------------------------------------------------------------------

// Printf writes text output.
func (c *Context) Printf(format string, args ...any) { fmt.Fprintf(c.Stdout, format, args...) }

// Println writes one line of text output.
func (c *Context) Println(args ...any) { fmt.Fprintln(c.Stdout, args...) }

// PrintJSON writes v as the one JSON document of a --json run.
func (c *Context) PrintJSON(v any) error { return c.out.printJSON(v) }

// Flush sends what was written so far. Only a command that keeps running after its
// first output (serve) needs it.
func (c *Context) Flush() { c.out.sync() }

// Hints prints follow-up suggestions from a result the way errors print theirs.
func (c *Context) Hints(hints []string) { writeHints(c.Stdout, hints) }

// hint for usage errors that have none of their own: where the command explains itself.
func helpHint(cmd *Command) string { return brand.Cmd(cmd.Name, "--help") }
