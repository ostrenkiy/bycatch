package cli

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// sampleFlags is a flag set with one flag of each kind the commands use.
func sampleFlags(f *pflag.FlagSet) {
	f.String("why", "", "")
	f.String("because", "", "")
	f.String("parent", "", "")
	f.String("since", "", "")
	f.StringArray("label", nil, "")
	f.StringArray("blocks", nil, "")
	f.IntSlice("drop-done-when", nil, "")
	f.Int("priority", 2, "")
	f.Int("limit", 0, "")
	f.Bool("new", false, "")
	f.Bool("handoff", false, "")
}

// The pre-pass of DESIGN section 7, "Parsing": what is a flag, what is text.
func TestPrepass(t *testing.T) {
	bullets := "- reproduced with -count=50\n- suspect the shared clock"
	tests := []struct {
		name      string
		args      []string
		wantFlags []string
		wantPos   []string
		wantHelp  bool
		wantJSON  bool
		wantErr   string // substring of the usage error
		wantHint  string // substring of one of its hints
	}{
		{name: "nothing", args: nil},
		{name: "plain positionals", args: []string{"T-41", "some text"}, wantPos: []string{"T-41", "some text"}},

		// Free text that starts with a dash is text.
		{name: "a note that is a bullet list", args: []string{"T-41", bullets}, wantPos: []string{"T-41", bullets}},
		{name: "a markdown rule", args: []string{"T-41", "---"}, wantPos: []string{"T-41", "---"}},
		{name: "a lone dash, which will mean stdin", args: []string{"T-41", "-"}, wantPos: []string{"T-41", "-"}},
		{name: "a single-dash word", args: []string{"-race breaks the build"}, wantPos: []string{"-race breaks the build"}},
		{name: "a single-dash word that is also a flag name", args: []string{"-new"}, wantPos: []string{"-new"}},
		{name: "a negative number", args: []string{"-5"}, wantPos: []string{"-5"}},
		{name: "two dashes and a sentence", args: []string{"--force did not help"}, wantPos: []string{"--force did not help"}},
		{name: "two dashes and a space", args: []string{"-- item"}, wantPos: []string{"-- item"}},
		{name: "an em-dash style title", args: []string{"--- break ---"}, wantPos: []string{"--- break ---"}},
		{name: "two dashes and an equals sign", args: []string{"--=x"}, wantPos: []string{"--=x"}},
		{name: "a defined name with text after it is text", args: []string{"--why not use the cache"}, wantPos: []string{"--why not use the cache"}},

		// Flags: --name and --name=value with a defined name, anywhere.
		{name: "a flag and its value", args: []string{"--why", "it fails"}, wantFlags: []string{"--why=it fails"}},
		{name: "a flag with =value", args: []string{"--why=it fails"}, wantFlags: []string{"--why=it fails"}},
		{name: "an empty =value", args: []string{"--why="}, wantFlags: []string{"--why="}},
		{name: "a value with an equals sign", args: []string{"--why=a=b"}, wantFlags: []string{"--why=a=b"}},
		{name: "a value that starts with a dash", args: []string{"--why", "- because of the cache"}, wantFlags: []string{"--why=- because of the cache"}},
		{name: "a value that is a rule", args: []string{"--why", "---"}, wantFlags: []string{"--why=---"}},
		{name: "a value that is a lone dash", args: []string{"--why", "-"}, wantFlags: []string{"--why=-"}},
		{name: "a value that looks like an unknown flag", args: []string{"--why", "--verbose"}, wantFlags: []string{"--why=--verbose"}},
		{name: "a value that is a flag, with =", args: []string{"--why=--new"}, wantFlags: []string{"--why=--new"}},
		{name: "a switch", args: []string{"--new"}, wantFlags: []string{"--new=true"}},
		{name: "a switch takes no next argument", args: []string{"--new", "text"}, wantFlags: []string{"--new=true"}, wantPos: []string{"text"}},
		{name: "a switch set to false", args: []string{"--new=false"}, wantFlags: []string{"--new=false"}},
		{name: "a repeatable flag", args: []string{"--label", "ci", "--label=flaky"}, wantFlags: []string{"--label=ci", "--label=flaky"}},
		{name: "flags before, between and after positionals", args: []string{"--new", "T-41", "--priority", "1", "text", "--why", "x"},
			wantFlags: []string{"--new=true", "--priority=1", "--why=x"}, wantPos: []string{"T-41", "text"}},
		{name: "a negative number as a value", args: []string{"--priority", "-1"}, wantFlags: []string{"--priority=-1"}},

		// A bare -- ends the flags.
		{name: "after -- everything is text", args: []string{"T-41", "--", "--new", "-h", "--json", "--"}, wantPos: []string{"T-41", "--new", "-h", "--json", "--"}},
		{name: "flags before -- still count", args: []string{"--new", "--", "--why"}, wantFlags: []string{"--new=true"}, wantPos: []string{"--why"}},

		// --help, -h and --json.
		{name: "-h", args: []string{"-h"}, wantHelp: true},
		{name: "--help", args: []string{"T-41", "--help"}, wantFlags: []string{"--help=true"}, wantPos: []string{"T-41"}, wantHelp: true},
		{name: "--json", args: []string{"--json", "x"}, wantFlags: []string{"--json=true"}, wantPos: []string{"x"}, wantJSON: true},
		{name: "--json=false", args: []string{"--json=false"}, wantFlags: []string{"--json=false"}},
		{name: "help wins over a mistake before it", args: []string{"--bogus", "--help"}, wantFlags: []string{"--help=true"}, wantHelp: true, wantErr: "unknown flag --bogus"},
		{name: "--json is seen after a mistake", args: []string{"--bogus", "--json"}, wantFlags: []string{"--json=true"}, wantJSON: true, wantErr: "unknown flag --bogus"},

		// Mistakes.
		{name: "an unknown flag names the nearest one", args: []string{"--prio", "1"}, wantPos: []string{"1"}, wantErr: "unknown flag --prio", wantHint: "--priority"},
		{name: "an unknown flag with a value", args: []string{"--becuase=x"}, wantErr: "unknown flag --becuase", wantHint: "--because"},
		{name: "an upper-case flag", args: []string{"--JSON"}, wantErr: "unknown flag --JSON", wantHint: "--json"},
		{name: "an unknown flag says how to pass it as text", args: []string{"--force"}, wantErr: "unknown flag --force", wantHint: "after a bare --"},
		{name: "a flag without its value", args: []string{"T-41", "--why"}, wantPos: []string{"T-41"}, wantErr: "--why needs a value"},
		{name: "a flag followed by another flag", args: []string{"--why", "--new"}, wantFlags: []string{"--new=true"}, wantErr: "--why needs a value, but --new follows it", wantHint: "--why=--new"},
		{name: "a flag followed by the end of flags", args: []string{"--why", "--", "x"}, wantPos: []string{"x"}, wantErr: "--why needs a value"},
		{name: "a single-value flag given twice", args: []string{"--why", "a", "--why", "b"}, wantFlags: []string{"--why=a"}, wantErr: "--why is given twice"},
		{name: "a switch with a value that is no boolean", args: []string{"--new=maybe"}, wantErr: "--new is a switch"},
		{name: "only the first mistake is reported", args: []string{"--bogus", "--why"}, wantErr: "unknown flag --bogus"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := prepass(tt.args, flagSet(&Command{Name: "sample", Flags: sampleFlags}))
			if !reflect.DeepEqual(p.flags, tt.wantFlags) {
				t.Errorf("flags = %q, want %q", p.flags, tt.wantFlags)
			}
			if !reflect.DeepEqual(p.pos, tt.wantPos) {
				t.Errorf("positionals = %q, want %q", p.pos, tt.wantPos)
			}
			if p.help != tt.wantHelp || p.json != tt.wantJSON {
				t.Errorf("help = %v, json = %v; want %v, %v", p.help, p.json, tt.wantHelp, tt.wantJSON)
			}
			switch {
			case tt.wantErr == "" && p.err != nil:
				t.Errorf("unexpected error: %v", p.err)
			case tt.wantErr != "" && p.err == nil:
				t.Errorf("no error, want one about %q", tt.wantErr)
			case tt.wantErr != "":
				if p.err.Code != api.CodeUsage || !strings.Contains(p.err.Message, tt.wantErr) {
					t.Errorf("error = %s %q, want usage about %q", p.err.Code, p.err.Message, tt.wantErr)
				}
				if tt.wantHint != "" && !strings.Contains(strings.Join(p.err.Hints, "\n"), tt.wantHint) {
					t.Errorf("hints %q do not mention %q", p.err.Hints, tt.wantHint)
				}
			}
		})
	}
}

