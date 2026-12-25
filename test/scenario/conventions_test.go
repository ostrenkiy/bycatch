package scenario

// The command-line conventions, through the built binary.
//
// SPEC, "Done when" 7: "Every command has `--help` that fits one screen and a `--json`
// output. Errors say what to do next." DESIGN section 7 makes that exact: the command
// table, the two forms an error takes, the exit codes and the parsing rules. The tests in
// this file take the list of commands from the binary's own root help, so a command that
// is added later is held to the same conventions, or fails for want of a row.
//
// What is checked of every error, wherever one turns up in this file:
//   - with --json it is the one document on stdout, {"error":{…}}, with a class, a message
//     and at least one hint, and the exit code is the one of its class;
//   - without --json nothing reaches stdout, and stderr reads "error: <message>" and one
//     "  try: <hint>" line per hint;
//   - a hint that names a command names one that exists, with flags that command's --help
//     knows; and where a hint writes a command line out in full, that line is run, as
//     written, and must not come back as a usage error.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// convModes are the two ways a command reaches the backlog. A convention holds in both.
var convModes = []bintest.Mode{bintest.Local, bintest.Served}

// ---------------------------------------------------------------------------------------
// The stage: one fresh backlog and the callers that use it
// ---------------------------------------------------------------------------------------

// convStage is a fresh backlog with the three kinds of caller the conventions are tried
// on: two agent sessions in two harnesses, and a person.
type convStage struct {
	t   *testing.T
	w   *bintest.World
	a   *bintest.Actor // an agent session in Claude Code
	b   *bintest.Actor // another agent session, in Codex
	ana *bintest.Actor // a person at a terminal
}

// convNewStage sets the stage in a world. The world has to belong to t.
func convNewStage(t *testing.T, w *bintest.World) *convStage {
	t.Helper()
	return &convStage{
		t:   t,
		w:   w,
		a:   w.Actor("claude-code", "agent", "sess-a"),
		b:   w.Actor("codex", "agent", "sess-b"),
		ana: w.Actor("ana", "person", "ana-terminal"),
	}
}

// ok runs a command that sets the scene and therefore has to succeed.
func (s *convStage) ok(by *bintest.Actor, args ...string) bintest.Result {
	s.t.Helper()
	return by.Run(args...).OK()
}

// task files a task that can be handed out and returns its id. Scenes file with --new:
// whether two titles look alike is the ranker's business and no part of what they show.
func (s *convStage) task(by *bintest.Actor, title string, more ...string) string {
	s.t.Helper()
	return s.file(by, append([]string{title, "--done-when", "the change is merged and its test passes"}, more...)...)
}

// idea files a task without done-when: filed, but never handed out.
func (s *convStage) idea(by *bintest.Actor, title string) string {
	s.t.Helper()
	return s.file(by, title)
}

func (s *convStage) file(by *bintest.Actor, args ...string) string {
	s.t.Helper()
	var res api.AddResult
	by.JSON(&res, append(append([]string{"add"}, args...), "--new")...).OK()
	if res.Created == nil || res.Created.ID == "" {
		s.t.Fatalf("add %q created no task: %+v", args[0], res)
	}
	return res.Created.ID
}

// finished files a task and closes it with the given outcome.
func (s *convStage) finished(by *bintest.Actor, title, outcome string) string {
	s.t.Helper()
	id := s.task(by, title)
	s.ok(by, "done", id, "--outcome", outcome, "--evidence", "the suite passes on main")
	return id
}

// asked raises a question and returns its id.
func (s *convStage) asked(by *bintest.Actor, args ...string) string {
	s.t.Helper()
	var res api.AskResult
	by.JSON(&res, append([]string{"ask"}, args...)...).OK()
	if res.Question.ID == "" {
		s.t.Fatalf("ask %q raised no question: %+v", args, res)
	}
	return res.Question.ID
}

// stuck files a task and lets it bounce until the retry cap holds it (rule 6): three
// releases, none forgiven, because each time the next claim is another session's. It
// returns the task and the problem the tool raised for a person.
func (s *convStage) stuck(title string) (task, question string) {
	s.t.Helper()
	task = s.task(s.a, title)
	var last api.UpdateResult
	for _, who := range []*bintest.Actor{s.a, s.b, s.a} {
		s.ok(who, "claim", task)
		last = api.UpdateResult{}
		who.JSON(&last, "update", task, "--release").OK()
	}
	if len(last.Raised) != 1 || last.Raised[0].ID == "" {
		s.t.Fatalf("three releases of %s raised no problem: %+v", task, last)
	}
	return task, last.Raised[0].ID
}

// outside returns a caller whose directory belongs to no repository with a backlog.
func (s *convStage) outside() *bintest.Actor {
	s.t.Helper()
	lost := s.w.Actor("claude-code", "agent", "sess-lost")
	if err := os.Remove(filepath.Join(lost.Dir, brand.ProjectFile())); err != nil {
		s.t.Fatal(err)
	}
	return lost
}

// convCall is one command line and who runs it.
type convCall struct {
	who   *bintest.Actor
	args  []string
	stdin string
}

func convBy(who *bintest.Actor, args ...string) convCall { return convCall{who: who, args: args} }

// line shows the call the way it would be typed.
func (c convCall) line() string { return convLine(c.args) }

func convLine(args []string) string {
	shown := make([]string, len(args))
	for i, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n\"'|&;<>()$`*?") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		shown[i] = a
	}
	return brand.Cmd(shown...)
}

func convDump(r bintest.Result) string {
	return fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", r.Code, r.Stdout, r.Stderr)
}

// ---------------------------------------------------------------------------------------
// What the binary says about itself: its commands and their help
// ---------------------------------------------------------------------------------------

// convHelps holds each command's --help text, "" being the program's own. The binary is
// one for the whole run, so the text is fetched once.
var convHelps sync.Map

func convHelp(t testing.TB, a *bintest.Actor, command string) string {
	t.Helper()
	if text, ok := convHelps.Load(command); ok {
		return text.(string)
	}
	args := []string{"--help"}
	if command != "" {
		args = []string{command, "--help"}
	}
	r := a.Run(args...)
	if r.Code != api.ExitOK || r.Stdout == "" {
		t.Fatalf("%s: a help text and exit 0 were expected\n%s", convLine(args), convDump(r))
	}
	convHelps.Store(command, r.Stdout)
	return r.Stdout
}

// convCommandLine is a line of the root help that lists a command: the name, indented,
// then its summary.
var convCommandLine = regexp.MustCompile(`^  ([a-z][a-z0-9-]*) {2,}\S`)

// convCommands is the list of commands as the binary's own root help gives it.
func convCommands(t testing.TB, a *bintest.Actor) []string {
	t.Helper()
	root := convHelp(t, a, "")
	var names []string
	for _, line := range strings.Split(root, "\n") {
		if m := convCommandLine.FindStringSubmatch(line); m != nil {
			names = append(names, m[1])
		}
	}
	if len(names) == 0 {
		t.Fatalf("the root help lists no command:\n%s", root)
	}
	// Two are left off the full screen: everybody tries version as a flag, and hook is written
	// into settings and typed by nobody.
	unlisted := []string{"hook", "version"}
	for _, name := range unlisted {
		if slices.Contains(names, name) {
			t.Errorf("the root help lists %s", name)
		}
	}
	return append(names, unlisted...)
}

// convHelpNames reports whether a help text names a flag, as a whole word.
func convHelpNames(help, flag string) bool {
	for rest := help; ; {
		i := strings.Index(rest, flag)
		if i < 0 {
			return false
		}
		end := i + len(flag)
		before := i == 0 || !convFlagByte(rest[i-1])
		after := end == len(rest) || !convFlagByte(rest[end])
		if before && after {
			return true
		}
		rest = rest[end:]
	}
}

func convFlagByte(c byte) bool {
	return c == '-' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// convDesignRow is one row of the command table in DESIGN section 7.
type convDesignRow struct {
	command string
	flags   []string // the --flags the row gives the command
}

var (
	convTicked      = regexp.MustCompile("`([^`]*)`")
	convParenthesis = regexp.MustCompile(`\([^)]*\)`)
	convFlagWord    = regexp.MustCompile(`--[a-z0-9][a-z0-9-]*`)
)

// convDesignTable reads the command table out of docs/DESIGN.md: the table that follows
// the heading of section 7.
func convDesignTable(t *testing.T) []convDesignRow {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test's working directory")
		}
		dir = parent
	}
	path := filepath.Join(dir, "docs", "DESIGN.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the design document is the contract these tests read the command table from: %v", err)
	}
	_, section, found := strings.Cut(string(data), "\n## 7. Command line\n")
	if !found {
		t.Fatalf("%s has no heading \"## 7. Command line\"", path)
	}
	var rows []convDesignRow
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "|") {
			if len(rows) > 0 {
				break // the table is over
			}
			continue
		}
		// A pipe inside a cell is written \| in the table.
		cells := strings.Split(strings.ReplaceAll(line, `\|`, "\x00"), "|")
		if len(cells) < 3 {
			continue
		}
		name := convTicked.FindStringSubmatch(cells[1])
		if name == nil {
			continue // the header and the rule under it
		}
		// A remark in parentheses is about the command, not part of its syntax:
		// "(hook JSON on stdin; no `--json`)".
		syntax := convParenthesis.ReplaceAllString(strings.ReplaceAll(cells[2], "\x00", "|"), "")
		rows = append(rows, convDesignRow{command: name[1], flags: convFlagWord.FindAllString(syntax, -1)})
	}
	if len(rows) == 0 {
		t.Fatalf("no command table found under section 7 of %s", path)
	}
	return rows
}

// convUnlisted are the commands that the root help leaves out, because its one screen is full. They
// are held to the table like the others.
var convUnlisted = []string{"homes", "lookback", "night", "login", "logout", "move"}

// TestConvCommandsAreTheDesignTable compares what the binary offers with what the design
// promises. DESIGN section 7: "Syntax: `bycatch <command> [arguments] [flags]`, flags
// anywhere. Every command takes `--json` and `--help`", followed by the table of commands
// with their arguments and flags.
func TestConvCommandsAreTheDesignTable(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")

	listed := convCommands(t, a)
	design := convDesignTable(t)
	var promised []string
	for _, row := range design {
		promised = append(promised, row.command)
	}
	for _, name := range promised {
		if slices.Contains(listed, name) == slices.Contains(convUnlisted, name) {
			t.Errorf("DESIGN section 7 has a command %q: listed in the root help: %v, meant to be left out: %v", name, slices.Contains(listed, name), slices.Contains(convUnlisted, name))
		}
	}
	for _, name := range listed {
		if !slices.Contains(promised, name) {
			t.Errorf("the root help lists a command %q that the table in DESIGN section 7 does not have", name)
		}
	}

	// Each command's --help knows the flags its row gives it.
	for _, row := range design {
		if !slices.Contains(listed, row.command) && !slices.Contains(convUnlisted, row.command) {
			continue
		}
		help := convHelp(t, a, row.command)
		for _, flag := range row.flags {
			if !convHelpNames(help, flag) {
				t.Errorf("DESIGN section 7 gives %s the flag %s, and `%s` does not name it",
					row.command, flag, brand.Cmd(row.command, "--help"))
			}
		}
	}
	t.Logf("%d commands, in the root help and in DESIGN section 7: %s", len(listed), strings.Join(listed, " "))
}

// TestConvHelpFitsOneScreen: SPEC "Done when" 7, "Every command has `--help` that fits
// one screen"; DESIGN section 7, "`--help` for every command fits 24 lines of 80 columns".
func TestConvHelpFitsOneScreen(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")

	for _, name := range append([]string{""}, convCommands(t, a)...) {
		args := []string{"--help"}
		if name != "" {
			args = []string{name, "--help"}
		}
		r := a.Run(args...)
		if r.Code != api.ExitOK {
			t.Errorf("%s exits %d, want 0\n%s", convLine(args), r.Code, convDump(r))
			continue
		}
		if r.Stderr != "" {
			t.Errorf("%s writes to stderr:\n%s", convLine(args), r.Stderr)
		}
		text := strings.TrimRight(r.Stdout, "\n")
		if strings.TrimSpace(text) == "" {
			t.Errorf("%s prints nothing", convLine(args))
			continue
		}
		lines := strings.Split(text, "\n")
		if len(lines) > 24 {
			t.Errorf("%s prints %d lines; one screen has 24", convLine(args), len(lines))
		}
		for i, line := range lines {
			if n := utf8.RuneCountInString(line); n > 80 {
				t.Errorf("%s: line %d is %d columns wide; one screen has 80:\n%s", convLine(args), i+1, n, line)
			}
		}
		// The text is about the command that was asked.
		called := brand.Name
		if name != "" {
			called = brand.Cmd(name)
		}
		if !strings.Contains(text, called) {
			t.Errorf("%s does not show how the command is called (%q):\n%s", convLine(args), called, text)
		}
		// "Every command takes `--json` and `--help`": the help says so itself, the
		// hook's included (TestConvHookNeverFailsAndTakesJSON).
		if name != "" && !convHelpNames(text, "--json") {
			t.Errorf("%s does not mention --json", convLine(args))
		}
		if !convHelpNames(text, "--help") {
			t.Errorf("%s does not mention --help", convLine(args))
		}
		// DESIGN 7, "Parsing": "an argument is a flag only if it has the form `--name` …
		// or is `-h`".
		short := append(slices.Clone(args[:len(args)-1]), "-h")
		if h := a.Run(short...); h.Code != api.ExitOK || h.Stdout != r.Stdout {
			t.Errorf("%s does not print what %s prints:\n%s", convLine(short), convLine(args), convDump(h))
		}
	}
}

// ---------------------------------------------------------------------------------------
// The two forms of an error
// ---------------------------------------------------------------------------------------

