package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The helpers below are what the tests of add, claim, show, note, update, done, reopen,
// cancel, ask and answer share. The core is faked, so each command is tested for the
// two things it owns: the arguments it sends and the text it prints.

// writeArgsCase is one command line and the arguments it has to send.
type writeArgsCase[A any] struct {
	name  string
	args  []string
	stdin string
	want  A
}

// writeArgsTable runs each command line against a core that answers with reply and
// compares the arguments of the one operation it called.
func writeArgsTable[A any](t *testing.T, op string, reply any, cases []writeArgsCase[A]) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Stdin = tt.stdin
			x.Fake.reply(op, reply)
			r := x.run(tt.args...)
			if r.Code != api.ExitOK {
				t.Fatalf("exit %d\nstderr: %s", r.Code, r.Stderr)
			}
			call := x.Fake.only(t)
			if call.Op != op {
				t.Errorf("called %s, want %s", call.Op, op)
			}
			var got A
			call.decodeArgs(t, &got)
			if !reflect.DeepEqual(got, tt.want) {
				want, _ := encodeJSON(tt.want, "")
				t.Errorf("arguments:\n got  %s\n want %s", call.Args, strings.TrimSpace(string(want)))
			}
		})
	}
}

// writeUsageCase is one command line that has to be refused before anything is sent.
type writeUsageCase struct {
	name     string
	args     []string
	stdin    string
	wantErr  string // part of the error line
	wantHint string // part of one hint; "" asks for no more than the help hint
}

// writeUsageTable checks that each command line is a usage error (exit 2) that says
// what is wrong and what to do, ends by naming the command's help, prints nothing on
// stdout and never reaches the core.
func writeUsageTable(t *testing.T, cmd string, cases []writeUsageCase) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Stdin = tt.stdin
			r := x.run(tt.args...)
			if r.Code != api.ExitUsage || r.Stdout != "" {
				t.Fatalf("exit %d, stdout %q; want a usage error\nstderr: %s", r.Code, r.Stdout, r.Stderr)
			}
			first, hints, _ := strings.Cut(r.Stderr, "\n")
			if !strings.HasPrefix(first, "error: ") || !strings.Contains(first, tt.wantErr) {
				t.Errorf("error line %q does not report %q", first, tt.wantErr)
			}
			if tt.wantHint != "" && !strings.Contains(hints, tt.wantHint) {
				t.Errorf("no hint mentions %q:\n%s", tt.wantHint, r.Stderr)
			}
			if !strings.HasSuffix(r.Stderr, "  try: "+brand.Cmd(cmd, "--help")+"\n") {
				t.Errorf("stderr should end with the help hint:\n%s", r.Stderr)
			}
			for _, line := range strings.Split(strings.TrimSuffix(hints, "\n"), "\n") {
				if !strings.HasPrefix(line, "  try: ") {
					t.Errorf("after the error line every line is a hint, got %q", line)
				}
				// Two alternatives are two hint lines (DESIGN section 7, "Output").
				if strings.Contains(line, " | ") {
					t.Errorf("a hint joins alternatives with |: %q", line)
				}
			}
			if len(x.Fake.Calls) != 0 {
				t.Errorf("the operation ran: %+v", x.Fake.Calls)
			}
		})
	}
}

// writeText runs a command line against a core that answers with reply and returns
// what it printed, requiring success and a silent stderr.
func writeText(t *testing.T, op string, reply any, args ...string) string {
	t.Helper()
	x := newTestCLI(t)
	x.Fake.reply(op, reply)
	r := x.run(args...)
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("%v: exit %d, stderr %q", args, r.Code, r.Stderr)
	}
	return r.Stdout
}

// writeSame compares printed text with what is expected; {cmd} in want stands for the
// product name, as in help texts.
func writeSame(t *testing.T, what, got, want string) {
	t.Helper()
	if want = expand(want); got != want {
		t.Errorf("%s:\n--- got\n%s--- want\n%s", what, got, want)
	}
}