// seen is what a test command read from its arguments.
type seen struct {
	ran  bool
	text string
	why  string
}

// noteLike takes `TEXT [--why TEXT]`, the shape of add.
func noteLike(s *seen) *Command {
	return &Command{
		Name: "note", Help: "usage: {cmd} note TEXT [--why TEXT] [--handoff]",
		Flags: func(f *pflag.FlagSet) {
			f.String("why", "", "")
			f.Bool("handoff", false, "")
		},
		Run: func(c *Context) error {
			a := c.Args()
			s.text = a.Text("text")
			s.why = c.Text("why")
			if err := c.Err(); err != nil {
				return err
			}
			s.ran = true
			return nil
		},
	}
}

// Where a command takes a text: text that starts with a dash, stdin, what is left over.
func TestText(t *testing.T) {
	bullets := "- reproduced with -count=50\n- suspect the shared clock"
	tests := []struct {
		name     string
		args     []string
		stdin    string
		want     seen
		wantErr  string
		wantHint string
	}{
		{name: "a text", args: []string{"bisected to 4e1f"}, want: seen{text: "bisected to 4e1f"}},
		{name: "a bullet list", args: []string{bullets}, want: seen{text: bullets}},
		{name: "a rule as text", args: []string{"---"}, want: seen{text: "---"}},
		{name: "text that looks like a flag, after --", args: []string{"--", "--handoff"}, want: seen{text: "--handoff"}},
		{name: "a lone dash reads stdin", args: []string{"-"}, stdin: "  line one\r\nline two\n\n", want: seen{text: "line one\nline two"}},
		{name: "stdin text may start with a dash", args: []string{"-"}, stdin: bullets + "\n", want: seen{text: bullets}},
		{name: "a text flag reads stdin too", args: []string{"x", "--why", "-"}, stdin: "the reason\n", want: seen{text: "x", why: "the reason"}},
		{name: "stdin is not read unless asked", args: []string{"x"}, stdin: "ignored", want: seen{text: "x"}},

		{name: "nothing at all", args: nil, wantErr: "missing text"},
		{name: "text that was not quoted", args: []string{"fixed", "the", "bug"}, wantErr: `unexpected argument "the"`, wantHint: "in quotes"},
		{name: "a flag with one dash", args: []string{"x", "-handoff"}, wantErr: `unexpected argument "-handoff"`, wantHint: "--handoff"},
		{name: "an unknown flag", args: []string{"x", "--hand-off"}, wantErr: "unknown flag --hand-off", wantHint: "--handoff"},
		{name: "empty text", args: []string{"  "}, wantErr: "the text is empty"},
		{name: "empty stdin", args: []string{"-"}, stdin: " \n", wantErr: "stdin is empty"},
		{name: "stdin asked for twice", args: []string{"-", "--why", "-"}, stdin: "once", wantErr: "stdin can supply one text only"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Stdin = tt.stdin
			var got seen
			r := x.runCmd(noteLike(&got), tt.args...)
			if tt.wantErr != "" {
				if r.Code != api.ExitUsage || got.ran {
					t.Fatalf("exit %d, ran %v; want a usage error\nstderr: %s", r.Code, got.ran, r.Stderr)
				}
				if !strings.Contains(r.Stderr, "error: ") || !strings.Contains(r.Stderr, tt.wantErr) {
					t.Errorf("stderr %q does not report %q", r.Stderr, tt.wantErr)
				}
				if tt.wantHint != "" && !strings.Contains(r.Stderr, tt.wantHint) {
					t.Errorf("stderr %q has no hint about %q", r.Stderr, tt.wantHint)
				}
				// Every usage error ends by pointing at the command's own help.
				if !strings.HasSuffix(r.Stderr, "  try: "+brand.Cmd("note", "--help")+"\n") {
					t.Errorf("stderr should end with the help hint:\n%s", r.Stderr)
				}
				if r.Stdout != "" {
					t.Errorf("stdout = %q, want nothing", r.Stdout)
				}
				return
			}
			if r.Code != api.ExitOK {
				t.Fatalf("exit %d\nstderr: %s", r.Code, r.Stderr)
			}
			tt.want.ran = true
			if got != tt.want {
				t.Errorf("read %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// The other positional shapes: an optional text, a fixed word, nothing.
func TestPositionalShapes(t *testing.T) {
	type read struct{ a, b string }
	shapes := map[string]func(c *Context) read{
		"[TEXT]": func(c *Context) read { return read{a: c.Args().OptText("reason")} },
		"WORD": func(c *Context) read {
			return read{a: c.Args().Word("event", "session-start", "session-end")}
		},
		"none": func(c *Context) read { return read{} },
	}
	tests := []struct {
		shape   string
		args    []string
		want    read
		wantErr string
	}{
		{"[TEXT]", nil, read{}, ""},
		{"[TEXT]", []string{"- a\n- b"}, read{a: "- a\n- b"}, ""},
		{"[TEXT]", []string{"a", "b"}, read{}, `unexpected argument "b"`},

		{"WORD", []string{"session-end"}, read{a: "session-end"}, ""},
		{"WORD", []string{"session-stop"}, read{}, `unknown event "session-stop": want session-start or session-end`},
		{"WORD", nil, read{}, "missing event: session-start or session-end"},

		{"none", nil, read{}, ""},
		{"none", []string{"extra"}, read{}, `unexpected argument "extra"`},
	}
	for _, tt := range tests {
		t.Run(tt.shape+" "+strings.Join(tt.args, " "), func(t *testing.T) {
			x := newTestCLI(t)
			var got read
			ran := false
			cmd := &Command{Name: "shape", Help: "usage: {cmd} shape", Run: func(c *Context) error {
				got = shapes[tt.shape](c)
				if err := c.Err(); err != nil {
					return err
				}
				ran = true
				return nil
			}}
			r := x.runCmd(cmd, tt.args...)
			if tt.wantErr != "" {
				if r.Code != api.ExitUsage || ran || !strings.Contains(r.Stderr, tt.wantErr) {
					t.Errorf("exit %d, ran %v, stderr %q; want a usage error about %q", r.Code, ran, r.Stderr, tt.wantErr)
				}
				return
			}
			if r.Code != api.ExitOK || got != tt.want {
				t.Errorf("exit %d, read %+v, want %+v\nstderr: %s", r.Code, got, tt.want, r.Stderr)
			}
		})
	}
}

func TestFlagAccessors(t *testing.T) {
	type read struct {
		why      string
		labels   []string
		priority int
		hasPrio  bool
		limit    int
		isNew    bool
		since    time.Duration
	}
	tests := []struct {
		name    string
		args    []string
		want    read
		wantErr string
	}{
		{name: "defaults", want: read{priority: 2}},
		{name: "everything", args: []string{"--why", "a, b and c", "--label", "ci,flaky", "--label", "auth", "--priority", "0", "--limit", "5", "--new", "--since", "3d"},
			want: read{why: "a, b and c", labels: []string{"ci,flaky", "auth"},
				priority: 0, hasPrio: true, limit: 5, isNew: true, since: 72 * time.Hour}},
		{name: "a duration in Go syntax", args: []string{"--since", "36h"}, want: read{priority: 2, since: 36 * time.Hour}},
		{name: "a number that is not one", args: []string{"--limit", "many"}, wantErr: `--limit takes a whole number, not "many"`},
		{name: "a negative count", args: []string{"--limit", "-3"}, wantErr: "--limit cannot be negative, got -3"},
		{name: "a repeatable number that is not one", args: []string{"--drop-done-when", "two"}, wantErr: `--drop-done-when takes`},
		{name: "a duration that is not one", args: []string{"--since", "yesterday"}, wantErr: `--since: "yesterday" is not a duration`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			var got read
			cmd := &Command{Name: "flags", Help: "usage: {cmd} flags", Flags: sampleFlags, Run: func(c *Context) error {
				got = read{
					why: c.Str("why"), labels: c.Strs("label"), priority: c.Int("priority"), hasPrio: c.Has("priority"),
					limit: c.Count("limit"), isNew: c.Bool("new"), since: c.Duration("since"),
				}
				return c.Err()
			}}
			r := x.runCmd(cmd, tt.args...)
			if tt.wantErr != "" {
				if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, tt.wantErr) {
					t.Errorf("exit %d, stderr %q; want a usage error about %q", r.Code, r.Stderr, tt.wantErr)
				}
				return
			}
			if r.Code != api.ExitOK || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("exit %d, read %+v\nwant %+v\nstderr: %s", r.Code, got, tt.want, r.Stderr)
			}
		})
	}
}

// Reading a flag the command never declared is a bug in the command; it must not pass
// for an empty value.
func TestUndeclaredFlagIsABug(t *testing.T) {
	x := newTestCLI(t)
	cmd := &Command{Name: "typo", Help: "usage: {cmd} typo", Run: func(c *Context) error {
		_ = c.Str("no-such-flag")
		return nil
	}}
	defer func() {
		v := recover()
		if v == nil || !strings.Contains(v.(string), "--no-such-flag") {
			t.Errorf("reading an undeclared flag: recovered %v, want a panic that names it", v)
		}
	}()
	x.runCmd(cmd)
}

func TestNearest(t *testing.T) {
	flags := []string{"help", "json", "limit", "priority", "parent", "dup-of", "done-when", "drop-done-when", "no-label", "label", "because"}
	reversed := append([]string(nil), flags...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	tests := []struct{ word, want string }{
		{"limt", "limit"},
		{"prio", "priority"}, // an abbreviation beats a closer but unrelated word
		{"priorty", "priority"},
		{"dup", "dup-of"},
		{"dupof", "dup-of"},
		{"done", "done-when"},
		{"donewhen", "done-when"},
		{"labels", "label"},
		{"nolabel", "no-label"},
		{"becuase", "because"},
		{"JSON", "json"},
		{"halp", "help"},
	}
	for _, tt := range tests {
		if got := nearest(tt.word, flags); got != tt.want {
			t.Errorf("nearest(%q) = %q, want %q", tt.word, got, tt.want)
		}
	}
	// Whatever the answer, it is the same every time and does not depend on the order
	// in which a command happens to declare its flags.
	for _, word := range []string{"limt", "prio", "pa", "jsn", "labl"} {
		if a, b := nearest(word, flags), nearest(word, reversed); a != b || a == "" {
			t.Errorf("nearest(%q) = %q and %q for two orders of the same flags", word, a, b)
		}
	}
	// A word that is no slip of the hand from any candidate is a guess at a name there
	// is not. The closest spelling would be unrelated work, so there is no answer.
	for _, word := range []string{"x", "l", "", "zzzzzzzzz", "description", "acceptance", "title", "message", "criteria"} {
		if got := nearest(word, flags); got != "" {
			t.Errorf("nearest(%q) = %q, want no answer", word, got)
		}
	}
	commandNames := append([]string(nil), commandOrder...)
	for _, word := range []string{"search", "list", "merge", "resolve", "lessons", "create", "close"} {
		if got := nearest(word, commandNames); got != "" {
			t.Errorf("nearest(%q) among the commands = %q, want no answer", word, got)
		}
	}
	if got := nearest("x", nil); got != "" {
		t.Errorf("nearest with no candidates = %q", got)
	}
	for _, tt := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"a", "", 1}, {"", "abc", 3}, {"limit", "limit", 0}, {"limt", "limit", 1}, {"kitten", "sitting", 3}} {
		if got := editDistance(tt.a, tt.b); got != tt.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

// The names guessed for a command or a flag lead to something that exists: a command
// line of a registered command, a flag some command defines. No guess is itself a
// command or a flag of the command it is offered on, where it would never be looked up.
func TestGuessesLeadSomewhereReal(t *testing.T) {
	for guess, line := range commandGuesses {
		if registry[guess] != nil {
			t.Errorf("%q is a command, and is listed as a guess for %q", guess, line)
		}
		if name := strings.Fields(line)[0]; registry[name] == nil {
			t.Errorf("the guess %q leads to %q, which is not a command", guess, line)
		}
	}
	for guess, flag := range flagGuesses {
		defined := false
		for _, cmd := range commands() {
			f := flagSet(cmd)
			if f.Lookup(flag) == nil {
				continue
			}
			defined = true
		}
		if !defined {
			t.Errorf("the guess --%s leads to --%s, which no command defines", guess, flag)
		}
	}
}

// A guessed name is answered with the name it has here, not with the closest spelling,
// and a guess nothing is known about with the help alone.
func TestGuessedNames(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string // the first hint
	}{
		{[]string{"list"}, brand.Cmd("sort")},
		{[]string{"search", "uploads"}, brand.Cmd("sort")},
		{[]string{"status"}, brand.Cmd("prime", "--overview")},
		{[]string{"create", "x"}, brand.Cmd("add", "--help")},
		{[]string{"doctor"}, brand.Cmd("check")},
		{[]string{"add", "x", "--description", "y"}, "here that is --why"},

		// A guess for a flag this command does not have is no help here.
		{[]string{"prime", "--description", "y"}, "if --description is text and not a flag, put it after a bare --, or pass - and send the text on stdin"},
		{[]string{"add", "--title", "x"}, "if --title is text and not a flag, put it after a bare --, or pass - and send the text on stdin"},
	} {
		x := newTestCLI(t)
		r := x.run(tt.args...)
		if r.Code != api.ExitUsage {
			t.Errorf("%v: exit %d, want %d\n%s", tt.args, r.Code, api.ExitUsage, r.Stderr)
			continue
		}
		lines := strings.Split(r.Stderr, "\n")
		if len(lines) < 2 || lines[1] != "  try: "+tt.want {
			t.Errorf("%v: stderr\n%swant the first hint %q", tt.args, r.Stderr, tt.want)
		}
		if strings.Contains(r.Stderr, "nearest") {
			t.Errorf("%v: a nearest name is offered for a guess:\n%s", tt.args, r.Stderr)
		}
		if len(x.Fake.Calls) != 0 {
			t.Errorf("%v: the operation ran", tt.args)
		}
	}
}

// An unknown flag on a real command: exit 2, the nearest flag named, the help offered.
func TestUnknownFlagOnACommand(t *testing.T) {
	withFetch(t)
	x := newTestCLI(t)
	r := x.run("fetch", "SELECT 1", "--limt", "5")
	if r.Code != api.ExitUsage || r.Stdout != "" {
		t.Fatalf("exit %d, stdout %q", r.Code, r.Stdout)
	}
	want := "error: unknown flag --limt\n" +
		"  try: the nearest flag is --limit\n" +
		"  try: if --limt is text and not a flag, put it after a bare --, or pass - and send the text on stdin\n" +
		"  try: " + brand.Cmd("fetch", "--help") + "\n"
	if r.Stderr != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", r.Stderr, want)
	}
	if len(x.Fake.Calls) != 0 {
		t.Errorf("the operation ran")
	}
}