// convStrict decodes exactly one JSON document into v and refuses a field v does not
// have: the results of --json are the types of internal/api and nothing beside them.
func convStrict(stdout string, v any) error {
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("stdout is not the expected JSON document: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("stdout holds more than one JSON document")
	}
	return nil
}

// convFails runs a command line that has to fail, once with --json and once without, and
// checks both forms against DESIGN section 7, "Output":
//
//	"`--json`: stdout carries exactly one JSON document, the Result or `{"error":{…}}`,
//	and nothing else."
//	"Without `--json`: results on stdout; an error explains itself on stderr as
//	`error: <message>` followed by one `  try: <hint>` line per hint."
//	"Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 4 candidates, nothing
//	created · 5 refused, needs confirmation · 6 conflict"
//	"Every error has at least one hint that is a runnable command or a plain next step."
//
// It returns the error, taken from the JSON form. The call must not hold a bare "--":
// the --json that is added goes last.
func convFails(t *testing.T, c convCall, class api.Code) *api.Error {
	t.Helper()

	r := c.who.RunStdin(c.stdin, append(slices.Clone(c.args), "--json")...)
	var doc struct {
		Error *api.Error `json:"error"`
	}
	if err := convStrict(r.Stdout, &doc); err != nil || doc.Error == nil {
		t.Fatalf("%s --json: stdout of a failed run has to be exactly one document {\"error\":{…}} (%v)\n%s", c.line(), err, convDump(r))
	}
	e := doc.Error
	if e.Code == "" || strings.TrimSpace(e.Message) == "" {
		t.Errorf("%s --json: the error has no class or no message: %+v", c.line(), e)
	}
	if len(e.Hints) == 0 {
		t.Errorf("%s --json: the error has no hint, so it does not say what to do next: %+v", c.line(), e)
	}
	if e.Code != class {
		t.Errorf("%s --json: the error is of class %q, want %q: %s", c.line(), e.Code, class, e.Message)
	}
	if r.Code != e.Code.ExitCode() || r.Code == api.ExitOK {
		t.Errorf("%s --json: exit %d with an error of class %q, whose exit code is %d", c.line(), r.Code, e.Code, e.Code.ExitCode())
	}

	x := c.who.RunStdin(c.stdin, c.args...)
	if x.Code != r.Code {
		t.Errorf("%s exits %d without --json and %d with it", c.line(), x.Code, r.Code)
	}
	if x.Stdout != "" {
		t.Errorf("%s: a failed run prints nothing on stdout, got:\n%s", c.line(), x.Stdout)
	}
	if e.Code == api.CodeCandidates {
		convCandidatesText(t, c, e, x.Stderr)
		return e
	}
	want := "error: " + e.Message + "\n"
	for _, hint := range e.Hints {
		want += "  try: " + hint + "\n"
	}
	if x.Stderr != want {
		t.Errorf("%s: stderr has to be the error and one try line for each of its hints.\n--- got\n%s--- want\n%s", c.line(), x.Stderr, want)
	}
	return e
}

// convCandidatesText checks the one error that has a text shape of its own, because its
// body is the list of likely matches. SPEC scenario 2 and DESIGN section 7 show it:
//
//	$ bycatch add "Login test fails randomly"                       (exit 4, on stderr)
//	? likely match, nothing created yet
//	  T-41 open "Fix flaky login test"
//	       filed 2h ago by claude-code, session a3f2
//	  choose: rerun with --dup-of T-41 | --related T-41 | --new
func convCandidatesText(t *testing.T, c convCall, e *api.Error, stderr string) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "? ") {
		t.Errorf("%s: the first line on stderr starts with \"? \", got %q", c.line(), lines[0])
	}
	if len(e.Candidates) == 0 {
		t.Errorf("%s: an error of class candidates lists none", c.line())
	}
	for _, cand := range e.Candidates {
		if !slices.ContainsFunc(lines, func(l string) bool {
			return strings.HasPrefix(l, "  "+cand.ID+" "+cand.Status+" ") && strings.Contains(l, `"`+cand.Title+`"`)
		}) {
			t.Errorf("%s: no line shows the match %s with its status and title:\n%s", c.line(), cand.ID, stderr)
		}
	}
	last := lines[len(lines)-1]
	if !strings.HasPrefix(last, "  choose: ") || !strings.Contains(last, "--new") {
		t.Errorf("%s: the last line names the ways on (\"  choose: … --new\"), got %q", c.line(), last)
	}
}

// ---------------------------------------------------------------------------------------
// Hints
// ---------------------------------------------------------------------------------------

// convMention is a command that a hint names.
type convMention struct {
	command string   // the command; empty for the program by itself, as in "bycatch --help"
	args    []string // what is written after it, as a shell would hand it over
	flags   []string // the --flags among args
	// runnable says the hint writes a whole command line here, ready to be run as it
	// stands. When it does not, why says what the mention is instead.
	runnable bool
	why      string
}

func (m convMention) line() string {
	if m.command == "" {
		return convLine(m.args)
	}
	return convLine(append([]string{m.command}, m.args...))
}

// convReading is what a hint says about commands.
type convReading struct {
	mentions []convMention
	unknown  []string // words that stand where a command belongs and are no command
	stray    []string // --flags named in the sentence, outside any command line
}

type convWord struct {
	text   string
	quoted bool
}

// convWords splits text the way a shell would, as far as hints need it: words are
// separated by spaces and a stretch in double quotes is one word. The punctuation of the
// sentence around a word is dropped.
func convWords(s string) []convWord {
	var out []convWord
	for i := 0; i < len(s); {
		switch s[i] {
		case ' ', '\t':
			i++
		case '"':
			end := strings.IndexByte(s[i+1:], '"')
			if end < 0 {
				return append(out, convWord{s[i+1:], true})
			}
			out = append(out, convWord{s[i+1 : i+1+end], true})
			for i += end + 2; i < len(s) && s[i] != ' '; i++ {
				// what clings to the closing quote belongs to the sentence
			}
		default:
			end := strings.IndexAny(s[i:], " \t")
			if end < 0 {
				end = len(s) - i
			}
			word := strings.Trim(s[i:i+end], "(`")
			if strings.Trim(word, ".") != "" { // "..." stays: it is a blank to fill in
				word = strings.TrimRight(word, ".,;:)`")
			}
			if word != "" {
				out = append(out, convWord{word, false})
			}
			i += end
		}
	}
	return out
}

var (
	convIDShape    = regexp.MustCompile(`^[TQLBtqlb]-?[0-9]+$`)
	convBlankShape = regexp.MustCompile(`^[A-Z][A-Z0-9_|:-]*$`)
	convNameShape  = regexp.MustCompile(`^[a-z][a-z-]*$`)
	convStrayFlag  = regexp.MustCompile(`(?:^|[^A-Za-z0-9-])(--[a-z0-9][a-z0-9-]*)`)
	convQuotedText = regexp.MustCompile(`"[^"]*"`)
)

// flag: --name or --name=value.
func (w convWord) flag() bool {
	return !w.quoted && len(w.text) > 2 && strings.HasPrefix(w.text, "--") && w.text[2] != '-' && convFlagByte(w.text[2])
}

// value: something that can only be an argument: quoted text, an id, a number or a span
// of time.
func (w convWord) value() bool {
	return w.quoted || convIDShape.MatchString(w.text) || (w.text[0] >= '0' && w.text[0] <= '9')
}

// blank: a place the reader fills in, such as NAME, T or "...".
func (w convWord) blank() bool {
	return !w.value() && (w.text == "..." || convBlankShape.MatchString(w.text))
}

// plain: an ordinary word, which may be an argument or the sentence going on.
func (w convWord) plain() bool { return !w.flag() && !w.blank() && !w.value() }

// convReadHint finds the commands a hint names and how much of a command line it writes.
//
// A command is named by the program's name and a command after it. What follows is taken
// as its arguments for as long as it can be nothing else: flags, quoted text, ids,
// numbers, and a plain word that no sentence follows ("--lesson gotcha", "--parent none").
// Two plain words in a row are the sentence going on. Between ticks, the ticks say where
// the command line ends.
//
// The command line is runnable as written when it is complete: it has no blank to fill
// in (NAME, "..."), its end is certain, and it has arguments or is all there is to the
// hint. "bycatch ready lists the ready tasks" names a command; "bycatch show T-41" is one to run.
func convReadHint(hint string, commands []string) convReading {
	var out convReading
	inLine := map[string]bool{}
	name := brand.Name + " "
	for from := 0; from < len(hint); {
		i := strings.Index(hint[from:], name)
		if i < 0 {
			break
		}
		at := from + i
		from = at + len(name)
		if at > 0 && !strings.ContainsRune(" (`\"':", rune(hint[at-1])) {
			continue // part of another word, as in the project file's name
		}
		rest := hint[from:]
		ticked := at > 0 && hint[at-1] == '`'
		if ticked {
			if end := strings.IndexByte(rest, '`'); end >= 0 {
				rest = rest[:end]
			}
		}
		words := convWords(rest)
		if len(words) == 0 || words[0].quoted {
			continue
		}
		head, words := words[0], words[1:]
		if head.text == "--help" {
			out.mentions = append(out.mentions, convMention{args: []string{"--help"}, flags: []string{"--help"}, runnable: true})
			inLine["--help"] = true
			continue
		}
		if !slices.Contains(commands, head.text) {
			// No command. In a sentence that is fine ("a bug in Bycatch to report"). It is a
			// mistake where the word stands as a command: between ticks, alone in the
			// hint, or with an argument after it.
			standsAsCommand := ticked || (at == 0 && len(words) == 0) || (len(words) > 0 && !words[0].plain())
			if convNameShape.MatchString(head.text) && standsAsCommand {
				out.unknown = append(out.unknown, head.text)
			}
			continue
		}

		m := convMention{command: head.text}
		sure, blank, n := true, false, 0
	walk:
		for n < len(words) {
			w := words[n]
			switch {
			case w.blank():
				blank = true
				n++
			case w.value(), w.flag(), ticked:
				n++
			case n+1 < len(words) && words[n+1].plain():
				// Two plain words in a row: the sentence goes on. Right after a flag the
				// first of them may still be the flag's value ("--next takes the next
				// ready task"), and then the end of the command line is not certain.
				if n > 0 && words[n-1].flag() && !strings.Contains(words[n-1].text, "=") {
					sure = false
				}
				break walk
			default:
				n++ // a plain word that no sentence follows: a flag's value, a keyword
			}
		}
		for _, w := range words[:n] {
			m.args = append(m.args, w.text)
			if w.flag() {
				flag := convFlagWord.FindString(w.text)
				m.flags = append(m.flags, flag)
				inLine[flag] = true
			}
		}
		whole := ticked || (at == 0 && n == len(words))
		switch {
		case !sure:
			m.why = "where its arguments end cannot be told from the sentence"
		case blank:
			m.why = "it has a blank to fill in"
		case len(m.args) == 0 && !whole:
			m.why = "the sentence only names the command"
		default:
			m.runnable = true
		}
		out.mentions = append(out.mentions, m)
	}
	for _, found := range convStrayFlag.FindAllStringSubmatch(convQuotedText.ReplaceAllString(hint, `""`), -1) {
		if flag := found[1]; !inLine[flag] && !slices.Contains(out.stray, flag) {
			out.stray = append(out.stray, flag)
		}
	}
	return out
}

// TestConvHintReading shows, on hints of every shape the tool writes, what the reader
// above takes for a command line. It runs nothing: it is the check of the instrument the
// other tests measure hints with.
func TestConvHintReading(t *testing.T) {
	commands := []string{"init", "add", "claim", "show", "note", "update", "reopen", "ready", "query", "serve", "hook", "answer", "sort"}
	n := brand.Name
	run := func(line ...string) string { return "run " + convLine(line) }
	for _, tc := range []struct {
		hint string
		want []string // per mention: "run <line>" or "name <command>"
	}{
		// A hint that is a command line.
		{n + " claim --next", []string{run("claim", "--next")}},
		{n + " ready", []string{run("ready")}},
		{n + ` note T-41 --handoff "where it stands"`, []string{run("note", "T-41", "--handoff", "where it stands")}},
		// Advice that ends in a command line.
		{"say when it is done, then claim it: " + n + ` update T-3 --done-when "..."`, []string{run("update", "T-3", "--done-when", "...")}},
		{"the kind follows the flag: " + n + ` note --lesson gotcha "..."`, []string{run("note", "--lesson", "gotcha", "...")}},
		{"for example: " + n + " update T-1 --priority 1", []string{run("update", "T-1", "--priority", "1")}},
		{"it waits for a person (" + n + " show Q-9)", []string{run("show", "Q-9")}},
		{"see " + n + " hook session-start --help", []string{run("hook", "session-start", "--help")}},
		{"send it again later: " + n + " sort B-3 --send", []string{run("sort", "B-3", "--send")}},
		// A sentence that starts with a command line.
		{n + " reopen T-4 undoes the cancel", []string{run("reopen", "T-4")}},
		{n + ` query "SELECT ref FROM tasks WHERE state = 'ready'" lists them`, []string{run("query", "SELECT ref FROM tasks WHERE state = 'ready'")}},
		// A sentence that only names a command.
		{n + " ready lists the tasks that can be worked on", []string{"name ready"}},
		{"the nearest command is " + n + " add", []string{"name add"}},
		{n + " query only reads; a change goes through a command of its own, such as " + n + " update --help",
			[]string{"name query", run("update", "--help")}},
		// A flag and then the sentence: the word after the flag could be its value.
		{n + " claim --next takes the next ready task", []string{"name claim"}},
		// Blanks to fill in.
		{"pass it on: " + n + ` answer Q-1 "..." --for NAME`, []string{"name answer"}},
		{n + " claim ... --next", []string{"name claim"}},
		// Between ticks.
		{"run `" + n + " init` in the repository that should get a backlog", []string{run("init")}},
		{"`" + n + " init --project NAME` attaches a repository to it again", []string{"name init"}},
		// The program by itself, and words that are not about commands at all.
		{n + " --help", []string{run("--help")}},
		{"this is a bug in " + n + " to report; the file is ." + n + ".toml", nil},
	} {
		got := []string{}
		for _, m := range convReadHint(tc.hint, commands).mentions {
			if m.runnable {
				got = append(got, "run "+m.line())
			} else {
				got = append(got, "name "+m.command)
			}
		}
		if !slices.Equal(got, append([]string{}, tc.want...)) {
			t.Errorf("hint %q\n   read as %q\n   want    %q", tc.hint, got, tc.want)
		}
	}

	// A word that stands where a command belongs and is none is reported.
	if rd := convReadHint(n+" undo T-4", commands); !slices.Equal(rd.unknown, []string{"undo"}) {
		t.Errorf("unknown commands in %q: %q, want [undo]", n+" undo T-4", rd.unknown)
	}
	// Flags of the sentence are told from flags of a command line; quoted text is text.
	rd := convReadHint(n+` reopen T-1 undoes the cancel, and --dup-of T-1 works after that; "--not-this"`, commands)
	if !slices.Equal(rd.stray, []string{"--dup-of"}) || len(rd.mentions) != 1 || len(rd.mentions[0].flags) != 0 {
		t.Errorf("stray flags %q, mentions %+v", rd.stray, rd.mentions)
	}
}

