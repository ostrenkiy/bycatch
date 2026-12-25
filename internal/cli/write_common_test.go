package cli

import (
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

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
			x := sortCLI(t)
			x.Stdin = tt.stdin
			r := x.run(append([]string{cmd}, tt.args...)...)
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

// What add refuses before anything is noted.
func TestAddUsage(t *testing.T) {
	writeUsageTable(t, "add", []writeUsageCase{
		{name: "no title", args: nil, wantErr: "missing title"},
		{name: "a title without quotes", args: []string{"fix", "the", "test"}, wantErr: `unexpected argument "the"`, wantHint: "in quotes"},
		{name: "an empty check", args: []string{"x", "--why", "y", "--done-when", " "}, wantErr: "--done-when is empty"},
		{name: "an empty path", args: []string{"x", "--why", "y", "--path", ""}, wantErr: "--path is empty"},
		{name: "stdin twice", args: []string{"-", "--why", "-"}, stdin: "once", wantErr: "stdin can supply one text only"},
		{name: "a flag of the old tracker", args: []string{"x", "--priority", "1"}, wantErr: "unknown flag --priority"},
	})
}

// ---------------------------------------------------------------------------------------
// The argument helpers
// ---------------------------------------------------------------------------------------

// writeProbe is a command that reads its arguments with the shared helpers and records
// what it got.
type writeProbe struct {
	texts, words []string
	ran          bool
}

func (p *writeProbe) command() *Command {
	return &Command{
		Name: "probe", Help: "usage: {cmd} probe",
		Flags: func(f *pflag.FlagSet) {
			f.StringArray("done-when", nil, "")
			f.StringArray("label", nil, "")
		},
		Run: func(c *Context) error {
			p.texts = writeTexts(c, "done-when")
			p.words = writeWords(c, "label")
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
