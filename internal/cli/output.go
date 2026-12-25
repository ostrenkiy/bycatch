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

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// output owns the two output streams of one invocation. Every writer the framework
// hands to a command comes from here, and there is no other way to the streams. It
// exists to keep three promises:
//
//   - with --json, stdout carries exactly one JSON document and nothing else;
//   - whatever reaches stderr appears after the stdout text that was written before it;
//   - stored and remote text is printed as data: everything written to either stream
//     passes a sanitizer (see sanitize.go), and the JSON document passes escapeJSON, so
//     no control, bidi or other invisible character reaches a terminal as itself.
//
// The sanitizer of stdout sits behind the buffer, next to the stream itself: text, help
// and the JSON document all go through it, whichever method wrote them.
//
// It is safe for concurrent use: a serving command logs from its request goroutines
// while the command's own goroutine prints.
type output struct {
	mu      sync.Mutex
	clean   *sanitizer    // the sanitizer in front of stdout itself
	w       *bufio.Writer // the buffer in front of clean; everything for stdout is written to it
	errs    []*sanitizer  // the sanitizers in front of stderr, one per writer handed out by behind
	jsonSet bool          // --json: text is discarded, one document is allowed
	printed bool          // the JSON document has been written
}

func newOutput(w io.Writer) *output {
	clean := newSanitizer(w)
	return &output{clean: clean, w: bufio.NewWriter(clean)}
}

// text is the writer commands see as Stdout.
func (o *output) text() io.Writer { return textWriter{o: o} }

// direct is text for a write that has to leave at once: what a command reaches as the
// stdout of its App. It obeys --json like text, and text that is still buffered goes
// out in front of it.
func (o *output) direct() io.Writer { return textWriter{o: o, unbuffered: true} }

type textWriter struct {
	o          *output
	unbuffered bool
}

func (t textWriter) Write(p []byte) (int, error) {
	t.o.mu.Lock()
	defer t.o.mu.Unlock()
	if t.o.jsonSet {
		return len(p), nil
	}
	n, err := t.o.w.Write(p)
	if err == nil && t.unbuffered {
		err = t.o.w.Flush()
	}
	return n, err
}

// behind wraps stderr so that pending stdout text goes out first, and so that what is
// written to it is sanitised like the text on stdout.
func (o *output) behind(stderr io.Writer) io.Writer {
	clean := newSanitizer(stderr)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.errs = append(o.errs, clean)
	return orderedWriter{o: o, w: clean}
}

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

// flush sends out everything that was written and ends the output: the bytes of a rune
// that was never completed come out now, in escaped form, on either stream. It is
// called once, when the invocation is over.
func (o *output) flush() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	err := o.w.Flush()
	if e := o.clean.finish(); err == nil {
		err = e
	}
	for _, s := range o.errs {
		s.finish() // a stderr that cannot be written has nowhere to say so
	}
	return err
}

// look writes the text of a look, which holds colours and was sanitised piece by piece
// (look.put). It goes to the stream past the sanitizer, behind everything before it.
func (o *output) look(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.jsonSet || o.w.Flush() != nil {
		return
	}
	io.WriteString(o.clean.w, s)
}