// convNotRun are commands a test does not run out of a hint, with the reason, unless
// the hint only asks for their help. Their mentions are still checked against their help.
var convNotRun = map[string]string{
	"serve": "it would serve until it is stopped",
	"init":  "it would write harness files into the caller's directory",
}

// convCheckHints holds the hints of one error to what the contract says of them. c is
// the command line that failed.
//
// internal/api: "Hints say what to do next, most useful first: each is a runnable
// command or one line of advice." DESIGN section 7: "Two alternatives are two hint
// lines, never one line joined with `|`."
//
// A command that a hint names has to exist, with every flag the hint gives it known to
// that command's --help. A flag named in the sentence has to belong to the command that
// failed or to one the hint names, unless it is the caller's own word given back. And a
// command line that a hint writes out in full is run, as written, by the caller who got
// the hint: whatever it then does, it must not be turned down as a usage error.
func convCheckHints(t *testing.T, c convCall, e *api.Error) {
	t.Helper()
	commands := convCommands(t, c.who)
	failed := ""
	if len(c.args) > 0 && slices.Contains(commands, c.args[0]) {
		failed = c.args[0]
	}
	var toRun []convMention
	for _, hint := range e.Hints {
		if strings.TrimSpace(hint) == "" || strings.Contains(hint, "\n") {
			t.Errorf("%s: a hint is one line of text, got %q", c.line(), hint)
			continue
		}
		if strings.Contains(hint, " | ") {
			t.Errorf("%s: two alternatives are two hints, never one joined with |: %q", c.line(), hint)
		}
		rd := convReadHint(hint, commands)
		for _, word := range rd.unknown {
			t.Errorf("%s: the hint %q names a command %q that does not exist", c.line(), hint, word)
		}
		known := []string{}
		if failed != "" {
			known = append(known, failed)
		}
		for _, m := range rd.mentions {
			known = append(known, m.command)
			help := convHelp(t, c.who, m.command)
			for _, flag := range m.flags {
				if !convHelpNames(help, flag) {
					t.Errorf("%s: the hint %q gives %s the flag %s, which `%s` does not know",
						c.line(), hint, brand.Cmd(m.command), flag, brand.Cmd(m.command, "--help"))
				}
			}
			switch {
			case m.runnable && (convNotRun[m.command] == "" || slices.Contains(m.args, "--help")):
				toRun = append(toRun, m)
			case m.runnable:
				t.Logf("named in a hint, not run: %s (%s)", m.line(), convNotRun[m.command])
			case len(m.args) > 0:
				t.Logf("named in a hint, not run: %s (%s)", m.line(), m.why)
			}
		}
		for _, flag := range rd.stray {
			own := slices.ContainsFunc(c.args, func(arg string) bool { return arg == flag || strings.HasPrefix(arg, flag+"=") })
			if own {
				continue // the caller's own word, given back
			}
			if !slices.ContainsFunc(known, func(cmd string) bool { return convHelpNames(convHelp(t, c.who, cmd), flag) }) {
				t.Errorf("%s: the hint %q names the flag %s, which none of %q knows", c.line(), hint, flag, known)
			}
		}
	}
	for _, m := range toRun {
		args := m.args
		if m.command != "" {
			args = append([]string{m.command}, m.args...)
		}
		r := c.who.Run(args...)
		t.Logf("ran from a hint: %s (exit %d)", m.line(), r.Code)
		if r.Code == api.ExitUsage || r.Code < 0 {
			t.Errorf("%s: its hints write out the command line `%s`, which is not runnable as written:\n%s", c.line(), m.line(), convDump(r))
		}
	}
}

// ---------------------------------------------------------------------------------------
// --json on every command
// ---------------------------------------------------------------------------------------

// convPair is one command run twice: a run that succeeds and a run that fails.
type convPair struct {
	ok    convCall
	into  any          // the typed result of the run that succeeds (internal/api)
	seen  func() error // what is wrong with that result, or nil: it has to be the documented one
	fail  convCall
	class api.Code // how the run that fails has to end
}

type convRow struct {
	command string
	scene   func(s *convStage) convPair
}

// convElsewhere are the commands whose runs are not in the table below: each has a test
// of its own, because a server does not end by itself and a hook never fails.
var convElsewhere = map[string]string{
	"setup": "TestSetupOnACleanComputer",
	"check": "TestCheckOnACleanComputer", // it looks at the computer, which the table does not set up
	"serve": "TestConvServeSaysWhereItListens",
	"hook":  "TestConvHookNeverFailsAndTakesJSON",
	// The buffer it sorts is on the caller's machine and never behind a server, so its
	// runs are not the same in both modes.
	"sort": "TestLoopSortFollowsTheConventions",
}

