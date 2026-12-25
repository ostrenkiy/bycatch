package scenario

// The command-line conventions, through the built binary.
//
// Every command has `--help` that fits one screen and a `--json` output, and errors say what
// to do next. DESIGN section 7 makes that exact: the command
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
	"io/fs"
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
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/oldtracker"
	"github.com/ostrenkiy/bycatch/internal/oldtracker/oldtrackertest"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// convModes are the two ways a command reaches the inbox. A convention holds in both.
var convModes = []bintest.Mode{bintest.Local, bintest.Served}

// ---------------------------------------------------------------------------------------
// The stage: one fresh inbox and the callers that use it
// ---------------------------------------------------------------------------------------

// convStage is a fresh inbox with the three kinds of caller the conventions are tried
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
	s := &convStage{
		t:   t,
		w:   w,
		a:   w.Actor("claude-code", "agent", "sess-a"),
		b:   w.Actor("codex", "agent", "sess-b"),
		ana: w.Actor("ana", "person", "ana-terminal"),
	}
	for _, who := range []*bintest.Actor{s.a, s.b, s.ana} {
		loopOn(t, who, "")
	}
	return s
}

// outside returns a caller whose directory belongs to no project.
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
	// Three are left off the full screen: everybody tries version as a flag, hook is written
	// into settings and typed by nobody, and export is named to whoever has something for it.
	unlisted := []string{"hook", "version", "export"}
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