// writeJSON checks that --json prints the operation's typed result, whole, as the one
// document on stdout.
func writeJSON[R any](t *testing.T, op string, reply R, args ...string) {
	t.Helper()
	x := newTestCLI(t)
	x.Fake.reply(op, reply)
	r := x.run(append(args, "--json")...)
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("%v --json: exit %d, stderr %q", args, r.Code, r.Stderr)
	}
	var got R
	oneJSON(t, r.Stdout, &got)
	if !reflect.DeepEqual(got, reply) {
		t.Errorf("%v --json:\n got  %+v\n want %+v", args, got, reply)
	}
}

// writeAgo is a moment before the tests' clock.
func writeAgo(d time.Duration) time.Time { return testNow.Add(-d) }

// writeRaisedQ is a problem as the retry cap raises it (rule 6).
var writeRaisedQ = api.Question{
	ID: "Q-12", Task: "T-52", TaskTitle: "Bump parser dependency", Kind: api.QuestionKindProblem,
	Text:   `T-52 bounced 3 times (released 2, reopened 1). Last: "still red". Rewrite it, split it, cancel it, or say how to proceed.`,
	Status: api.QuestionOpen, Open: true, Source: api.QuestionSourceRetryCap, Blocks: 1,
	AskedBy: brand.SystemActor(), AskedKind: api.KindAgent, AskedAt: testNow,
}

// writeRaisedLine is how every command prints that problem: the text cut at 80
// characters as in every list, then the consequence for the task.
const writeRaisedLine = `  raised: Q-12 problem "T-52 bounced 3 times (released 2, reopened 1). Last: \"still red\". Rewrite it, s…"  T-52 is held until a person answers` + "\n"

// ---------------------------------------------------------------------------------------
// The argument helpers
// ---------------------------------------------------------------------------------------

// writeProbe is a command that reads its arguments with the shared helpers and records
// what it got.
type writeProbe struct {
	texts, words     []string
	ids              []string
	person, reason   string
	priority         int
	chosen           string
	hasPriority, ran bool
}

func (p *writeProbe) command() *Command {
	return &Command{
		Name: "probe", Help: "usage: {cmd} probe",
		Flags: func(f *pflag.FlagSet) {
			f.StringArray("done-when", nil, "")
			f.StringArray("label", nil, "")
			f.StringArray("blocks", nil, "")
			f.String("for", "", "")
			f.Int("priority", 2, "")
			f.Bool("problem", false, "")
			f.Bool("approval", false, "")
			f.String("lesson", "", "")
			f.String("because", "", "")
			f.String("reason", "", "")
		},
		Run: func(c *Context) error {
			p.texts = writeTexts(c, "done-when")
			p.words = writeWords(c, "label")
			p.ids = writeIDs(c, "blocks", api.PrefixTask)
			p.person = writePerson(c, "for")
			if p.hasPriority = c.Has("priority"); p.hasPriority {
				p.priority = writePriority(c)
			}
			p.chosen = writeSwitch(c, "one kind", "problem", "approval", "lesson")
			p.reason = writeReason(c, c.Args().OptText("text"), "because", "reason")
			if err := c.Err(); err != nil {
				return err
			}
			p.ran = true
			return nil
		},
	}
}