// convRows has, for each command, an ordinary successful use and a natural failure.
var convRows = []convRow{
	{"init", func(s *convStage) convPair {
		// DESIGN 7: "`init` and `version` print their typed results".
		var res api.InitResult
		return convPair{
			ok: convBy(s.a, "init"), into: &res,
			seen: func() error {
				if res.Project != s.w.Project || len(res.Actions) == 0 {
					return fmt.Errorf("want the project %q and the paths init looked at, got %+v", s.w.Project, res)
				}
				return nil
			},
			fail: convBy(s.a, "init", "--only", "vim"), class: api.CodeUsage,
		}
	}},
	{"prime", func(s *convStage) convPair {
		var res api.PrimeResult
		return convPair{
			ok: convBy(s.a, "prime"), into: &res,
			seen: func() error {
				if res.Project != s.w.Project || res.Actor.Session != "sess-a" || !res.Now.Equal(s.w.Now()) {
					return fmt.Errorf("want the briefing of session sess-a on %q at %v, got %+v", s.w.Project, s.w.Now(), res)
				}
				return nil
			},
			// DESIGN 2: "No project found is a `not_found` error."
			fail: convBy(s.outside(), "prime"), class: api.CodeNotFound,
		}
	}},
	{"add", func(s *convStage) convPair {
		var res api.AddResult
		return convPair{
			ok: convBy(s.a, "add", "Fix flaky login test", "--done-when", "passes 50 consecutive local runs"), into: &res,
			seen: func() error {
				if res.Created == nil || res.Created.State != api.StateReady {
					return fmt.Errorf("want a created task that is ready, got %+v", res)
				}
				return nil
			},
			fail: convBy(s.a, "add", "--why", "it fails about one run in ten"), class: api.CodeUsage,
		}
	}},
	{"claim", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.ClaimResult
		return convPair{
			ok: convBy(s.a, "claim", id), into: &res,
			seen: func() error {
				if !res.Claimed || res.Brief == nil || res.Brief.Task.ID != id {
					return fmt.Errorf("want %s claimed, with its brief, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.b, "claim", id), class: api.CodeConflict,
		}
	}},
	{"show", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.ShowResult
		return convPair{
			ok: convBy(s.b, "show", id), into: &res,
			seen: func() error {
				if res.Brief == nil || res.Brief.Task.ID != id || len(res.Brief.Task.DoneWhen) != 1 {
					return fmt.Errorf("want the brief of %s with its done-when, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.b, "show", "T-9999"), class: api.CodeNotFound,
		}
	}},
	{"note", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.NoteResult
		return convPair{
			ok: convBy(s.a, "note", id, "bisected to commit 4e1f"), into: &res,
			seen: func() error {
				if res.Task != id || res.Kind != api.NoteProgress || res.NoteID == 0 {
					return fmt.Errorf("want a progress note on %s, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.a, "note", id), class: api.CodeUsage,
		}
	}},
	{"update", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.UpdateResult
		return convPair{
			ok: convBy(s.a, "update", id, "--priority", "1"), into: &res,
			seen: func() error {
				if res.Task.ID != id || res.Task.Priority != 1 || !slices.Contains(res.Changed, "priority") {
					return fmt.Errorf("want %s at priority 1 and \"priority\" among what changed, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.a, "update", id), class: api.CodeUsage,
		}
	}},
	{"done", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		other := s.task(s.a, "Document the export flag")
		s.ok(s.a, "claim", id)
		var res api.DoneResult
		return convPair{
			ok: convBy(s.a, "done", id, "--outcome", "the staging token is rotated", "--evidence", "CI run 4711 is green with the new token"), into: &res,
			seen: func() error {
				if res.Task.ID != id || res.Task.Status != api.StatusDone || res.Task.Outcome == "" {
					return fmt.Errorf("want %s done, with its outcome, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.a, "done", other), class: api.CodeUsage,
		}
	}},
	{"reopen", func(s *convStage) convPair {
		id := s.finished(s.a, "Rotate the staging token", "the staging token is rotated")
		var res api.ReopenResult
		return convPair{
			ok: convBy(s.b, "reopen", id, "CI fails again: the old token is still in the deploy job"), into: &res,
			seen: func() error {
				if res.Task.ID != id || res.Task.Status != api.StatusOpen {
					return fmt.Errorf("want %s open again, got %+v", id, res)
				}
				return nil
			},
			// A third caller finds the task live already; its text would be lost.
			fail: convBy(s.ana, "reopen", id, "it is broken"), class: api.CodeConflict,
		}
	}},
	{"cancel", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		hers := s.task(s.ana, "Tidy the footer links")
		var res api.CancelResult
		return convPair{
			ok: convBy(s.a, "cancel", id, "the staging environment is going away"), into: &res,
			seen: func() error {
				if res.Task.ID != id || res.Task.Status != api.StatusCanceled || res.Undo == "" {
					return fmt.Errorf("want %s canceled and the command that undoes it, got %+v", id, res)
				}
				return nil
			},
			// Rule 7: on a task filed by a person an agent needs a person's word.
			fail: convBy(s.a, "cancel", hers, "nobody asked for it"), class: api.CodeRefused,
		}
	}},
	{"ask", func(s *convStage) convPair {
		id := s.task(s.a, "Remove the legacy flag")
		var res api.AskResult
		return convPair{
			ok: convBy(s.a, "ask", id, "Keep the v1 API, or may it break?"), into: &res,
			seen: func() error {
				if res.Question.ID == "" || !res.Question.Open || res.Parked != id {
					return fmt.Errorf("want an open question that parks %s, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.a, "ask", id, "Is the flag still read anywhere?", "--general"), class: api.CodeUsage,
		}
	}},
	{"answer", func(s *convStage) convPair {
		id := s.task(s.a, "Remove the legacy flag")
		q := s.asked(s.a, id, "Keep the v1 API, or may it break?")
		var res api.AnswerResult
		return convPair{
			ok: convBy(s.ana, "answer", q, "Keep v1 until March"), into: &res,
			seen: func() error {
				if res.Question.ID != q || res.Question.Status != api.QuestionAnswered || res.Task == nil || res.Task.State != api.StateReady {
					return fmt.Errorf("want %s answered and %s ready again, got %+v", q, id, res)
				}
				return nil
			},
			fail: convBy(s.ana, "answer", "Q-9999", "yes"), class: api.CodeNotFound,
		}
	}},
	{"ready", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.ReadyResult
		return convPair{
			ok: convBy(s.b, "ready"), into: &res,
			seen: func() error {
				if res.Total != 1 || len(res.Tasks) != 1 || res.Tasks[0].ID != id || res.Queue.Ready != 1 {
					return fmt.Errorf("want a queue of one, %s, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.b, "ready", "--limit", "-1"), class: api.CodeUsage,
		}
	}},
	{"groom", func(s *convStage) convPair {
		id := s.idea(s.a, "Look into the slow startup")
		var res api.GroomResult
		return convPair{
			ok: convBy(s.b, "groom"), into: &res,
			seen: func() error {
				if res.Total != 1 || len(res.Findings) != 1 || res.Findings[0].Kind != api.FindingNoCriteria || !slices.Contains(res.Findings[0].IDs, id) {
					return fmt.Errorf("want one finding, %s without criteria, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.b, "groom", "--limit", "-1"), class: api.CodeUsage,
		}
	}},
	{"health", func(s *convStage) convPair {
		// It reads a folder of task files and never the backlog of this tool's server,
		// so the same run succeeds in both modes.
		repo := filepath.Join(s.t.TempDir(), "repo")
		healthRepo(s.t, repo)
		var res health.Report
		return convPair{
			ok: convBy(s.a, "health", repo), into: &res,
			seen: func() error {
				if res.Store != "backlog.md" || res.Items != 8 || len(res.Top) == 0 {
					return fmt.Errorf("want the report of the folder's eight items, got %+v", res)
				}
				return nil
			},
			fail: convBy(s.a, "health", repo, "--limit", "-1"), class: api.CodeUsage,
		}
	}},
	{"digest", func(s *convStage) convPair {
		s.finished(s.a, "Rotate the staging token", "the staging token is rotated")
		var res api.DigestResult
		return convPair{
			ok: convBy(s.ana, "digest"), into: &res,
			seen: func() error {
				if res.Project != s.w.Project || !res.Until.Equal(s.w.Now()) || res.DoneTotal != 1 {
					return fmt.Errorf("want the digest of %q up to %v with one task done, got %+v", s.w.Project, s.w.Now(), res)
				}
				return nil
			},
			fail: convBy(s.ana, "digest", "--since", "yesterday"), class: api.CodeUsage,
		}
	}},
	{"query", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.QueryResult
		return convPair{
			ok: convBy(s.b, "query", "SELECT ref, state FROM tasks"), into: &res,
			seen: func() error {
				if !slices.Equal(res.Columns, []string{"ref", "state"}) || len(res.Rows) != 1 || fmt.Sprint(res.Rows[0]) != fmt.Sprint([]any{id, api.StateReady}) {
					return fmt.Errorf("want one row, [%s ready], under the columns ref and state, got %+v", id, res)
				}
				return nil
			},
			// DESIGN 5: "exactly one statement whose first keyword is SELECT, WITH or VALUES".
			fail: convBy(s.b, "query", "DELETE FROM tasks"), class: api.CodeUsage,
		}
	}},
	{"export", func(s *convStage) convPair {
		id := s.task(s.a, "Rotate the staging token")
		var res api.ExportResult
		return convPair{
			ok: convBy(s.ana, "export"), into: &res,
			seen: func() error {
				if res.Project != s.w.Project || len(res.Tasks) != 1 || res.Tasks[0].ID != id || len(res.Events) == 0 {
					return fmt.Errorf("want the dump of %q with %s and its events, got %+v", s.w.Project, id, res)
				}
				return nil
			},
			fail: convBy(s.ana, "export", "everything"), class: api.CodeUsage,
		}
	}},
	{"version", func(s *convStage) convPair {
		var res api.VersionResult
		return convPair{
			ok: convBy(s.a, "version"), into: &res,
			seen: func() error {
				if res.Name != brand.Name || res.Version == "" || res.Schema < 1 {
					return fmt.Errorf("want the name, a version and a schema number, got %+v", res)
				}
				return nil
			},
			fail: convBy(s.a, "version", "please"), class: api.CodeUsage,
		}
	}},
}

// TestConvEveryCommandHasJSON: SPEC "Done when" 7, "Every command has … a `--json`
// output"; SPEC "Conventions", "Compact text by default, and `--json` on every command."
//
// For every command the root help lists: a successful run with --json prints exactly one
// JSON document on stdout, and it is the typed result of internal/api with no field
// beside it; a failing run with --json prints exactly one document {"error":{…}} with a
// class, a message and at least one hint, and exits with the code of that class; and the
// same failure without --json prints nothing on stdout and the error with its try lines
// on stderr.
func TestConvEveryCommandHasJSON(t *testing.T) {
	// Which commands there are is the binary's to say. Each has a row, or a test of its own.
	listing := bintest.NewWorld(t, bintest.Local)
	listed := convCommands(t, listing.Actor("claude-code", "agent", "sess-a"))
	for _, name := range listed {
		if convElsewhere[name] == "" && !slices.ContainsFunc(convRows, func(r convRow) bool { return r.command == name }) {
			t.Errorf("the root help lists %q, and this test has no successful and no failing run for it", name)
		}
	}

	for _, mode := range convModes {
		t.Run(mode.String(), func(t *testing.T) {
			for _, row := range convRows {
				t.Run(row.command, func(t *testing.T) {
					t.Parallel()
					if !slices.Contains(listed, row.command) {
						t.Fatalf("the root help does not list %q", row.command)
					}
					s := convNewStage(t, bintest.NewWorld(t, mode))
					p := row.scene(s)

					r := p.ok.who.RunStdin(p.ok.stdin, append(slices.Clone(p.ok.args), "--json")...)
					if r.Code != api.ExitOK {
						t.Fatalf("%s --json: exit %d, want 0\n%s", p.ok.line(), r.Code, convDump(r))
					}
					if err := convStrict(r.Stdout, p.into); err != nil {
						t.Fatalf("%s --json: %v (want one document that is exactly a %T)\n%s", p.ok.line(), err, p.into, convDump(r))
					}
					if err := p.seen(); err != nil {
						t.Errorf("%s --json: %v", p.ok.line(), err)
					}

					e := convFails(t, p.fail, p.class)
					convCheckHints(t, p.fail, e)
				})
			}
		})
	}
}

// TestConvServeSaysWhereItListens is the row of `serve`, which does not end by itself.
//
// DESIGN section 7: "`serve --json` prints one line `{"listening":"http://HOST:PORT"}`
// when ready." And when it cannot start, it fails like every other command.
func TestConvServeSaysWhereItListens(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"home", "tmp"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	clock := filepath.Join(root, "clock")
	if err := os.WriteFile(clock, []byte(fmt.Sprintf("%d\n", bintest.Start.Unix())), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bintest.Binary(t), "serve", "--json", "--addr", "127.0.0.1:0", "--data", filepath.Join(root, "data"))
	cmd.Dir = root
	bintest.Interruptible(cmd)
	// The small, fixed environment the harness gives its processes, and a token.
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + filepath.Join(root, "home"),
		"TMPDIR=" + filepath.Join(root, "tmp"),
		project.EnvClockFile + "=" + clock,
		project.EnvServeTokens + "=a-token-for-this-test-only",
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	var all bytes.Buffer // everything the server ever writes to stdout
	first := make(chan string, 1)
	go func() {
		rd := bufio.NewReader(io.TeeReader(stdout, &all))
		line, _ := rd.ReadString('\n')
		first <- line
		io.Copy(io.Discard, rd)
		exited <- cmd.Wait()
	}()
	stopped := false
	defer func() {
		if !stopped {
			cmd.Process.Kill()
			<-exited
		}
	}()

	var line string
	select {
	case line = <-first:
	case <-time.After(time.Minute):
		t.Fatalf("serve --json printed no line within a minute\n--- stderr\n%s", stderr.String())
	}
	var ready map[string]string
	if err := convStrict(line, &ready); err != nil || len(ready) != 1 || !strings.HasPrefix(ready["listening"], "http://127.0.0.1:") {
		t.Fatalf("the first line of serve --json has to be {\"listening\":\"http://HOST:PORT\"}, got %q (%v)\n--- stderr\n%s", line, err, stderr.String())
	}

	// "when ready": the address answers. DESIGN section 8: "`GET /healthz` → `200 ok`
	// without auth."
	resp, err := http.Get(ready["listening"] + "/healthz")
	if err != nil {
		t.Fatalf("the server said it listens on %s and does not answer there: %v", ready["listening"], err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(body)) != "ok" {
		t.Errorf("GET /healthz: %s %q, want 200 ok", resp.Status, body)
	}

	// Asked to stop, it ends cleanly, and the one line stays the one document on stdout.
	if err := bintest.Interrupt(cmd.Process); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		stopped = true
		if err != nil {
			t.Errorf("serve, interrupted, ended with %v; want exit 0\n--- stderr\n%s", err, stderr.String())
		}
	case <-time.After(time.Minute):
		t.Fatalf("serve did not end within a minute of being interrupted\n--- stderr\n%s", stderr.String())
	}
	var doc json.RawMessage
	if err := convStrict(all.String(), &doc); err != nil {
		t.Errorf("serve --json: over its whole life %v:\n%s", err, all.String())
	}

	// The run that fails: an address that is none. The token keeps stderr to the error.
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("ana", "person", "ana-terminal")
	a.Env(project.EnvServeTokens, "a-token-for-this-test-only")
	bad := convBy(a, "serve", "--addr", "not-an-address")
	convCheckHints(t, bad, convFails(t, bad, api.CodeUsage))
}

// TestConvHookNeverFailsAndTakesJSON is the row of `hook`, the one command that never
// fails.
//
// Without --json its output is injected into a session, "plain text that never starts
// with `{` or `[`" (DESIGN section 9). It cannot fail, section 5: "The CLI wrapper never
// fails a harness session: on any error it prints at most one factual line and exits 0."
//
// SPEC "Done when" 7 says "Every command has … a `--json` output", and the design
// owner decided that this holds for the hook too: with --json it prints exactly one
// document, the typed result of its operation, or {"error":{…}} on a failure, and it
// still exits 0.
func TestConvHookNeverFailsAndTakesJSON(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		id := s.task(s.a, "Rotate the staging token")
		start := fmt.Sprintf(`{"session_id":"sess-a","cwd":%q,"hook_event_name":"SessionStart","source":"startup"}`, s.a.Dir)
		end := fmt.Sprintf(`{"session_id":"sess-a","cwd":%q,"hook_event_name":"SessionEnd","reason":"other"}`, s.a.Dir)

		// The ordinary use: text for a session to read.
		r := s.a.RunStdin(start, "hook", "session-start", "--harness", "claude-code").OK()
		if text := strings.TrimSpace(r.Stdout); text == "" || text[0] == '{' || text[0] == '[' {
			t.Errorf("hook session-start prints plain text that never starts with { or [, got:\n%s", r.Stdout)
		}
		if !strings.Contains(r.Stdout, w.Project) || !strings.Contains(r.Stdout, id) {
			t.Errorf("hook session-start prints the state of %s, where %s is ready:\n%s", w.Project, id, r.Stdout)
		}
		if r.Stderr != "" {
			t.Errorf("hook session-start writes to stderr: %s", r.Stderr)
		}
		// DESIGN 9: "identical state gives identical bytes".
		if again := s.a.RunStdin(start, "hook", "session-start", "--harness", "claude-code").OK(); again.Stdout != r.Stdout {
			t.Errorf("hook session-start, run twice on the same state, prints two different texts:\n%s\n---\n%s", r.Stdout, again.Stdout)
		}
		r = s.a.RunStdin(end, "hook", "session-end", "--harness", "claude-code").OK()
		if r.Stdout != "" || r.Stderr != "" {
			t.Errorf("hook session-end prints nothing:\n%s", convDump(r))
		}
		// DESIGN 9: "prints nothing when no project file resolves". A hook installed for
		// every session also runs where there is no backlog, and has nothing to say there.
		lost := s.outside()
		elsewhere := fmt.Sprintf(`{"session_id":"sess-a","cwd":%q,"hook_event_name":"SessionStart","source":"startup"}`, lost.Dir)
		for _, event := range []string{"session-start", "session-end"} {
			if r := lost.RunStdin(elsewhere, "hook", event, "--harness", "claude-code").OK(); r.Stdout != "" || r.Stderr != "" {
				t.Errorf("hook %s outside any project prints nothing:\n%s", event, convDump(r))
			}
		}

		// --json: its help offers it, and each event prints exactly one document, the
		// typed result of its operation.
		if help := convHelp(t, s.a, "hook"); !convHelpNames(help, "--json") {
			t.Errorf("every command takes --json, and the hook's help does not name it:\n%s", help)
		}
		r = s.a.RunStdin(start, "hook", "session-start", "--harness", "claude-code", "--json").OK()
		var primed api.PrimeResult
		if err := json.Unmarshal([]byte(r.Stdout), &primed); err != nil || strings.Count(r.Stdout, "\n") != 1 {
			t.Errorf("hook session-start --json prints one JSON document (%v):\n%s", err, r.Stdout)
		} else if primed.Project != w.Project || !strings.Contains(r.Stdout, id) {
			t.Errorf("hook session-start --json is the prime result of %s, where %s is ready:\n%s", w.Project, id, r.Stdout)
		}
		r = s.a.RunStdin(end, "hook", "session-end", "--harness", "claude-code", "--json").OK()
		var ended map[string]json.RawMessage
		if err := json.Unmarshal([]byte(r.Stdout), &ended); err != nil || ended["error"] != nil || strings.Count(r.Stdout, "\n") != 1 {
			t.Errorf("hook session-end --json prints its result as one JSON document (%v):\n%s", err, r.Stdout)
		}
		// A failure under --json is the error document, and the exit code is still 0.
		r = s.a.RunStdin("not json", "hook", "session-start", "--harness", "codex", "--json")
		var failed api.Response
		if err := json.Unmarshal([]byte(r.Stdout), &failed); r.Code != api.ExitOK || err != nil || failed.Error == nil {
			t.Errorf("hook --json with bad input: exit %d, want 0 and {\"error\":{…}} as the one document (%v)\n%s", r.Code, err, convDump(r))
		}

		// It never fails its session: whatever is wrong, exit 0 and at most one line.
		for _, bad := range []convCall{
			{who: s.a, args: []string{"hook", "session-start"}, stdin: start},                            // no harness named
			{who: s.a, args: []string{"hook", "session-middle", "--harness", "codex"}, stdin: start},     // no such event
			{who: s.a, args: []string{"hook", "session-start", "--harness", "codex"}, stdin: "not json"}, // no hook input
			{who: s.a, args: []string{"hook", "session-end", "--harness", "codex"}, stdin: ""},
			{who: s.a, args: []string{"hook", "session-end", "--harness", "codex", "--no-such-flag"}, stdin: end},
		} {
			r := bad.who.RunStdin(bad.stdin, bad.args...)
			if r.Code != api.ExitOK {
				t.Errorf("%s: exit %d; a hook exits 0 always\n%s", bad.line(), r.Code, convDump(r))
			}
			if r.Stdout != "" {
				t.Errorf("%s: a hook that could not run has nothing for the session to read, got:\n%s", bad.line(), r.Stdout)
			}
			if n := strings.Count(r.Stderr, "\n"); n > 1 {
				t.Errorf("%s: at most one factual line, got %d:\n%s", bad.line(), n, r.Stderr)
			}
		}
	})
}

// ---------------------------------------------------------------------------------------
// Exit codes
// ---------------------------------------------------------------------------------------

// TestConvExitCodes produces every exit code the design lists, each by a situation a
// session meets in ordinary use.
//
// DESIGN section 7: "Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 4
// candidates, nothing created · 5 refused, needs confirmation · 6 conflict · 7 `groom
// --check` with fixable findings. `groom` without `--check` exits 0 whenever it ran".
// SPEC "Conventions": "Distinct exit codes for "nothing created, candidates found",
// "refused, needs confirmation" and "not found"."
func TestConvExitCodes(t *testing.T) {
	// class checks that a run ended with the exit code and with the class that go together.
	class := func(t *testing.T, r bintest.Result, exit int, want api.Code) *api.Error {
		t.Helper()
		r.Exit(exit)
		e := r.Err()
		if e == nil || e.Code != want || e.Code.ExitCode() != exit {
			t.Fatalf("exit %d goes with an error of class %q, got %+v", exit, want, e)
		}
		if len(e.Hints) == 0 {
			t.Errorf("the %s error has no hint: %s", want, e.Message)
		}
		return e
	}

	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)

		// 0 ok: asking for work when there is none is no failure. DESIGN 5: "`--next`
		// with nothing to hand out: `Claimed=false`, no error".
		var none api.ClaimResult
		s.b.JSON(&none, "claim", "--next").Exit(api.ExitOK)
		if none.Claimed || none.Queue == nil {
			t.Errorf("claim --next on an empty backlog claims nothing and says where the live work is, got %+v", none)
		}

		// 0 ok: a task is filed.
		var filed api.AddResult
		s.a.JSON(&filed, "add", "Fix flaky login test", "--done-when", "passes 50 consecutive local runs").Exit(api.ExitOK)
		if filed.Created == nil {
			t.Fatalf("add created nothing: %+v", filed)
		}
		id := filed.Created.ID

		// 4 candidates, nothing created: another session files the same report. SPEC
		// rule 8: "`add` creates nothing when strong candidates exist".
		e := class(t, s.b.JSON(nil, "add", "Fix flaky login test"), api.ExitCandidates, api.CodeCandidates)
		if len(e.Candidates) == 0 || e.Candidates[0].ID != id {
			t.Errorf("the candidates error lists %s as the likely match, got %+v", id, e.Candidates)
		}
		var queue api.ReadyResult
		s.b.JSON(&queue, "ready").OK()
		if queue.Total != 1 || queue.Queue.NoCriteria != 0 {
			t.Errorf("after exit 4 nothing was created; the queue is %+v", queue)
		}

		// 6 conflict: the task is taken, and another session wants it too.
		s.ok(s.a, "claim", id)
		class(t, s.b.JSON(nil, "claim", id), api.ExitConflict, api.CodeConflict)

		// 3 not found: an id nobody was given.
		class(t, s.b.JSON(nil, "show", "T-9999"), api.ExitNotFound, api.CodeNotFound)

		// 2 usage: done without its outcome and evidence.
		class(t, s.a.JSON(nil, "done", id), api.ExitUsage, api.CodeUsage)

		// 5 refused, needs confirmation: an agent cancels a task that a person filed.
		hers := s.task(s.ana, "Tidy the footer links")
		class(t, s.b.JSON(nil, "cancel", hers, "nobody asked for it"), api.ExitRefused, api.CodeRefused)
		var still api.ShowResult
		s.b.JSON(&still, "show", hers).OK()
		if still.Brief == nil || still.Brief.Task.Status != api.StatusOpen {
			t.Errorf("after exit 5 the task is as it was, got %+v", still.Brief)
		}

		// 7 groom --check with fixable findings: a task nobody can finish, for want of
		// a done-when. The findings are still the result, printed as usual.
		vague := s.idea(s.b, "Look into the slow startup")
		r := s.b.Run("groom", "--check", "--json").Exit(api.ExitFindings)
		var found api.GroomResult
		r.JSON(&found)
		if r.Err() != nil || found.Total != 1 || len(found.Findings) == 0 || !slices.Contains(found.Findings[0].IDs, vague) {
			t.Errorf("groom --check exits 7 and prints its findings, %s among them, got %s", vague, r.Stdout)
		}
		// "`groom` without `--check` exits 0 whenever it ran: findings are its result,
		// not a failure".
		if text := s.b.Run("groom").Exit(api.ExitOK).Stdout; !strings.Contains(text, vague) {
			t.Errorf("groom lists %s:\n%s", vague, text)
		}
		// And with the finding fixed, the check passes: "A clean backlog is `Total == 0`."
		s.ok(s.b, "update", vague, "--done-when", "a cold start takes under a second")
		s.b.Run("groom", "--check").Exit(api.ExitOK)
	})

	// 1 failure: what is wrong lies outside the backlog. Three ordinary cases.
	t.Run("1 the server is not running", func(t *testing.T) {
		// DESIGN section 8: "An unreachable server is `unavailable` with a hint naming
		// the URL." internal/api: "store busy or server unreachable; safe to retry".
		w := bintest.NewWorld(t, bintest.Local)
		a := w.Actor("claude-code", "agent", "sess-a")
		url := "http://" + convNobodyListens(t)
		a.Env(project.EnvServer, url)
		a.Env(project.EnvToken, "a-token-for-this-test-only")
		e := class(t, a.JSON(nil, "ready"), api.ExitFailure, api.CodeUnavailable)
		if !e.Retryable {
			t.Errorf("an unreachable server is safe to retry; the error does not say so: %+v", e)
		}
		if !slices.ContainsFunc(e.Hints, func(h string) bool { return strings.Contains(h, url) }) {
			t.Errorf("no hint names the address %s: %q", url, e.Hints)
		}
		convCheckHints(t, convBy(a, "ready"), e)
		// The harness has put the record of the actor's repository there; a store is
		// what the command would have added.
		if stores := concStores(t, w); len(stores) != 0 {
			t.Errorf("with a server configured the command opened a local store: %v", stores)
		}
	})
	t.Run("1 the server does not accept the token", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Served)
		a := w.Actor("claude-code", "agent", "sess-a")
		a.Env(project.EnvToken, "not-a-token-this-server-knows")
		e := class(t, a.JSON(nil, "ready"), api.ExitFailure, api.CodeUnauthorized)
		convCheckHints(t, convBy(a, "ready"), e)
	})
	t.Run("1 the data directory cannot be used", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Local)
		a := w.Actor("claude-code", "agent", "sess-a")
		file := filepath.Join(t.TempDir(), "a-file-not-a-directory")
		if err := os.WriteFile(file, []byte("in the way\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.Env(project.EnvDataDir, file)
		r := a.JSON(nil, "ready").Exit(api.ExitFailure)
		e := r.Err()
		if e == nil || e.Code.ExitCode() != api.ExitFailure || len(e.Hints) == 0 {
			t.Fatalf("exit 1 goes with an error of a class that exits 1, and a hint; got %+v", e)
		}
		convCheckHints(t, convBy(a, "ready"), e)
	})
}

// convNobodyListens returns a loopback address that refuses connections for as long as
// the test runs. It is the local end of a connection the test keeps open: the port is
// taken, so nothing can start to listen on it meanwhile, and nothing listens on it now.
func convNobodyListens(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn.Close()
		ln.Close()
	})
	return conn.LocalAddr().String()
}

// TestConvNoProjectNoBacklog: DESIGN section 2, "No project found is a `not_found` error.
// Its hints say where it looked and that the command belongs inside the repository; `Bycatch
// init` is mentioned last, as what starts a new backlog and adds files to the repo.
// Nothing ever falls back to a default backlog."
func TestConvNoProjectNoBacklog(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	s := convNewStage(t, w)
	lost := s.outside()

	for _, args := range [][]string{{"prime"}, {"add", "Fix flaky login test"}, {"claim", "--next"}, {"export"}} {
		e := convFails(t, convBy(lost, args...), api.CodeNotFound)
		if len(e.Hints) == 0 {
			continue
		}
		if !strings.Contains(e.Hints[0], lost.Dir) {
			t.Errorf("%s: the first hint says where it looked (%s), got %q", convLine(args), lost.Dir, e.Hints[0])
		}
		if last := e.Hints[len(e.Hints)-1]; !strings.Contains(last, brand.Cmd("init")) {
			t.Errorf("%s: `%s` is mentioned last, got %q", convLine(args), brand.Cmd("init"), e.Hints)
		}
		for _, hint := range e.Hints[:len(e.Hints)-1] {
			if strings.Contains(hint, brand.Cmd("init")) {
				t.Errorf("%s: `%s` is mentioned before the last hint: %q", convLine(args), brand.Cmd("init"), e.Hints)
			}
		}
		convCheckHints(t, convBy(lost, args...), e)
	}
	// No store appeared anywhere: not for a default project, not for any. What the
	// data directory holds is the harness's record of the actor's repository, for the
	// world's own project.
	if stores := concStores(t, w); len(stores) != 0 {
		t.Errorf("commands outside any project created %v: something fell back to a default backlog", stores)
	}
	if entries, err := os.ReadDir(w.DataDir); err != nil || len(entries) != 1 || entries[0].Name() != w.Project {
		t.Errorf("the data directory holds %v (%v), want the directory of the world's own project alone", entries, err)
	}
}

// ---------------------------------------------------------------------------------------
// The mistakes of a caller with no memory
// ---------------------------------------------------------------------------------------

// convMistake is one thing a caller with no memory does wrong.
type convMistake struct {
	what  string   // what the caller did
	class api.Code // how it has to end
	scene func(s *convStage) convScene
}

// convScene is the mistake set up: the command line, and what the error has to hold
// beyond the conventions, where SPEC or DESIGN say so.
type convScene struct {
	convCall
	message []string                 // what makes the message specific: the ids and names in it
	first   string                   // what the first hint holds, where the design fixes the order
	last    string                   // what the last hint holds, likewise
	next    []string                 // the next steps: each has to be found in one of the hints
	check   func(e *api.Error) error // anything else about the error
	then    func()                   // the advice of the hints, followed
}

// convMistakes: each ends with an error whose hints say what to do next. The comment on
// each quotes what SPEC or DESIGN say of the situation.
var convMistakes = []convMistake{
	// --- claims -------------------------------------------------------------------------

	// DESIGN 5: "An explicit claim of a task that is not ready fails with `conflict` and
	// says why and what to do (the blocker, the question, missing criteria, the live
	// children, or the holder with its last write and expiry)." DESIGN 7 shows it:
	// "error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago /
	// try: bycatch claim --next / try: bycatch show T-41".
	{"claim what another session holds", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "claim", id)
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id, "is held by session sess-a", "claude-code"},
			next:     []string{brand.Cmd("claim", "--next"), brand.Cmd("show", id)},
		}
	}},
	// SPEC rule 1: "A task is ready when it is open, has criteria, …". The same sentence
	// of DESIGN 5: "missing criteria".
	{"claim a task with no criteria", api.CodeConflict, func(s *convStage) convScene {
		id := s.idea(s.a, "Look into the slow startup")
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id},
			next:     []string{brand.Cmd("update", id, "--done-when")},
			then: func() {
				// The hint, followed: say when it is done, then claim it.
				s.ok(s.b, "update", id, "--done-when", "a cold start takes under a second")
				s.ok(s.b, "claim", id)
			},
		}
	}},
	// The same sentence: "the blocker".
	{"claim a task that waits for another", api.CodeConflict, func(s *convStage) convScene {
		blocker := s.task(s.a, "Bump the parser dependency")
		id := s.task(s.a, "Adopt the new grammar", "--blocked-by", blocker)
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id, blocker},
		}
	}},
	// The same sentence: "the question". SPEC: "An open question on a task keeps it out
	// of the ready queue."
	{"claim a task that waits for an answer", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Remove the legacy flag")
		q := s.asked(s.a, id, "Keep the v1 API, or may it break?")
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id, q},
		}
	}},
	// The same sentence: "the live children".
	{"claim a goal whose children are open", api.CodeConflict, func(s *convStage) convScene {
		goal := s.task(s.a, "Stabilise CI")
		child := s.task(s.a, "Pin the clock in the auth tests", "--parent", goal)
		return convScene{
			convCall: convBy(s.b, "claim", goal),
			message:  []string{goal, child},
		}
	}},
	// SPEC rule 5: "A parent's completion check is refused for a session that did any of
	// its children, unless `--self-check` is given."
	{"claim the goal whose child it did itself", api.CodeRefused, func(s *convStage) convScene {
		goal := s.task(s.a, "Stabilise CI")
		child := s.task(s.a, "Pin the clock in the auth tests", "--parent", goal)
		s.ok(s.a, "claim", child)
		s.ok(s.a, "done", child, "--outcome", "the auth tests use a fixed clock", "--evidence", "50 runs pass")
		return convScene{
			convCall: convBy(s.a, "claim", goal),
			message:  []string{goal},
			next:     []string{"--self-check"},
		}
	}},
	// SPEC rule 6: "After three reopen or release events on one task, the tool raises a
	// problem for the person and holds the task until it is answered."
	{"claim a task the retry cap holds", api.CodeConflict, func(s *convStage) convScene {
		id, q := s.stuck("Migrate the session store")
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id, q},
		}
	}},
	{"claim a task that is done", api.CodeConflict, func(s *convStage) convScene {
		id := s.finished(s.a, "Rotate the staging token", "the staging token is rotated")
		return convScene{
			convCall: convBy(s.b, "claim", id),
			message:  []string{id},
		}
	}},
	{"claim a task that was merged into another", api.CodeConflict, func(s *convStage) convScene {
		survivor := s.task(s.a, "Fix flaky login test")
		merged := s.task(s.a, "Login test fails randomly")
		s.ok(s.a, "cancel", merged, "--dup-of", survivor)
		return convScene{
			convCall: convBy(s.b, "claim", merged),
			message:  []string{merged, survivor},
		}
	}},
	// DESIGN 5: "**claim** — `Task` xor `Next`."
	{"claim without saying which task", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "claim")}
	}},
	{"claim a task and the next one at once", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "claim", id, "--next"), message: []string{"--next", id}}
	}},
	// DESIGN 7: "Durations accept Go syntax plus `d` for days (`36h`, `3d`)."
	{"a claim with a duration that is none", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "claim", id, "--ttl", "forever"), message: []string{"--ttl", "forever"}}
	}},

	// --- done ---------------------------------------------------------------------------

	// SPEC: "`done` | close with a one-line outcome and evidence". DESIGN 5: "`Outcome`
	// (one line) and `Evidence`, both required."
	{"done without an outcome", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "claim", id)
		return convScene{
			convCall: convBy(s.a, "done", id),
			message:  []string{"--outcome", "--evidence"},
			next:     []string{brand.Cmd("done", id, "--outcome")},
		}
	}},
	{"done with an outcome of two lines", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{
			convCall: convBy(s.a, "done", id, "--outcome", "the token is rotated\nand the old one is revoked", "--evidence", "CI run 4711"),
		}
	}},
	// DESIGN 5: "Held by another session: `conflict`."
	{"done on a task someone else holds", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "claim", id)
		return convScene{
			convCall: convBy(s.b, "done", id, "--outcome", "the staging token is rotated", "--evidence", "CI run 4711"),
			message:  []string{id, "is held by session sess-a"},
		}
	}},
	// DESIGN 5: "Live children: `conflict` listing them."
	{"done on a goal with an open child", api.CodeConflict, func(s *convStage) convScene {
		goal := s.task(s.a, "Stabilise CI")
		child := s.task(s.a, "Pin the clock in the auth tests", "--parent", goal)
		return convScene{
			convCall: convBy(s.b, "done", goal, "--outcome", "main is green", "--evidence", "20 runs in a row"),
			message:  []string{goal, child},
		}
	}},
	// DESIGN 5: "Another session on a done task: `conflict` showing the outcome."
	{"done on a task another session closed", api.CodeConflict, func(s *convStage) convScene {
		id := s.finished(s.a, "Rotate the staging token", "the staging token is rotated")
		return convScene{
			convCall: convBy(s.b, "done", id, "--outcome", "rotated it", "--evidence", "CI run 4712"),
			message:  []string{id, "the staging token is rotated"},
		}
	}},

	// DESIGN 5: "Allowed on a task the session holds, or on an open unclaimed task".
	{"done on a task that was canceled", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "cancel", id, "the staging environment is going away")
		return convScene{
			convCall: convBy(s.b, "done", id, "--outcome", "the staging token is rotated", "--evidence", "CI run 4711"),
			message:  []string{id},
		}
	}},

	// --- ids ----------------------------------------------------------------------------

	{"show an id that does not exist", api.CodeNotFound, func(s *convStage) convScene {
		s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "show", "T-9999"), message: []string{"T-9999"}}
	}},
	// DESIGN 3: "Commands accept `T-41`, `t-41`, `T41` and, where the kind is known,
	// `41`." For show the kind is not known.
	{"show a number without saying what it numbers", api.CodeUsage, func(s *convStage) convScene {
		s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "show", "41"), message: []string{"41"}}
	}},

	// --- add ----------------------------------------------------------------------------

	// SPEC: "priority | 0 to 3, where 0 is most urgent and 2 is the default".
	{"a priority out of range", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--priority", "7"), message: []string{"--priority", "0", "3", "7"}}
	}},
	{"add without a title", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "--why", "the cache is cold after every deploy")}
	}},
	{"add with a title that is not in quotes", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Fix", "login"), message: []string{"login"}}
	}},
	// SPEC rule 8: "`add` creates nothing when strong candidates exist, unless `--new`,
	// `--dup-of` or `--related` is given." DESIGN 4, rule 8: "nothing is created and the
	// error is `candidates` (exit 4), listing up to 3".
	{"add what is already filed", api.CodeCandidates, func(s *convStage) convScene {
		id := s.task(s.a, "Fix flaky login test")
		return convScene{
			convCall: convBy(s.b, "add", "Fix flaky login test", "--done-when", "passes 50 consecutive local runs"),
			next:     []string{"--dup-of " + id, "--related " + id, "--new"},
			check: func(e *api.Error) error {
				if len(e.Candidates) == 0 || len(e.Candidates) > 3 || e.Candidates[0].ID != id || e.Candidates[0].Actor != "claude-code" {
					return fmt.Errorf("want up to 3 candidates, %s filed by claude-code first, got %+v", id, e.Candidates)
				}
				return nil
			},
		}
	}},
	// DESIGN 4, rule 5: "`add --parent` and `update --parent` refuse a closed parent".
	{"add under a parent that is closed", api.CodeConflict, func(s *convStage) convScene {
		parent := s.finished(s.a, "Ship the exporter", "the exporter ships with the CLI")
		return convScene{
			convCall: convBy(s.b, "add", "Write the exporter docs", "--parent", parent),
			message:  []string{parent},
		}
	}},
	// DESIGN 5: "Links must exist".
	{"add blocked by a task that does not exist", api.CodeNotFound, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Adopt the new grammar", "--blocked-by", "T-9999"), message: []string{"T-9999"}}
	}},
	{"add as new and as a duplicate at once", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Fix flaky login test")
		return convScene{convCall: convBy(s.b, "add", "Login test fails randomly", "--new", "--dup-of", id), message: []string{"--new", "--dup-of"}}
	}},
	// DESIGN 4, rule 8: "`--dup-of S` (S live or done)".
	{"add as a duplicate of a canceled task", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Fix flaky login test")
		s.ok(s.a, "cancel", id, "the login page is being replaced")
		return convScene{
			convCall: convBy(s.b, "add", "Login test fails randomly", "--dup-of", id),
			message:  []string{id},
		}
	}},

	// --- update -------------------------------------------------------------------------

	{"update with nothing to change", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "update", id)}
	}},
	// DESIGN 3: "no write may close a loop in this graph: `add`, `update`, merge and undo
	// all refuse … a parent or blocks link that would make a task wait on itself,
	// directly or through any mix of the two kinds of edge."
	{"a link that would close a loop", api.CodeConflict, func(s *convStage) convScene {
		first := s.task(s.a, "Bump the parser dependency")
		second := s.task(s.a, "Adopt the new grammar", "--blocked-by", first)
		return convScene{
			convCall: convBy(s.b, "update", first, "--blocked-by", second),
			message:  []string{first, second},
		}
	}},
	{"a loop through a parent and a blocker", api.CodeConflict, func(s *convStage) convScene {
		goal := s.task(s.a, "Stabilise CI")
		child := s.task(s.a, "Pin the clock in the auth tests", "--parent", goal)
		return convScene{
			convCall: convBy(s.b, "update", child, "--blocked-by", goal),
			message:  []string{goal, child},
		}
	}},
	// DESIGN 4, rule 2: "Who may release: the holder. A person may release any claim. An
	// agent releasing another session's claim needs `--for PERSON`".
	{"release a claim another session holds", api.CodeRefused, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "claim", id)
		return convScene{
			convCall: convBy(s.b, "update", id, "--release"),
			message:  []string{id, "sess-a"},
			next:     []string{"--for"},
			then: func() {
				// "A person may release any claim."
				s.ok(s.ana, "update", id, "--release")
			},
		}
	}},

	// --- notes --------------------------------------------------------------------------

	// DESIGN 5: "`Task` empty means the one task this session holds (`usage` error
	// listing them if there are several or none; lessons need no task)."
	{"a note that names no task, from a session that holds none", api.CodeUsage, func(s *convStage) convScene {
		s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "note", "found the cause: the token is cached at start-up")}
	}},
	{"a note that names no task, from a session that holds two", api.CodeUsage, func(s *convStage) convScene {
		one := s.task(s.a, "Rotate the staging token")
		two := s.task(s.a, "Document the export flag")
		s.ok(s.b, "claim", one)
		s.ok(s.b, "claim", two)
		return convScene{
			convCall: convBy(s.b, "note", "found the cause: the token is cached at start-up"),
			message:  []string{one, two}, // "listing them"
		}
	}},
	// DESIGN 7: "where a command takes `[T] TEXT`, a first positional that has the shape
	// of an id is the id; a command left with an id and no text fails with `usage`
	// ("missing text")".
	{"a note with a task and no text", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "note", id), message: []string{"missing text"}}
	}},
	// DESIGN 7: "A caller with no memory will write free text that starts with a dash … an
	// argument is a flag only if it has the form `--name` or `--name=value` with a name
	// the command defines … unknown `--flags` are a `usage` error that names the nearest
	// defined flag". Text that has the very form of a flag is taken for one; the error
	// says how to pass it as text.
	{"text that starts with dashes and has the form of a flag", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{
			convCall: convBy(s.b, "note", id, "--wip"),
			message:  []string{"--wip"},
			then: func() {
				// Both ways the hint names, followed: after a bare --, and on stdin.
				s.ok(s.b, "note", id, "--", "--wip")
				s.b.RunStdin("--wip\n", "note", id, "-").OK()
				var res api.ShowResult
				s.b.JSON(&res, "show", id, "--notes", "all").OK()
				n := 0
				for _, note := range res.Brief.Notes {
					if note.Body == "--wip" {
						n++
					}
				}
				if n != 2 {
					s.t.Errorf("the text --wip, passed after a bare -- and on stdin, makes two notes; found %d in %+v", n, res.Brief.Notes)
				}
			},
		}
	}},
	// SPEC: "A lesson is a note marked as a decision, gotcha or how-to".
	{"a lesson of a kind there is not", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "note", "--lesson", "wisdom", "reset the shared clock in TestMain"), message: []string{"wisdom"}}
	}},
	{"a note of two kinds", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "note", id, "the token is cached at start-up", "--handoff", "--problem"), message: []string{"--handoff", "--problem"}}
	}},
	// DESIGN 7: "a lone `-` where TEXT is expected reads the text from stdin".
	{"text asked from stdin, and nothing on it", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "note", id, "-"), message: []string{"stdin"}}
	}},

	// --- reopen and cancel --------------------------------------------------------------

	// DESIGN 5: "On a task that is already live: `Already` only when the latest event on
	// it is this session's own `reopen` (a retry); otherwise `conflict`, because the text
	// would be lost: the hints offer `bycatch note T --problem "…"`".
	{"reopen a task that is open", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{
			convCall: convBy(s.b, "reopen", id, "CI still uses the old token"),
			message:  []string{id},
			next:     []string{brand.Cmd("note", id, "--problem")},
		}
	}},
	// DESIGN 5: "done → open: `Because` required". SPEC: "`reopen` | send back with the
	// specific failure".
	{"reopen a done task without saying what failed", api.CodeUsage, func(s *convStage) convScene {
		id := s.finished(s.a, "Rotate the staging token", "the staging token is rotated")
		return convScene{
			convCall: convBy(s.b, "reopen", id),
			message:  []string{id},
			next:     []string{"--because"},
		}
	}},
	// SPEC rule 7: "On a task filed by a person they need `--for <person>` or
	// `--confirmed <question id>`." DESIGN 4, rule 7: "The refusal's hints put the step
	// that respects the guard first: an approval question already open on the task
	// ("already asked: Q-9, 2 days ago"), else `bycatch ask T-5 --approval "…"`; then, in
	// words, "if a person told you to, add --for NAME"."
	{"an agent canceling a person's task", api.CodeRefused, func(s *convStage) convScene {
		id := s.task(s.ana, "Fix the footer overlap")
		return convScene{
			convCall: convBy(s.b, "cancel", id, "the redesign removes the footer"),
			message:  []string{id, "ana"},
			first:    brand.Cmd("ask", id, "--approval"),
			last:     "--for NAME",
		}
	}},
	{"an agent canceling a person's task it has asked about", api.CodeRefused, func(s *convStage) convScene {
		id := s.task(s.ana, "Fix the footer overlap")
		q := s.asked(s.b, id, "--approval", "Cancel this? The redesign removes the footer.")
		s.w.Advance(48 * time.Hour)
		return convScene{
			convCall: convBy(s.b, "cancel", id, "the redesign removes the footer"),
			message:  []string{id, "ana"},
			first:    "already asked: " + q,
			last:     "--for NAME",
			check: func(e *api.Error) error {
				// "2 days ago", however the two days are written.
				if len(e.Hints) == 0 || !regexp.MustCompile(`\b2 ?d`).MatchString(e.Hints[0]) {
					return fmt.Errorf("the first hint says how long ago it was asked, two days; got %q", e.Hints)
				}
				return nil
			},
			then: func() {
				// The guard, respected: the person answers, and the answer confirms it.
				s.ok(s.ana, "answer", q, "yes, cancel it")
				s.ok(s.b, "cancel", id, "the redesign removes the footer", "--confirmed", q)
			},
		}
	}},
	// DESIGN 4, rule 7: "`--confirmed Q-n`, where Q-n was answered by or for a person
	// (not withdrawn)".
	{"a cancel confirmed by a question nobody has answered", api.CodeRefused, func(s *convStage) convScene {
		id := s.task(s.ana, "Fix the footer overlap")
		q := s.asked(s.b, id, "--approval", "Cancel this? The redesign removes the footer.")
		return convScene{
			convCall: convBy(s.b, "cancel", id, "the redesign removes the footer", "--confirmed", q),
			message:  []string{q},
		}
	}},
	// DESIGN 5: "**cancel** — rule 7. A reason or `DupOf` is required."
	{"cancel without a reason", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "cancel", id)}
	}},
	// DESIGN 4, rule 7: "S must be live or done, not T".
	{"merge a task into itself", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "cancel", id, "--dup-of", id), message: []string{id}}
	}},
	// DESIGN 4, rule 7: "S must be live or done, not T, and not itself merged away (the
	// error names its survivor)."
	{"merge into a task that was itself merged away", api.CodeConflict, func(s *convStage) convScene {
		survivor := s.task(s.a, "Fix flaky login test")
		merged := s.task(s.a, "Login test fails randomly")
		third := s.task(s.a, "The login spec is flaky on CI")
		s.ok(s.a, "cancel", merged, "--dup-of", survivor)
		return convScene{
			convCall: convBy(s.b, "cancel", third, "--dup-of", merged),
			message:  []string{merged, survivor},
		}
	}},
	// DESIGN 4, rule 7: "Refused with `conflict` when another session holds it (a person
	// may override; an agent with `--for`)."
	{"cancel a task another session is working on", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		s.ok(s.a, "claim", id)
		return convScene{
			convCall: convBy(s.b, "cancel", id, "the staging environment is going away"),
			message:  []string{id, "is held by session sess-a"},
			next:     []string{"--for"},
		}
	}},

	// --- questions ----------------------------------------------------------------------

	// DESIGN 3: "A question needs a person while it is open and its task is live …
	// closing a task silences its questions". So a question on a closed task would never
	// be seen, and asking one is refused.
	{"ask about a closed task", api.CodeConflict, func(s *convStage) convScene {
		id := s.finished(s.a, "Ship the exporter", "the exporter ships with the CLI")
		return convScene{
			convCall: convBy(s.b, "ask", id, "Should the exporter also write CSV?"),
			message:  []string{id},
		}
	}},
	// DESIGN 5: "with none, or with `General`, the question is about no task."
	{"ask about a task and about none at once", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Remove the legacy flag")
		return convScene{convCall: convBy(s.b, "ask", id, "Is the flag still read anywhere?", "--general"), message: []string{"--general", id}}
	}},
	{"answer a question that does not exist", api.CodeNotFound, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "answer", "Q-9999", "yes"), message: []string{"Q-9999"}}
	}},
	// DESIGN 5: "An agent needs `For` (the person whose answer it relays) or `Withdraw`
	// (the question is moot; refused for retry-cap questions). A person needs neither."
	{"an agent answering a question that is for a person", api.CodeRefused, func(s *convStage) convScene {
		id := s.task(s.a, "Remove the legacy flag")
		q := s.asked(s.a, id, "Keep the v1 API, or may it break?")
		return convScene{
			convCall: convBy(s.b, "answer", q, "it may break"),
			message:  []string{q},
			next:     []string{"--for", "--withdraw"},
		}
	}},
	// DESIGN 5: "Already answered: `conflict` showing the existing answer, unless the
	// text is identical (`Already`)."
	{"answer a question that has another answer", api.CodeConflict, func(s *convStage) convScene {
		id := s.task(s.a, "Index the events table")
		q := s.asked(s.a, id, "Which kind of index?")
		s.ok(s.ana, "answer", q, "a b-tree on the session column")
		return convScene{
			convCall: convBy(s.ana, "answer", q, "a hash index"),
			message:  []string{q, "a b-tree on the session column"},
		}
	}},
	// DESIGN 4, rule 6: "A retry-cap question cannot be withdrawn."
	{"withdraw the problem the retry cap raised", api.CodeRefused, func(s *convStage) convScene {
		_, q := s.stuck("Migrate the session store")
		return convScene{
			convCall: convBy(s.b, "answer", q, "it is fine now", "--withdraw"),
			message:  []string{q},
			next:     []string{"--for"},
		}
	}},

	// --- how a command line is read -----------------------------------------------------

	// DESIGN 7: "unknown `--flags` are a `usage` error that names the nearest defined flag".
	{"an unknown flag", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "claim", "--nxt"), message: []string{"--nxt"}, next: []string{"--next"}}
	}},
	{"a flag given twice", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--why", "it is too small", "--why", "p95 is over budget"), message: []string{"--why"}}
	}},
	{"a flag whose value was forgotten", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--why", "--new"), message: []string{"--why", "--new"}}
	}},
	{"a flag with one dash", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "ready", "-limit", "5"), message: []string{"-limit"}}
	}},
	// DESIGN 7: "Syntax: `bycatch <command> [arguments] [flags]`".
	{"a flag before the command", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "--next", "claim"), message: []string{"--next", "claim"}}
	}},
	{"a command there is not", api.CodeUsage, func(s *convStage) convScene {
		id := s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "close", id), message: []string{"close"}}
	}},
	{"a limit below zero", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "ready", "--limit", "-1"), message: []string{"--limit"}}
	}},

	// --- reads --------------------------------------------------------------------------

	// SPEC: "`query` | read-only SQL over documented views". DESIGN 5: "exactly one
	// statement whose first keyword is SELECT, WITH or VALUES; anything after the first
	// top-level `;` is a `usage` error."
	{"a query that would change the store", api.CodeUsage, func(s *convStage) convScene {
		s.task(s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "query", "DELETE FROM tasks"), message: []string{"DELETE"}}
	}},
	{"two statements in one query", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "query", "SELECT ref FROM tasks; SELECT ref FROM questions")}
	}},
	{"a query over a column there is not", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "query", "SELECT nope FROM tasks"), message: []string{"nope"}}
	}},
	// DESIGN 5: "`--push` POSTs … to the URL in `BYCATCH_WEBHOOK_URL`, from the client side.
	// The URL is read from the environment only".
	{"a digest pushed with no webhook configured", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "digest", "--push"), next: []string{project.EnvWebhookURL}}
	}},
	{"a digest with a window that is no duration", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "digest", "--since", "yesterday"), message: []string{"--since", "yesterday"}}
	}},

	// --- the caller's surroundings ------------------------------------------------------

	// DESIGN 2: "No project found is a `not_found` error. Its hints say where it looked
	// and that the command belongs inside the repository; `bycatch init` is mentioned last".
	{"a command outside any repository", api.CodeNotFound, func(s *convStage) convScene {
		lost := s.outside()
		return convScene{convCall: convBy(lost, "claim", "--next"), first: lost.Dir, last: brand.Cmd("init")}
	}},
	// DESIGN 2, the identity table: kind is "person" or "agent".
	{"a caller that says it is a robot", api.CodeUsage, func(s *convStage) convScene {
		robot := s.w.Actor("claude-code", "robot", "sess-r")
		return convScene{convCall: convBy(robot, "prime"), message: []string{project.EnvActorKind, "robot"}, next: []string{api.KindPerson, api.KindAgent}}
	}},
	// DESIGN 2: "An unknown key in `.bycatch.toml` … is an error that says so."
	{"a project file with a key it does not know", api.CodeUsage, func(s *convStage) convScene {
		odd := s.w.Actor("claude-code", "agent", "sess-o")
		file := filepath.Join(odd.Dir, brand.ProjectFile())
		data, err := os.ReadFile(file)
		if err == nil {
			err = os.WriteFile(file, append(data, "colour = \"blue\"\n"...), 0o644)
		}
		if err != nil {
			s.t.Fatal(err)
		}
		return convScene{convCall: convBy(odd, "ready"), message: []string{brand.ProjectFile(), "colour"}}
	}},

	// --- setting up ---------------------------------------------------------------------

	// DESIGN 9: "`--only claude` or `--only codex` limits it to one harness".
	{"init for a harness it does not set up", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "init", "--only", "vim"), message: []string{"vim"}, next: []string{"claude", "codex"}}
	}},
	{"init --remove with a name for the backlog", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "init", "--remove", "--project", "another-backlog"), message: []string{"--project", "--remove"}}
	}},
	// DESIGN 8: "Default bind `127.0.0.1:7878`; `--addr 127.0.0.1:0` picks a free port."
	{"serve on an address that is none", api.CodeUsage, func(s *convStage) convScene {
		// A token and a data directory of its own keep the attempt to itself.
		s.ana.Env(project.EnvServeTokens, "a-token-for-this-test-only")
		data := filepath.Join(s.t.TempDir(), "served")
		return convScene{convCall: convBy(s.ana, "serve", "--addr", "not-an-address", "--data", data), message: []string{"not-an-address"}}
	}},
}