// TestConvHelpFitsOneScreen: DESIGN section 7, "`--help` for every command fits 24 lines of 80 columns".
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
// have: the results of --json are typed, and nothing is beside them.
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
//	"Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 5 refused · 6 conflict"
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
	want := "error: " + e.Message + "\n"
	for _, hint := range e.Hints {
		want += "  try: " + hint + "\n"
	}
	if x.Stderr != want {
		t.Errorf("%s: stderr has to be the error and one try line for each of its hints.\n--- got\n%s--- want\n%s", c.line(), x.Stderr, want)
	}
	return e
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
		{"run `" + n + " init` in the repository that should get an inbox", []string{run("init")}},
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
	into  any          // the typed result of the run that succeeds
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
	"sort":  "TestLoopSortFollowsTheConventions",
	// It needs what an old version left, on the computer of whoever runs it.
	"export": "TestConvExport",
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
		id := loopNote(s.t, s.a, "Rotate the staging token")
		var res struct {
			Leftovers loop.State `json:"leftovers"`
		}
		return convPair{
			ok: convBy(s.b, "prime"), into: &res,
			seen: func() error {
				if len(res.Leftovers.Unsorted) != 1 || res.Leftovers.Unsorted[0].Ref != id {
					return fmt.Errorf("want %s alone among the unsorted, got %+v", id, res)
				}
				return nil
			},
			// DESIGN 2: "No project found is a `not_found` error."
			fail: convBy(s.outside(), "prime"), class: api.CodeNotFound,
		}
	}},
	{"add", func(s *convStage) convPair {
		var res loop.Entry
		return convPair{
			ok: convBy(s.a, "add", "The login test fails now and then", "--why", "seen twice"), into: &res,
			seen: func() error {
				if res.Ref == "" || res.Why != "seen twice" || res.Session != "sess-a" {
					return fmt.Errorf("want the leftover as it was noted, got %+v", res)
				}
				return nil
			},
			fail: convBy(s.a, "add", "--why", "it fails about one run in ten"), class: api.CodeUsage,
		}
	}},
	{"show", func(s *convStage) convPair {
		id := loopNote(s.t, s.a, "Rotate the staging token")
		var res map[string]map[string]any
		return convPair{
			ok: convBy(s.b, "show", id), into: &res,
			seen: func() error {
				if res["item"]["id"] != id || res["item"]["title"] != "Rotate the staging token" {
					return fmt.Errorf("want the note %s, got %+v", id, res)
				}
				return nil
			},
			fail: convBy(s.b, "show", "B-9999"), class: api.CodeNotFound,
		}
	}},
	{"groom", func(s *convStage) convPair {
		var res struct {
			Guide string `json:"guide"`
		}
		return convPair{
			ok: convBy(s.b, "groom"), into: &res,
			seen: func() error {
				if !strings.Contains(res.Guide, "a person") {
					return fmt.Errorf("want the guide for a clean-up, got %+v", res)
				}
				return nil
			},
			fail: convBy(s.b, "groom", "--every", "sometimes"), class: api.CodeUsage,
		}
	}},
	{"health", func(s *convStage) convPair {
		// It reads a folder of task files and never an inbox,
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
		loopNote(s.t, s.a, "Rotate the staging token")
		var res loop.Caught
		return convPair{
			ok: convBy(s.ana, "digest"), into: &res,
			seen: func() error {
				if !res.Until.Equal(s.w.Now()) || res.Noted != 1 || res.Open != 1 {
					return fmt.Errorf("want one leftover caught up to %v and still there, got %+v", s.w.Now(), res)
				}
				return nil
			},
			fail: convBy(s.ana, "digest", "--since", "yesterday"), class: api.CodeUsage,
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

// TestConvEveryCommandHasJSON: compact text by default, and `--json` on every
// command.
//
// For every command the root help lists: a successful run with --json prints exactly one
// JSON document on stdout, and it is the typed result with no field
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

// TestConvExport is the row of `export`, on a computer where v0.4.0 has left a tracker.
func TestConvExport(t *testing.T) {
	s := convNewStage(t, bintest.NewWorld(t, bintest.Local))
	nothing := convBy(s.ana, "export")
	convCheckHints(t, nothing, convFails(t, nothing, api.CodeNotFound))

	oldtrackertest.Put(t, s.w.DataDir, s.w.Project)
	r := s.ana.Run("export", "--json").OK()
	var res oldtracker.Everything
	if err := convStrict(r.Stdout, &res); err != nil {
		t.Fatalf("export --json: %v\n%s", err, convDump(r))
	}
	if res.Project != s.w.Project || len(res.Tasks) != 4 || len(res.Questions) != 2 || len(res.Lessons) != 1 {
		t.Errorf("export --json: want all that is in the file, got %+v", res)
	}
	extra := convBy(s.ana, "export", "everything")
	convCheckHints(t, extra, convFails(t, extra, api.CodeUsage))
}

// TestConvHookNeverFailsAndTakesJSON is the row of `hook`, the one command that never
// fails.
//
// Without --json its output is injected into a session, "plain text that never starts
// with `{` or `[`" (DESIGN section 9). It cannot fail, section 5: "The CLI wrapper never
// fails a harness session: on any error it prints at most one factual line and exits 0."
//
// Every command has a `--json` output, and the design owner decided that this holds for
// the hook too: with --json it prints exactly one
// document, the typed result of its operation, or {"error":{…}} on a failure, and it
// still exits 0.
func TestConvHookNeverFailsAndTakesJSON(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		s := convNewStage(t, w)
		id := loopNote(t, s.a, "Rotate the staging token")
		start := fmt.Sprintf(`{"session_id":"sess-a","cwd":%q,"hook_event_name":"SessionStart","source":"startup"}`, s.a.Dir)
		end := fmt.Sprintf(`{"session_id":"sess-a","cwd":%q,"hook_event_name":"SessionEnd","reason":"other"}`, s.a.Dir)

		// The offer to clean up is made once, and is not what this test is about.
		s.a.Run("groom", "--later").OK()

		// The ordinary use: text for a session to read.
		r := s.a.RunStdin(start, "hook", "session-start", "--harness", "claude-code").OK()
		if text := strings.TrimSpace(r.Stdout); text == "" || text[0] == '{' || text[0] == '[' {
			t.Errorf("hook session-start prints plain text that never starts with { or [, got:\n%s", r.Stdout)
		}
		if !strings.Contains(r.Stdout, id) {
			t.Errorf("hook session-start prints what waits, %s:\n%s", id, r.Stdout)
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
		// every session also runs where there is no project, and has nothing to say there.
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
		var primed struct {
			Leftovers loop.State `json:"leftovers"`
		}
		if err := json.Unmarshal([]byte(r.Stdout), &primed); err != nil || strings.Count(r.Stdout, "\n") != 1 {
			t.Errorf("hook session-start --json prints one JSON document (%v):\n%s", err, r.Stdout)
		} else if len(primed.Leftovers.Unsorted) != 1 || primed.Leftovers.Unsorted[0].Ref != id {
			t.Errorf("hook session-start --json is the result of prime, with %s:\n%s", id, r.Stdout)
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
// DESIGN section 7: "Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 5 refused · 6
// conflict". (`check` has a code of its own for what it finds: TestCheckOnACleanComputer.)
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

		// 0 ok: an empty inbox is no failure, and a leftover is noted.
		s.b.Run("sort").Exit(api.ExitOK)
		id := loopNote(t, s.a, "Rotate the staging token")

		// 3 not found: an id nobody was given.
		class(t, s.b.JSON(nil, "sort", "B-9999", "--done"), api.ExitNotFound, api.CodeNotFound)

		// 2 usage: an entry goes home only with a kind.
		class(t, s.b.JSON(nil, "sort", id, "--send"), api.ExitUsage, api.CodeUsage)

		// 6 conflict: another session has dropped it, and this one says that it is done.
		s.a.Run("sort", id, "--drop").OK()
		class(t, s.b.JSON(nil, "sort", id, "--done"), api.ExitConflict, api.CodeConflict)

		// 5 refused: a repository that nobody has let in.
		stranger := w.Stranger("codex", "agent", "sess-x")
		loopOn(t, stranger, "")
		class(t, stranger.JSON(nil, "sort"), api.ExitRefused, api.CodeRefused)
	})

	// 1 failure: what is wrong lies outside the inbox. Three ordinary cases.
	t.Run("1 the server is not running", func(t *testing.T) {
		// DESIGN section 8: "An unreachable server is `unavailable` with a hint naming
		// the URL." internal/api: "store busy or server unreachable; safe to retry".
		w := bintest.NewWorld(t, bintest.Local)
		a := w.Actor("claude-code", "agent", "sess-a")
		loopOn(t, a, "")
		url := "http://" + convNobodyListens(t)
		a.Env(project.EnvServer, url)
		a.Env(project.EnvToken, "a-token-for-this-test-only")
		e := class(t, a.JSON(nil, "sort"), api.ExitFailure, api.CodeUnavailable)
		if !e.Retryable {
			t.Errorf("an unreachable server is safe to retry; the error does not say so: %+v", e)
		}
		if !slices.ContainsFunc(e.Hints, func(h string) bool { return strings.Contains(h, url) }) {
			t.Errorf("no hint names the address %s: %q", url, e.Hints)
		}
		convCheckHints(t, convBy(a, "sort"), e)
		// The harness has put the record of the actor's repository there; an inbox is
		// what the command would have added.
		if stores := databases(t, w); len(stores) != 0 {
			t.Errorf("with a server configured the command opened a local inbox: %v", stores)
		}
	})
	t.Run("1 the server does not accept the token", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Served)
		a := w.Actor("claude-code", "agent", "sess-a")
		loopOn(t, a, "")
		a.Env(project.EnvToken, "not-a-token-this-server-knows")
		e := class(t, a.JSON(nil, "sort"), api.ExitFailure, api.CodeUnauthorized)
		convCheckHints(t, convBy(a, "sort"), e)
	})
	t.Run("1 the data directory cannot be used", func(t *testing.T) {
		w := bintest.NewWorld(t, bintest.Local)
		a := w.Actor("claude-code", "agent", "sess-a")
		loopOn(t, a, "")
		file := filepath.Join(t.TempDir(), "a-file-not-a-directory")
		if err := os.WriteFile(file, []byte("in the way\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		a.Env(project.EnvDataDir, file)
		r := a.JSON(nil, "sort").Exit(api.ExitFailure)
		e := r.Err()
		if e == nil || e.Code.ExitCode() != api.ExitFailure || len(e.Hints) == 0 {
			t.Fatalf("exit 1 goes with an error of a class that exits 1, and a hint; got %+v", e)
		}
		convCheckHints(t, convBy(a, "sort"), e)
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

// TestConvNoProjectNoInbox: DESIGN section 2, "No project found is a `not_found` error.
// Its hints say where it looked and that the command belongs inside the repository; `Bycatch
// init` is mentioned last, as what adds files to the repository. Nothing ever falls back to
// a default project."
func TestConvNoProjectNoInbox(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	s := convNewStage(t, w)
	lost := s.outside()

	for _, args := range [][]string{{"prime"}, {"add", "The login test fails now and then", "--why", "seen twice"}, {"sort"}, {"export"}} {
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
	// No inbox appeared anywhere: not for a default project, not for any. What the
	// data directory holds is the harness's record of the actor's repository, for the
	// world's own project.
	if stores := databases(t, w); len(stores) != 0 {
		t.Errorf("commands outside any project created %v: something fell back to a default project", stores)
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
// beyond the conventions.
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
// each quotes what DESIGN says of the situation.
var convMistakes = []convMistake{
	// --- noting -------------------------------------------------------------------------

	{"add without a title", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "--why", "the cache is cold after every deploy"), message: []string{"title"}}
	}},
	{"add without the reason", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size"), message: []string{"reason"}, next: []string{"--why"}}
	}},
	{"add with a title that is not in quotes", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Fix", "login", "--why", "it fails"), message: []string{"login"}}
	}},
	{"a kind there is not", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--why", "it is too small", "--kind", "wisdom"), message: []string{"wisdom"}, next: []string{"decision"}}
	}},
	// DESIGN 7: "A caller with no memory will write free text that starts with a dash". Text
	// that has the very form of a flag is taken for one; the error says how to pass it as text.
	{"text that starts with dashes and has the form of a flag", api.CodeUsage, func(s *convStage) convScene {
		return convScene{
			convCall: convBy(s.b, "add", "--wip", "--why", "it is not finished"),
			message:  []string{"--wip"},
			then: func() {
				// Both ways the hint names, followed: after a bare --, and on stdin.
				s.b.Run("add", "--why", "it is not finished", "--", "--wip").OK()
				s.b.RunStdin("--wip\n", "add", "-", "--why", "on stdin").OK()
				n := 0
				for _, e := range loopState(s.t, s.b).Unsorted {
					if e.Title == "--wip" {
						n++
					}
				}
				if n != 2 {
					s.t.Errorf("the text --wip, passed after a bare -- and on stdin, makes two leftovers; found %d", n)
				}
			},
		}
	}},
	// DESIGN 7: "a lone `-` where TEXT is expected reads the text from stdin".
	{"text asked from stdin, and nothing on it", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "-", "--why", "it fails"), message: []string{"stdin"}}
	}},

	// --- sorting ------------------------------------------------------------------------

	{"sort an id that does not exist", api.CodeNotFound, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "sort", "B-9999", "--done"), message: []string{"B-9999"}}
	}},
	{"sort something that is no id", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "sort", "login"), message: []string{"login"}, next: []string{"B-12"}}
	}},
	{"done and drop at once", api.CodeUsage, func(s *convStage) convScene {
		id := loopNote(s.t, s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "sort", id, "--done", "--drop"), message: []string{"--done", "--drop"}}
	}},
	{"send home without an owner", api.CodeUsage, func(s *convStage) convScene {
		id := loopNote(s.t, s.a, "Keep the v1 importer until March", "--kind", "decision")
		return convScene{convCall: convBy(s.b, "sort", id, "--send"), message: []string{id, "owner"}}
	}},
	{"sort what another session has dropped", api.CodeConflict, func(s *convStage) convScene {
		id := loopNote(s.t, s.a, "Rotate the staging token")
		s.a.Run("sort", id, "--drop").OK()
		return convScene{convCall: convBy(s.b, "sort", id, "--done"), message: []string{id}}
	}},

	// --- the old task tracker -----------------------------------------------------------

	{"a command of the old task tracker", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "claim", "--next"), message: []string{"claim", "is gone"}, next: []string{brand.Cmd("prime", "--overview")}}
	}},

	// --- how a command line is read -----------------------------------------------------

	// DESIGN 7: "unknown `--flags` are a `usage` error that names the nearest defined flag".
	{"an unknown flag", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--wy", "it is too small"), message: []string{"--wy"}, next: []string{"--why"}}
	}},
	{"a flag given twice", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--why", "it is too small", "--why", "p95 is over budget"), message: []string{"--why"}}
	}},
	{"a flag whose value was forgotten", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "add", "Tune the cache size", "--why", "--kind", "task"), message: []string{"--why", "--kind"}}
	}},
	{"a flag with one dash", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "sort", "-done", "5"), message: []string{"-done"}}
	}},
	// DESIGN 7: "Syntax: `bycatch <command> [arguments] [flags]`".
	{"a flag before the command", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.b, "--overview", "prime"), message: []string{"--overview", "prime"}}
	}},
	{"a command there is not", api.CodeUsage, func(s *convStage) convScene {
		id := loopNote(s.t, s.a, "Rotate the staging token")
		return convScene{convCall: convBy(s.b, "close", id), message: []string{"close"}}
	}},
	{"a digest with a window that is no duration", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "digest", "--since", "yesterday"), message: []string{"--since", "yesterday"}}
	}},

	// --- the caller's surroundings ------------------------------------------------------

	// DESIGN 2: "No project found is a `not_found` error. Its hints say where it looked
	// and that the command belongs inside the repository; `bycatch init` is mentioned last".
	{"a command outside any repository", api.CodeNotFound, func(s *convStage) convScene {
		lost := s.outside()
		return convScene{convCall: convBy(lost, "sort"), first: lost.Dir, last: brand.Cmd("init")}
	}},
	// DESIGN 2, the identity table: kind is "person" or "agent".
	{"a caller that says it is a robot", api.CodeUsage, func(s *convStage) convScene {
		robot := s.w.Actor("claude-code", "robot", "sess-r")
		loopOn(s.t, robot, "")
		return convScene{convCall: convBy(robot, "prime"), message: []string{project.EnvActorKind, "robot"}, next: []string{api.KindPerson, api.KindAgent}}
	}},
	// DESIGN 2: "An unknown key in `.bycatch.toml` … is an error that says so."
	{"a project file with a key it does not know", api.CodeUsage, func(s *convStage) convScene {
		odd := s.w.Actor("claude-code", "agent", "sess-o")
		loopOn(s.t, odd, "")
		file := filepath.Join(odd.Dir, brand.ProjectFile())
		data, err := os.ReadFile(file)
		if err == nil {
			err = os.WriteFile(file, append(data, "colour = \"blue\"\n"...), 0o644)
		}
		if err != nil {
			s.t.Fatal(err)
		}
		return convScene{convCall: convBy(odd, "sort"), message: []string{brand.ProjectFile(), "colour"}}
	}},

	// --- setting up ---------------------------------------------------------------------

	// DESIGN 9: "`--only claude` or `--only codex` limits it to one harness".
	{"init for a harness it does not set up", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "init", "--only", "vim"), message: []string{"vim"}, next: []string{"claude", "codex"}}
	}},
	{"init --remove with a name for the project", api.CodeUsage, func(s *convStage) convScene {
		return convScene{convCall: convBy(s.ana, "init", "--remove", "--project", "another-name"), message: []string{"--project", "--remove"}}
	}},
	// DESIGN 8: "Default bind `127.0.0.1:7878`; `--addr 127.0.0.1:0` picks a free port."
	{"serve on an address that is none", api.CodeUsage, func(s *convStage) convScene {
		// A token and a data directory of its own keep the attempt to itself.
		s.ana.Env(project.EnvServeTokens, "a-token-for-this-test-only")
		data := filepath.Join(s.t.TempDir(), "served")
		return convScene{convCall: convBy(s.ana, "serve", "--addr", "not-an-address", "--data", data), message: []string{"not-an-address"}}
	}},
}