func TestWriteArgumentHelpers(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		stdin   string
		want    writeProbe
		wantErr string
	}{
		{name: "nothing given"},
		{name: "repeatable texts keep their commas and their dashes",
			args: []string{"--done-when", "a, b and c", "--done-when", "- not a flag"},
			want: writeProbe{texts: []string{"a, b and c", "- not a flag"}}},
		{name: "a repeatable text of - reads stdin",
			args: []string{"--done-when", "first", "--done-when", "-"}, stdin: "from a pipe\n",
			want: writeProbe{texts: []string{"first", "from a pipe"}}},
		{name: "stdin serves one text only",
			args: []string{"--done-when", "-", "--done-when", "-"}, stdin: "once\n", wantErr: "stdin can supply one text only"},
		{name: "a blank repeatable text", args: []string{"--done-when", "  "}, wantErr: "--done-when is empty"},
		// A single empty value is still a value: it must not pass for a flag left out.
		{name: "an empty repeatable text on its own", args: []string{"--done-when", ""}, wantErr: "--done-when is empty"},
		{name: "a repeatable text arrives byte for byte", args: []string{"--done-when", "a\r\nb \"quoted\", "},
			want: writeProbe{texts: []string{"a\r\nb \"quoted\", "}}},
		{name: "words", args: []string{"--label", "ci", "--label", "flaky,slow"}, want: writeProbe{words: []string{"ci", "flaky,slow"}}},
		{name: "a blank word", args: []string{"--label", "ci", "--label", ""}, wantErr: "--label is empty"},
		{name: "an empty word on its own", args: []string{"--label="}, wantErr: "--label is empty"},
		{name: "ids in any accepted shape", args: []string{"--blocks", "60", "--blocks", "t61", "--blocks=T-62"}, want: writeProbe{ids: []string{"T-60", "T-61", "T-62"}}},
		{name: "an empty id on its own", args: []string{"--blocks", ""}, wantErr: "--blocks is empty"},
		{name: "an id of another kind", args: []string{"--blocks", "Q-7"}, wantErr: `--blocks: "Q-7" is not a task id`},
		{name: "a person", args: []string{"--for", " ana "}, want: writeProbe{person: "ana"}},
		{name: "a blank person", args: []string{"--for", " "}, wantErr: "--for needs the name of a person"},
		{name: "priority 0 is a priority", args: []string{"--priority", "0"}, want: writeProbe{hasPriority: true}},
		{name: "priority 3", args: []string{"--priority", "3"}, want: writeProbe{hasPriority: true, priority: 3}},
		{name: "priority 4", args: []string{"--priority", "4"}, wantErr: "--priority runs from 0 (most urgent) to 3, got 4"},
		{name: "a negative priority", args: []string{"--priority", "-1"}, wantErr: "--priority runs from 0 (most urgent) to 3, got -1"},
		{name: "one switch", args: []string{"--approval"}, want: writeProbe{chosen: "approval"}},
		{name: "a flag with a value counts as chosen", args: []string{"--lesson", "gotcha"}, want: writeProbe{chosen: "lesson"}},
		{name: "a switch set to false is not chosen", args: []string{"--problem=false", "--approval"}, want: writeProbe{chosen: "approval"}},
		{name: "two switches", args: []string{"--problem", "--approval"}, wantErr: "one kind: --problem and --approval do not go together"},
		{name: "a switch and a valued flag", args: []string{"--problem", "--lesson", "gotcha"}, wantErr: "--problem and --lesson do not go together"},
		{name: "the reason as an argument", args: []string{"it came back"}, want: writeProbe{reason: "it came back"}},
		{name: "the reason with the first flag", args: []string{"--because", "it came back"}, want: writeProbe{reason: "it came back"}},
		{name: "the reason with the alias", args: []string{"--reason=- starts with a dash"}, want: writeProbe{reason: "- starts with a dash"}},
		{name: "the reason from stdin through a flag", args: []string{"--reason", "-"}, stdin: "piped\n", want: writeProbe{reason: "piped"}},
		{name: "the reason twice: argument and flag", args: []string{"once", "--because", "twice"}, wantErr: "the text is given twice: as an argument and as --because"},
		{name: "the reason twice: both flags", args: []string{"--because", "a", "--reason", "b"}, wantErr: "the text is given twice: as --because and as --reason"},
		{name: "an empty reason flag", args: []string{"--because", ""}, wantErr: "--because is empty"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Stdin = tt.stdin
			var got writeProbe
			r := x.runCmd(got.command(), tt.args...)
			if tt.wantErr != "" {
				if r.Code != api.ExitUsage || got.ran || !strings.Contains(r.Stderr, "error: ") || !strings.Contains(r.Stderr, tt.wantErr) {
					t.Errorf("exit %d, ran %v, stderr %q; want a usage error about %q", r.Code, got.ran, r.Stderr, tt.wantErr)
				}
				return
			}
			tt.want.ran = true
			if r.Code != api.ExitOK || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("exit %d, read %+v\nwant %+v\nstderr: %s", r.Code, got, tt.want, r.Stderr)
			}
		})
	}
}