// TestConvMistakes: SPEC "Done when" 7, "Errors say what to do next."
//
// Each mistake of the table is made in a backlog of its own, in local mode and through
// the server. It has to end with an error of the expected class, in both forms (see
// convFails); the error has to leave the backlog as it was (internal/api: "An operation
// that fails changes nothing."); and its hints have to say what to do next (see
// convCheckHints): where SPEC or DESIGN name the next step, that step is among them.
func TestConvMistakes(t *testing.T) {
	if len(convMistakes) < 25 {
		t.Fatalf("the table holds %d mistakes; it is meant to hold at least 25", len(convMistakes))
	}
	for _, mode := range convModes {
		t.Run(mode.String(), func(t *testing.T) {
			for _, m := range convMistakes {
				t.Run(m.what, func(t *testing.T) {
					t.Parallel()
					s := convNewStage(t, bintest.NewWorld(t, mode))
					watcher := s.w.Actor("lin", "person", "lin-terminal")
					sc := m.scene(s)

					before := watcher.Run("export", "--json").OK().Stdout
					e := convFails(t, sc.convCall, m.class)
					after := watcher.Run("export", "--json").OK().Stdout
					if before != after {
						t.Errorf("%s failed and still changed the backlog.\n--- export before\n%s--- export after\n%s", sc.line(), before, after)
					}
					t.Logf("$ %s\nerror (%s, exit %d): %s\n  try: %s", sc.line(), e.Code, e.Code.ExitCode(), e.Message, strings.Join(e.Hints, "\n  try: "))

					for _, part := range sc.message {
						if !strings.Contains(e.Message, part) {
							t.Errorf("%s: the message does not say %q: %s", sc.line(), part, e.Message)
						}
					}
					if len(e.Hints) > 0 {
						// internal/api: "A hint never suggests bypassing a guard as the first
						// step." The two flags that speak for someone else are the bypasses.
						if m.class == api.CodeRefused && (strings.Contains(e.Hints[0], "--for") || strings.Contains(e.Hints[0], "--self-check")) {
							t.Errorf("%s: the first hint of a refusal is the step that respects the guard, got %q", sc.line(), e.Hints[0])
						}
						if sc.first != "" && !strings.Contains(e.Hints[0], sc.first) {
							t.Errorf("%s: the first hint has to hold %q, got %q", sc.line(), sc.first, e.Hints)
						}
						if sc.last != "" && !strings.Contains(e.Hints[len(e.Hints)-1], sc.last) {
							t.Errorf("%s: the last hint has to hold %q, got %q", sc.line(), sc.last, e.Hints)
						}
					}
					for _, step := range sc.next {
						if !slices.ContainsFunc(e.Hints, func(h string) bool { return strings.Contains(h, step) }) {
							t.Errorf("%s: no hint says %q: %q", sc.line(), step, e.Hints)
						}
					}
					if sc.check != nil {
						if err := sc.check(e); err != nil {
							t.Errorf("%s: %v", sc.line(), err)
						}
					}
					convCheckHints(t, sc.convCall, e)
					if sc.then != nil {
						sc.then()
					}
				})
			}
		})
	}
}