// TestConvMistakes: errors say what to do next.
//
// Each mistake of the table is made in an inbox of its own, in local mode and through
// the server. It has to end with an error of the expected class, in both forms (see
// convFails); the error has to leave the inbox as it was (internal/api: "An operation
// that fails changes nothing."); and its hints have to say what to do next (see
// convCheckHints): where DESIGN names the next step, that step is among them.
func TestConvMistakes(t *testing.T) {
	if len(convMistakes) < 20 {
		t.Fatalf("the table holds %d mistakes; it is meant to hold at least 20", len(convMistakes))
	}
	for _, mode := range convModes {
		t.Run(mode.String(), func(t *testing.T) {
			for _, m := range convMistakes {
				t.Run(m.what, func(t *testing.T) {
					t.Parallel()
					s := convNewStage(t, bintest.NewWorld(t, mode))
					watcher := s.w.Actor("lin", "person", "lin-terminal")
					loopOn(t, watcher, "")
					sc := m.scene(s)

					before := watcher.Run("sort", "--json").OK().Stdout
					e := convFails(t, sc.convCall, m.class)
					after := watcher.Run("sort", "--json").OK().Stdout
					if before != after {
						t.Errorf("%s failed and still changed the inbox.\n--- before\n%s--- after\n%s", sc.line(), before, after)
					}
					t.Logf("$ %s\nerror (%s, exit %d): %s\n  try: %s", sc.line(), e.Code, e.Code.ExitCode(), e.Message, strings.Join(e.Hints, "\n  try: "))

					for _, part := range sc.message {
						if !strings.Contains(e.Message, part) {
							t.Errorf("%s: the message does not say %q: %s", sc.line(), part, e.Message)
						}
					}
					if len(e.Hints) > 0 {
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
		// A title that names another tool's flag, and a reason that is a bullet list.
		list := "- tried the v2 branch\n- it fails on empty input"
		var noted loop.Entry
		s.a.JSON(&noted, "add", "-race flag breaks the build", "--why", list).OK()
		if noted.Title != "-race flag breaks the build" || noted.Why != list {
			t.Errorf("a title and a reason that start with a dash are what they are, got %+v", noted)
		}
		// A lone - reads the text from stdin, whatever the text starts with. Flags go
		// anywhere: here before the title.
		s.a.RunStdin("--no-verify is what the commit hook needs\n", "add", "--why", "-count=50 shows it", "-").OK()
		if !slices.ContainsFunc(loopState(t, s.b).Unsorted, func(e loop.Entry) bool {
			return e.Title == "--no-verify is what the commit hook needs" && e.Why == "-count=50 shows it"
		}) {
			t.Errorf("the title from stdin is not in the inbox: %+v", loopState(t, s.b).Unsorted)
		}
	})
}

// databases lists the SQLite files under the world's data directory, wherever in it one is
// kept and whatever it is called. None means that no inbox has been created.
func databases(t *testing.T, w *bintest.World) []string {
	t.Helper()
	const magic = "SQLite format 3\x00" // how every SQLite file begins
	var found []string
	err := filepath.WalkDir(w.DataDir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil // no data directory yet, or a file that went away while we looked
		case err != nil:
			return err
		case d.IsDir():
			return nil
		}
		if data, err := os.ReadFile(path); err == nil && bytes.HasPrefix(data, []byte(magic)) {
			found = append(found, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("looking for databases under %s: %v", w.DataDir, err)
	}
	return found
}