// Every consequence line has the shape of a hint line: two spaces, a label, a colon.
func TestWriteConsequenceLines(t *testing.T) {
	x := newTestCLI(t)
	general := writeRaisedQ
	general.ID, general.Task = "Q-13", ""
	cmd := &Command{Name: "probe", Help: "usage: {cmd} probe", Run: func(c *Context) error {
		writeFact(c, "released", "your claim on %s was given back", "T-41")
		writeRaised(c, []api.Question{writeRaisedQ, general})
		writeRaised(c, nil)
		writeCheckFailed(c, "T-12")
		writeCheckFailed(c, "")
		c.Hints([]string{"a hint"})
		return nil
	}}
	r := x.runCmd(cmd)
	want := "  released: your claim on T-41 was given back\n" +
		writeRaisedLine +
		`  raised: Q-13 problem "T-52 bounced 3 times (released 2, reopened 1). Last: \"still red\". Rewrite it, s…"` + "\n" +
		"  check failed: T-12 does not pass its completion check; your claim on it was released\n" +
		"  try: a hint\n"
	if r.Code != api.ExitOK || r.Stdout != want {
		t.Errorf("exit %d, stdout:\n%s\nwant:\n%s", r.Code, r.Stdout, want)
	}

	if got := writeNow(api.TaskSummary{State: api.StateReady}); got != ", now ready" {
		t.Errorf("writeNow = %q", got)
	}
	if got := writeNow(api.TaskSummary{}); got != "" {
		t.Errorf("writeNow without a state = %q", got)
	}
	if got := writeHintID("", api.PrefixQuestion) + " " + writeHintID("T-41", api.PrefixTask); got != "Q T-41" {
		t.Errorf("writeHintID = %q", got)
	}
	if got := writeName(api.TaskSummary{ID: "T-41", Title: "Fix flaky login test"}); got != `T-41 "Fix flaky login test"` {
		t.Errorf("writeName = %q", got)
	}
	if got := writeName(api.TaskSummary{ID: "T-41"}); got != "T-41" {
		t.Errorf("writeName without a title = %q", got)
	}
}

// An answer that does not say what was done is reported as a failure by every command,
// never printed as a success with holes in it; and in both forms of output, because the
// exit code has to mean the same in each.
func TestWriteEmptyAnswer(t *testing.T) {
	tests := []struct {
		op    string
		reply any // nil: an empty object
		args  []string
	}{
		{api.OpAdd, nil, []string{"add", "Export CSV"}},
		{api.OpClaim, api.ClaimResult{Claimed: true}, []string{"claim", "T-41"}},
		{api.OpShow, nil, []string{"show", "T-41"}},
		{api.OpNote, nil, []string{"note", "T-41", "half way"}},
		{api.OpUpdate, nil, []string{"update", "T-41", "--priority", "1"}},
		{api.OpDone, nil, []string{"done", "T-41", "--outcome", "o", "--evidence", "e"}},
		{api.OpReopen, nil, []string{"reopen", "T-41", "it fails again"}},
		{api.OpCancel, nil, []string{"cancel", "T-41", "not needed"}},
		{api.OpAsk, nil, []string{"ask", "T-41", "Keep v1?"}},
		{api.OpAnswer, nil, []string{"answer", "Q-7", "Keep it"}},
	}
	for _, tt := range tests {
		x := newTestCLI(t)
		if tt.reply != nil {
			x.Fake.reply(tt.op, tt.reply)
		}
		r := x.run(tt.args...)
		want := "error: " + tt.op + " answered without saying what it did\n" +
			"  try: with a server, compare " + brand.Cmd("version") + " on both machines; otherwise this is a bug in " + brand.Title + " to report\n"
		if r.Code != api.ExitFailure || r.Stdout != "" || r.Stderr != want {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", tt.args, r.Code, r.Stdout, r.Stderr)
		}

		r = x.run(append(tt.args, "--json")...)
		if e := errorDoc(t, r.Stdout); r.Code != api.ExitFailure || e.Code != api.CodeInternal || len(e.Hints) != 1 || r.Stderr != "" {
			t.Errorf("%v --json: exit %d, error %+v, stderr %q", tt.args, r.Code, e, r.Stderr)
		}
	}
}