// ---------------------------------------------------------------------------------------
// The other conventions of the command line
// ---------------------------------------------------------------------------------------

// TestConvTextMayStartWithADash: what is not a mistake. DESIGN section 7, "Parsing": "A
// caller with no memory will write free text that starts with a dash, so one pre-pass
// runs before pflag: an argument is a flag only if it has the form `--name` or
// `--name=value` with a name the command defines, or is `-h`; anything else that starts
// with `-` is a positional; a lone `-` where TEXT is expected reads the text from stdin".
// And the syntax line: "flags anywhere".
func TestConvTextMayStartWithADash(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		id := s.task(s.a, "Port the importer to the new parser")

		// A note written as a bullet list, and one that is a rule.
		list := "- tried the v2 branch\n- it fails on empty input"
		s.ok(s.a, "note", id, list)
		s.ok(s.a, "note", id, "---")
		// A title that names another tool's flag, and values that start with a dash.
		var filed api.AddResult
		s.a.JSON(&filed, "add", "-race flag breaks the build", "--why", "-count=50 shows it within a minute",
			"--done-when", "- go test -race ./... passes", "--new").OK()
		if filed.Created == nil || filed.Created.Title != "-race flag breaks the build" {
			t.Fatalf("a title that starts with a dash is a title, got %+v", filed)
		}
		// A lone - reads the text from stdin, whatever the text starts with.
		s.a.RunStdin("--no-verify is what the commit hook needs\n", "note", id, "-").OK()
		// Flags go anywhere: here before the id and the text.
		s.ok(s.a, "note", "--decision", id, "keep the v1 importer until March")

		var brief api.ShowResult
		s.a.JSON(&brief, "show", id, "--notes", "all").OK()
		bodies := map[string]string{}
		for _, note := range brief.Brief.Notes {
			bodies[note.Body] = note.Kind
		}
		for body, kind := range map[string]string{
			list:  api.NoteProgress,
			"---": api.NoteProgress,
			"--no-verify is what the commit hook needs": api.NoteProgress,
			"keep the v1 importer until March":          api.NoteDecision,
		} {
			if bodies[body] != kind {
				t.Errorf("want a %s note that reads %q; the notes are %q", kind, body, bodies)
			}
		}
		var other api.ShowResult
		s.a.JSON(&other, "show", filed.Created.ID).OK()
		task := other.Brief.Task
		if task.Why != "-count=50 shows it within a minute" || len(task.DoneWhen) != 1 || task.DoneWhen[0].Text != "- go test -race ./... passes" {
			t.Errorf("values that start with a dash are values, got why %q and done-when %+v", task.Why, task.DoneWhen)
		}
	})
}