// sync sends out what was written so far and leaves the output open: for a command
// that goes on running after it has printed (serve).
func (o *output) sync() error {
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
//
// This is the one place a --json document is written, so it is also where the document
// is made safe to print: the runes the text sanitizer would escape are escaped here the
// way JSON does it, inside the strings they stand in, and the values stay what they were.
func (o *output) printJSON(v any) error {
	b, err := encodeJSON(v, "")
	if err != nil {
		return api.Errorf(api.CodeInternal, "cannot encode the result: %v", err).
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	b = escapeJSON(b)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.printed {
		return api.Errorf(api.CodeInternal, "a second JSON document was about to be printed").
			Hint("this is a bug in %s: report it with the command that caused it", brand.Title)
	}
	o.printed = true
	o.w.Write(b)
	return nil
}

// encodeJSON renders v on one line, or indented when indent is set, with a final
// newline. HTML escaping is off: the readers are terminals and agents, and "<" in a
// title should read as "<". The result is the plain encoding; what is printed as a
// document also passes escapeJSON (printJSON does that; a command that prints JSON as
// text, as export does, calls it itself).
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
		add(fmt.Sprintf("this looks like a bug in %s: report it with the command that caused it", brand.Title))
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
//
// The shape is the tool's own, and the hints are where a reader looks for what to run
// next. The message and the hints are not the tool's own text: they hold paths and
// names, and whatever a core or a server put into them. Text inside them therefore
// cannot add a line to the shape. A hint is one line (writeHints). A message may run
// over several, and its further lines are set under its first, where no line of the
// tool's own starts:
//
//	error: cannot reach the server at http://127.0.0.1:7878:
//	       connection refused
//	  try: check that a server is running at http://127.0.0.1:7878
func writeError(w io.Writer, e *api.Error, now time.Time) {
	if e.Code == api.CodeCandidates && len(e.Candidates) > 0 {
		writeCandidates(w, e, now)
		return
	}
	fmt.Fprintf(w, "error: %s\n", setUnder(e.Message, "       ")) // as wide as "error: "
	writeHints(w, e.Hints)
}

// setUnder returns text with every line after its first moved in by indent, so that
// the text stays one block under whatever stands in front of its first line. A line
// that is empty stays empty.
func setUnder(text, indent string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		if lines[i] != "" {
			lines[i] = indent + lines[i]
		}
	}
	return strings.Join(lines, "\n")
}

// writeHints prints one "try:" line per hint: as many lines as there are hints, whatever
// the hints hold.
func writeHints(w io.Writer, hints []string) {
	for _, h := range hints {
		fmt.Fprintf(w, "  try: %s\n", shapeLine(h))
	}
}

// shapeLine returns s for a place where the output has one line of a fixed shape for it:
// a hint, the headline of a list of matches. A newline or a tab inside it, the two
// characters the writer prints as they are, would start a line or a column that the
// shape does not have: such a text is printed through flat. Text that holds neither is
// returned untouched, and whatever else is in it is the writer's to make visible.
func shapeLine(s string) string {
	if !strings.ContainsAny(s, "\n\t") {
		return s
	}
	return flat(s)
}

// writeCandidates prints the answer of `add` when it created nothing:
//
//	? likely match, nothing created yet
//	  T-41 open "Fix flaky login test"
//	       filed 2h ago by claude-code, session a3f2
//	  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
//	       if it is back: bycatch reopen T-38 --because "..."
//	  choose: rerun with --dup-of T-41 | --related T-41 | --new
//
// The last line stands in for the hints: it names the three ways on, with the id of the
// best match that a report can still be folded into.
//
// Each match keeps to its lines whatever its text holds: the title is printed through
// title, and the outcome, the reason, the actor and the session through flat. The
// headline is one line as well: further lines of it would read as matches.
func writeCandidates(w io.Writer, e *api.Error, now time.Time) {
	const under = "       " // the second line of a match sits under its status
	fmt.Fprintf(w, "? %s\n", shapeLine(e.Message))
	target := ""
	for _, c := range e.Candidates {
		switch c.Status {
		case api.StatusDone:
			fmt.Fprintf(w, "  %s done%s %s", c.ID, closedAgo(c, now), title(c.Title))
			if c.Outcome != "" {
				fmt.Fprintf(w, " — outcome: %s", flat(c.Outcome))
			}
			fmt.Fprintf(w, "\n%sif it is back: %s\n", under, brand.Cmd("reopen", c.ID, "--because", `"..."`))
		case api.StatusCanceled:
			fmt.Fprintf(w, "  %s canceled%s %s", c.ID, closedAgo(c, now), title(c.Title))
			if c.Reason != "" {
				fmt.Fprintf(w, " — reason: %s", flat(c.Reason))
			}
			fmt.Fprintln(w)
		default:
			fmt.Fprintf(w, "  %s %s %s\n", c.ID, c.Status, title(c.Title))
			filed := "filed " + ago(now, c.FiledAt)
			if actor := flat(c.Actor); actor != "" {
				filed += " by " + actor
			}
			if session := shortSession(c.Session); session != "" {
				filed += ", session " + session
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