// The command lines that DESIGN and the help texts show in transcripts, hints and
// grooming suggestions have to be ones these commands accept as they are written.
func TestWriteDocumentedCommandLines(t *testing.T) {
	lines := []struct {
		op   string
		args []string
	}{
		// DESIGN section 7, "Text shapes".
		{api.OpAdd, []string{"add", "Login test fails randomly"}},
		{api.OpAdd, []string{"add", "Login test fails randomly", "--dup-of", "T-41"}},
		{api.OpAdd, []string{"add", "Export CSV", "--done-when", brand.Cmd("export") + " | head works"}},
		{api.OpClaim, []string{"claim", "--next"}},
		{api.OpShow, []string{"show", "T-41"}},
		{api.OpShow, []string{"show", "T-41", "--notes", "all"}},
		{api.OpReopen, []string{"reopen", "T-38", "--because", "..."}},
		{api.OpAnswer, []string{"answer", "Q-7", "..."}},
		// DESIGN section 5, the grooming suggestions.
		{api.OpCancel, []string{"cancel", "T-87", "--dup-of", "T-41"}},
		{api.OpUpdate, []string{"update", "T-87", "--related", "T-41"}},
		{api.OpUpdate, []string{"update", "T-90", "--done-when", "..."}},
		{api.OpUpdate, []string{"update", "T-66", "--parent", "none"}},
		{api.OpCancel, []string{"cancel", "T-66", "--reason", "..."}},
		{api.OpShow, []string{"show", "Q-12"}},
		// DESIGN sections 4 and 5, the hints of refusals and conflicts.
		{api.OpAsk, []string{"ask", "T-5", "--approval", "..."}},
		{api.OpNote, []string{"note", "T-38", "--problem", "..."}},
		{api.OpAdd, []string{"add", "...", "--parent", "T-12"}},
		// The rules name these as the ways a claim ends (rule 2).
		{api.OpNote, []string{"note", "T-41", "--handoff", "..."}},
		{api.OpUpdate, []string{"update", "T-41", "--release"}},
		{api.OpUpdate, []string{"update", "T-41", "--release", "--for", "ana"}},
		{api.OpDone, []string{"done", "T-41", "--outcome", "...", "--evidence", "..."}},
		// What these commands print themselves.
		{api.OpAsk, []string{"ask", "T-41", "--problem", "..."}},
		{api.OpReopen, []string{"reopen", "T-90"}},
		{api.OpAnswer, []string{"answer", "Q-7", "why it is no longer needed", "--withdraw"}},
		{api.OpShow, []string{"show", "T-41", "--notes", "all", "--max-tokens", "6000"}},
	}
	for _, tt := range lines {
		x := newTestCLI(t)
		x.Fake.Answer = func(op string, _ json.RawMessage) (any, error) {
			return writeFullAnswer(op, func(int) int { return 0 }), nil
		}
		r := x.run(tt.args...)
		if r.Code != api.ExitOK || r.Stderr != "" || len(x.Fake.Calls) != 1 || x.Fake.Calls[0].Op != tt.op {
			t.Errorf("%s: exit %d, calls %+v\n%s%s", brand.Cmd(tt.args...), r.Code, x.Fake.Calls, r.Stdout, r.Stderr)
		}
	}
}