// TestConvSafeToRetry: SPEC "Conventions", "Safe to retry: repeating `claim` or `done`
// from the same session changes nothing." DESIGN 5: "Same session again: `Already`,
// renewed, nothing else changes" and "Same session repeating `done` on a task it closed:
// `Already`."
func TestConvSafeToRetry(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		id := s.task(s.a, "Rotate the staging token")
		dump := func() string { return s.ana.Run("export", "--json").OK().Stdout }

		var first, again api.ClaimResult
		s.a.JSON(&first, "claim", id).OK()
		claimed := dump()
		s.a.JSON(&again, "claim", id).OK()
		if !first.Claimed || first.Already || !again.Claimed || !again.Already {
			t.Errorf("the first claim takes the task and the second finds it taken already: %+v, then %+v", first, again)
		}
		if again.Brief == nil || again.Brief.Task.ID != id {
			t.Errorf("the repeated claim still carries the brief of %s: %+v", id, again.Brief)
		}
		if now := dump(); now != claimed {
			t.Errorf("repeating claim changed the backlog.\n--- before\n%s--- after\n%s", claimed, now)
		}

		var closed, repeat api.DoneResult
		outcome := []string{"--outcome", "the staging token is rotated", "--evidence", "CI run 4711 is green with the new token"}
		s.a.JSON(&closed, append([]string{"done", id}, outcome...)...).OK()
		done := dump()
		s.a.JSON(&repeat, append([]string{"done", id}, outcome...)...).OK()
		if closed.Already || !repeat.Already || repeat.Task.Status != api.StatusDone {
			t.Errorf("the first done closes the task and the second finds it closed already: %+v, then %+v", closed, repeat)
		}
		if now := dump(); now != done {
			t.Errorf("repeating done changed the backlog.\n--- before\n%s--- after\n%s", done, now)
		}
	})
}

