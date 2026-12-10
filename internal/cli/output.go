package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// output owns stdout for one invocation. It exists to keep two promises: with --json,
// stdout carries exactly one JSON document and nothing else; and whatever reaches
// stderr appears after the stdout text that was written before it.
//
// It is safe for concurrent use: a serving command logs from its request goroutines
// while the command's own goroutine prints.
type output struct {
	mu      sync.Mutex
	w       *bufio.Writer
	jsonSet bool // --json: text is discarded, one document is allowed
	printed bool // the JSON document has been written
}

func newOutput(w io.Writer) *output { return &output{w: bufio.NewWriter(w)} }

// text is the writer commands see as Stdout.
func (o *output) text() io.Writer { return textWriter{o} }

type textWriter struct{ o *output }

func (t textWriter) Write(p []byte) (int, error) {
	t.o.mu.Lock()
	defer t.o.mu.Unlock()
	if t.o.jsonSet {
		return len(p), nil
	}
	return t.o.w.Write(p)
}

// behind wraps stderr so that pending stdout text goes out first.
func (o *output) behind(stderr io.Writer) io.Writer { return orderedWriter{o: o, w: stderr} }

type orderedWriter struct {
	o *output
	w io.Writer
}

func (s orderedWriter) Write(p []byte) (int, error) {
	s.o.mu.Lock()
	defer s.o.mu.Unlock()
	s.o.w.Flush()
	return s.w.Write(p)
}

func (o *output) flush() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.w.Flush()
}

// setJSON switches the --json promise on or off; it is decided once the arguments are
// parsed.
func (o *output) setJSON(on bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.jsonSet = on
}

// state reports whether --json is on and whether its document has been printed.
func (o *output) state() (jsonSet, printed bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.jsonSet, o.printed
}

// writeRaw writes help text, which is not a command's text output: it bypasses the
// --json switch because the caller has already decided the form.
func (o *output) writeRaw(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	io.WriteString(o.w, s)
}

// printJSON writes the one document. A second one is a bug in the command, and is
// refused rather than printed, because a reader of --json parses stdout as a whole.
func (o *output) printJSON(v any) error {
	b, err := encodeJSON(v, "")
	if err != nil {
		return api.Errorf(api.CodeInternal, "cannot encode the result: %v", err).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Name)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.printed {
		return api.Errorf(api.CodeInternal, "a second JSON document was about to be printed").
			Hint("this is a bug in %s: report it with the command that caused it", brand.Name)
	}
	o.printed = true
	o.w.Write(b)
	return nil
}

// encodeJSON renders v on one line, or indented when indent is set, with a final
// newline. HTML escaping is off: the readers are terminals and agents, and "<" in a
// title should read as "<".
func encodeJSON(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------------------------------------------------------------------------------------
// Exit codes and errors
// ---------------------------------------------------------------------------------------

// exitError ends the command with an exit code and prints nothing: the command has
// already said what there is to say.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit %d", e.code) }

// Exit returns an error that makes the process exit with code without an error message.
// `groom --check` uses it: findings are its result, printed as usual, and the exit code
// alone says there were some.
func Exit(code int) error { return &exitError{code: code} }

// usagef builds a usage error.
func usagef(format string, args ...any) *api.Error {
	return api.Errorf(api.CodeUsage, format, args...)
}

// complete makes sure an error tells the reader what to do next. Errors from the core
// bring their own hints; this is the net under everything else.
//
// A usage error also ends with where the command explains itself, unless it is about
// the configuration (helpful false): a bad variable is not fixed by reading the
// command's help.
func complete(e *api.Error, cmd *Command, helpful bool) *api.Error {
	usage := e.Code == api.CodeUsage && helpful
	if len(e.Hints) > 0 && !usage {
		return e
	}
	out := *e
	out.Hints = append([]string(nil), e.Hints...)
	add := func(h string) {
		for _, have := range out.Hints {
			if have == h {
				return
			}
		}
		out.Hints = append(out.Hints, h)
	}
	help := brand.Cmd("--help")
	if cmd != nil {
		help = helpHint(cmd)
	}
	switch e.Code {
	case api.CodeUnavailable:
		add("try again in a moment")
	case api.CodeUnauthorized:
		add("check the token the server expects")
	case api.CodeInternal:
		add(fmt.Sprintf("this looks like a bug in %s: report it with the command that caused it", brand.Name))
	default:
		add(help)
	}
	return &out
}

// writeError prints an error the way every command's errors read:
//
//	error: <message>
//	  try: <hint>
//	  try: <hint>
//
// A candidates error has its own shape, because its body is the list of likely matches.
func writeError(w io.Writer, e *api.Error, now time.Time) {
	if e.Code == api.CodeCandidates && len(e.Candidates) > 0 {
		writeCandidates(w, e, now)
		return
	}
	fmt.Fprintf(w, "error: %s\n", e.Message)
	writeHints(w, e.Hints)
}

// writeHints prints one "try:" line per hint.
func writeHints(w io.Writer, hints []string) {
	for _, h := range hints {
		fmt.Fprintf(w, "  try: %s\n", h)
	}
}

// writeCandidates prints the answer of `add` when it created nothing:
//
//	? likely match, nothing created yet
//	  T-41 open "Fix flaky login test"
//	       filed 2h ago by claude-code, session a3f2
//	  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
//	       if it is back: tq reopen T-38 --because "..."
//	  choose: rerun with --dup-of T-41 | --related T-41 | --new
//
// The last line stands in for the hints: it names the three ways on, with the id of the
// best match that a report can still be folded into.
func writeCandidates(w io.Writer, e *api.Error, now time.Time) {
	const under = "       " // the second line of a match sits under its status
	fmt.Fprintf(w, "? %s\n", e.Message)
	target := ""
	for _, c := range e.Candidates {
		switch c.Status {
		case api.StatusDone:
			fmt.Fprintf(w, "  %s done%s %s", c.ID, closedAgo(c, now), title(c.Title))
			if c.Outcome != "" {
				fmt.Fprintf(w, " — outcome: %s", oneLine(c.Outcome))
			}
			fmt.Fprintf(w, "\n%sif it is back: %s\n", under, brand.Cmd("reopen", c.ID, "--because", `"..."`))
		case api.StatusCanceled:
			fmt.Fprintf(w, "  %s canceled%s %s", c.ID, closedAgo(c, now), title(c.Title))
			if c.Reason != "" {
				fmt.Fprintf(w, " — reason: %s", oneLine(c.Reason))
			}
			fmt.Fprintln(w)
		default:
			fmt.Fprintf(w, "  %s %s %s\n", c.ID, c.Status, title(c.Title))
			filed := "filed " + ago(now, c.FiledAt)
			if c.Actor != "" {
				filed += " by " + c.Actor
			}
			if c.Session != "" {
				filed += ", session " + shortSession(c.Session)
			}
			fmt.Fprintf(w, "%s%s\n", under, filed)
		}
		// A report cannot be folded into a canceled task, so the first match that is
		// live or done is the one the choices name.
		if target == "" && c.Status != api.StatusCanceled {
			target = c.ID
		}
	}
	choices := []string{"--new"}
	if target != "" {
		choices = []string{"--dup-of " + target, "--related " + target, "--new"}
	}
	fmt.Fprintf(w, "  choose: rerun with %s\n", strings.Join(choices, " | "))
}

func closedAgo(c api.Candidate, now time.Time) string {
	if c.ClosedAt == nil {
		return ""
	}
	return " " + ago(now, *c.ClosedAt)
}