// TestConvSmallOutputsByDefault: SPEC "Conventions", "Small default outputs, with
// `--limit` and `--max-tokens` to change them." DESIGN 7: "List commands also take
// `--limit N`; `show`, `claim` and `prime` take `--max-tokens N`." The defaults are in
// DESIGN 5: ready 10, the top of the queue in prime 5, query 50 rows, a brief 1500 tokens.
func TestConvSmallOutputsByDefault(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		const filed = 12
		long := strings.Repeat("The importer reads the whole file into memory before it parses the first line. ", 60)
		var first string
		for i := 1; i <= filed; i++ {
			id := s.task(s.a, fmt.Sprintf("Importer work package %02d", i), "--why", long)
			if i == 1 {
				first = id
			}
		}

		// ready: ten by default, and the total says how many there are.
		var queue api.ReadyResult
		s.b.JSON(&queue, "ready").OK()
		if len(queue.Tasks) != 10 || queue.Total != filed {
			t.Errorf("ready lists 10 of %d by default, got %d of %d", filed, len(queue.Tasks), queue.Total)
		}
		// DESIGN 7 shows the first line: "ready 14, showing 3".
		if text := s.b.Run("ready").OK().Stdout; !strings.HasPrefix(text, fmt.Sprintf("ready %d, showing 10\n", filed)) {
			t.Errorf("the first line of ready counts the queue and what is shown:\n%s", text)
		}
		queue = api.ReadyResult{}
		s.b.JSON(&queue, "ready", "--limit", "3").OK()
		if len(queue.Tasks) != 3 || queue.Total != filed || queue.Tasks[0].ID != first {
			t.Errorf("ready --limit 3 lists the first 3 of %d, %s first, got %+v", filed, first, queue)
		}
		queue = api.ReadyResult{}
		s.b.JSON(&queue, "ready", "--limit", "50").OK()
		if len(queue.Tasks) != filed {
			t.Errorf("ready --limit 50 lists all %d, got %d", filed, len(queue.Tasks))
		}

		// prime: the top five of the queue, and the total.
		var brief api.PrimeResult
		s.b.JSON(&brief, "prime").OK()
		if len(brief.Ready) != 5 || brief.ReadyTotal != filed {
			t.Errorf("prime lists the top 5 of %d by default, got %d of %d", filed, len(brief.Ready), brief.ReadyTotal)
		}
		brief = api.PrimeResult{}
		s.b.JSON(&brief, "prime", "--limit", "2").OK()
		if len(brief.Ready) != 2 || brief.ReadyTotal != filed {
			t.Errorf("prime --limit 2 lists 2 of %d, got %d of %d", filed, len(brief.Ready), brief.ReadyTotal)
		}

		// query: --limit cuts the rows and the result says so.
		var rows api.QueryResult
		s.b.JSON(&rows, "query", "SELECT ref FROM tasks ORDER BY id", "--limit", "5").OK()
		if len(rows.Rows) != 5 || !rows.Truncated {
			t.Errorf("query --limit 5 over %d tasks gives 5 rows and says it was cut, got %d rows, truncated %v", filed, len(rows.Rows), rows.Truncated)
		}

		// show: the brief stays inside its budget by leaving out what is least needed,
		// and says what went. "Never cut: the title, done-when, …".
		for i := 1; i <= 6; i++ {
			s.ok(s.a, "note", first, fmt.Sprintf("progress %d: %s", i, long[:400]))
		}
		var whole, small, all api.ShowResult
		s.b.JSON(&whole, "show", first, "--max-tokens", "100000").OK()
		s.b.JSON(&small, "show", first, "--max-tokens", "200").OK()
		s.b.JSON(&all, "show", first, "--max-tokens", "200", "--notes", "all").OK()
		if whole.Brief.Omitted != nil || len(whole.Brief.Notes) != 6 || whole.Brief.Task.Why != strings.TrimSpace(long) {
			t.Errorf("with a budget that holds everything nothing is left out, got omitted %+v, %d notes", whole.Brief.Omitted, len(whole.Brief.Notes))
		}
		cut := small.Brief
		if cut.Omitted == nil || (cut.Omitted.Notes == 0 && !cut.Omitted.WhyCut) {
			t.Errorf("with --max-tokens 200 the brief leaves something out and says what, got omitted %+v", cut.Omitted)
		}
		if cut.Task.Title != whole.Brief.Task.Title || len(cut.Task.DoneWhen) != 1 {
			t.Errorf("the title and the done-when are never cut, got %q and %+v", cut.Task.Title, cut.Task.DoneWhen)
		}
		if len(cut.Notes) >= 6 || len(cut.Task.Why) >= len(whole.Brief.Task.Why) {
			t.Errorf("the smaller budget gives a smaller brief: %d notes, a why of %d characters", len(cut.Notes), len(cut.Task.Why))
		}
		// "`Notes = -1` (`--notes all`) exempts notes from the cut."
		if len(all.Brief.Notes) != 6 {
			t.Errorf("--notes all lists all 6 notes whatever the budget, got %d", len(all.Brief.Notes))
		}
		// DESIGN 7 shows the line that says what went: "omitted  2 notes · see: bycatch show
		// T-41 --notes all".
		text := s.b.Run("show", first, "--max-tokens", "200").OK().Stdout
		if !strings.Contains(text, "omitted") || !strings.Contains(text, brand.Cmd("show", first, "--notes", "all")) {
			t.Errorf("the brief says what it left out and how to see it:\n%s", text)
		}
	})
}

// TestConvIDsAreTypable: SPEC "Model", "IDs are short and typable, such as T-41 and Q-7."
// DESIGN section 3: "Commands accept `T-41`, `t-41`, `T41` and, where the kind is known,
// `41`."
func TestConvIDsAreTypable(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		id := s.task(s.a, "Rotate the staging token")
		number := strings.TrimPrefix(id, "T-")
		if number == id || number == "" {
			t.Fatalf("a task id looks like T-41, got %q", id)
		}

		// show takes any kind of id, so the letter says which; its case and the dash
		// are the caller's to choose.
		for _, spelling := range []string{id, strings.ToLower(id), "T" + number, "t" + number} {
			var res api.ShowResult
			s.b.JSON(&res, "show", spelling).OK()
			if res.Brief == nil || res.Brief.Task.ID != id {
				t.Errorf("show %s shows %+v, want the brief of %s", spelling, res, id)
			}
		}
		// Where only a task can be meant, the number is enough: as an argument and as
		// the value of a flag.
		var claimed api.ClaimResult
		s.a.JSON(&claimed, "claim", number).OK()
		if claimed.Brief == nil || claimed.Brief.Task.ID != id {
			t.Errorf("claim %s claims %+v, want %s", number, claimed.Brief, id)
		}
		later := s.task(s.a, "Document the export flag", "--blocked-by", number)
		var brief api.ShowResult
		s.b.JSON(&brief, "show", later).OK()
		if len(brief.Brief.BlockedBy) != 1 || brief.Brief.BlockedBy[0].ID != id {
			t.Errorf("--blocked-by %s makes %s wait for %+v, want %s", number, later, brief.Brief.BlockedBy, id)
		}
		// And where only a question can be meant.
		q := s.asked(s.a, id, "Keep the v1 API, or may it break?")
		var answered api.AnswerResult
		s.ana.JSON(&answered, "answer", strings.TrimPrefix(q, "Q-"), "Keep v1 until March").OK()
		if answered.Question.ID != q || answered.Question.Status != api.QuestionAnswered {
			t.Errorf("answer %s answers %+v, want %s", strings.TrimPrefix(q, "Q-"), answered.Question, q)
		}
	})
}

// TestConvDurations: DESIGN section 7, "Durations accept Go syntax plus `d` for days
// (`36h`, `3d`)." The two flags that take one are `claim --ttl` and `digest --since`;
// without them the claim lasts 8 hours (DESIGN 4, rule 2: "Default TTL: **8 hours**")
// and the digest looks back 24 (DESIGN 5: "window `SinceSeconds` (default 24 h) ending
// now").
func TestConvDurations(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		now := w.Now()

		for flag, want := range map[string]time.Duration{"": 8 * time.Hour, "3d": 72 * time.Hour, "36h": 36 * time.Hour, "1h30m": 90 * time.Minute} {
			id := s.task(s.a, "Rotate the staging token, "+flag)
			args := []string{"claim", id}
			if flag != "" {
				args = append(args, "--ttl", flag)
			}
			var res api.ClaimResult
			s.a.JSON(&res, args...).OK()
			if res.Brief == nil || res.Brief.Task.Claim == nil || !res.Brief.Task.Claim.ExpiresAt.Equal(now.Add(want)) {
				t.Errorf("%s: the claim ends %v after it was made; got %+v", convLine(args), want, res.Brief)
			}
		}
		for flag, want := range map[string]time.Duration{"": 24 * time.Hour, "3d": 72 * time.Hour, "36h": 36 * time.Hour} {
			args := []string{"digest"}
			if flag != "" {
				args = append(args, "--since", flag)
			}
			var res api.DigestResult
			s.ana.JSON(&res, args...).OK()
			if !res.Until.Equal(now) || !res.Since.Equal(now.Add(-want)) {
				t.Errorf("%s: the window is the %v up to now; got %v to %v", convLine(args), want, res.Since, res.Until)
			}
		}
	})
}

// TestConvReasonGoesThreeWays: DESIGN section 7, "`--because` and `--reason` are aliases
// of each other on `reopen` and `cancel`, and both accept the text as a positional."
// DECISIONS: "a caller with no memory guesses each of these".
func TestConvReasonGoesThreeWays(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		ways := map[string][]string{
			"as an argument": {"the nightly export still times out"},
			"with --reason":  {"--reason", "the nightly export still times out"},
			"with --because": {"--because", "the nightly export still times out"},
		}
		for how, text := range ways {
			// cancel: the reason is on the event. DESIGN 4, rule 7: "event `cancel` with
			// the reason".
			id := s.task(s.a, "Shorten the nightly export, canceled "+how)
			var canceled api.CancelResult
			s.a.JSON(&canceled, append([]string{"cancel", id}, text...)...).OK()
			if canceled.Task.Status != api.StatusCanceled {
				t.Errorf("cancel, the text %s: %s is %s", how, id, canceled.Task.Status)
			}
			var dump api.ExportResult
			s.ana.JSON(&dump, "export").OK()
			if !slices.ContainsFunc(dump.Events, func(e api.Event) bool {
				return e.Op == "cancel" && e.Task == id && strings.Contains(string(e.Data), "the nightly export still times out")
			}) {
				t.Errorf("cancel, the text %s: no cancel event on %s carries the reason", how, id)
			}

			// reopen: the failure is kept as a problem note. DESIGN 5: "appends a problem
			// note with it".
			done := s.finished(s.a, "Shorten the nightly export, reopened "+how, "the export finishes in four minutes")
			var reopened api.ReopenResult
			s.b.JSON(&reopened, append([]string{"reopen", done}, text...)...).OK()
			if reopened.Task.Status != api.StatusOpen {
				t.Errorf("reopen, the text %s: %s is %s", how, done, reopened.Task.Status)
			}
			var brief api.ShowResult
			s.b.JSON(&brief, "show", done, "--notes", "all").OK()
			if !slices.ContainsFunc(brief.Brief.Notes, func(n api.Note) bool {
				return n.Kind == api.NoteProblem && strings.Contains(n.Body, "the nightly export still times out")
			}) {
				t.Errorf("reopen, the text %s: no problem note on %s carries the failure: %+v", how, done, brief.Brief.Notes)
			}
		}
	})
}
