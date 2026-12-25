package cli

import (
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// designCommands is the command list of DESIGN section 7.
var designCommands = []string{
	"setup", "check", "init", "prime", "add", "sort", "claim", "show", "note", "update", "done", "reopen", "cancel",
	"ask", "answer", "ready", "groom", "homes", "night", "lookback", "health", "digest", "query", "export", "serve", "login", "logout", "move", "hook", "version",
}

// fitsOneScreen is the help-size rule: 24 lines of 80 columns.
func fitsOneScreen(t *testing.T, what, text string) {
	t.Helper()
	if !strings.HasSuffix(text, "\n") {
		t.Errorf("%s does not end with a newline", what)
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) > helpLines {
		t.Errorf("%s is %d lines, the limit is %d", what, len(lines), helpLines)
	}
	for i, line := range lines {
		if n := utf8.RuneCountInString(line); n > helpColumns {
			t.Errorf("%s line %d is %d columns, the limit is %d: %q", what, i+1, n, helpColumns, line)
		}
		if strings.TrimRight(line, " \t") != line {
			t.Errorf("%s line %d ends in blank space: %q", what, i+1, line)
		}
	}
}

func TestRegistryIsTheDesignCommandList(t *testing.T) {
	var got []string
	for _, cmd := range commands() {
		got = append(got, cmd.Name)
	}
	if strings.Join(got, " ") != strings.Join(designCommands, " ") {
		t.Errorf("commands in help order:\n got  %v\n want %v", got, designCommands)
	}
	if len(registry) != len(designCommands) {
		t.Errorf("%d commands registered, want %d", len(registry), len(designCommands))
	}
}

func TestRootHelp(t *testing.T) {
	x := newTestCLI(t)
	for _, args := range [][]string{nil, {"--help"}, {"-h"}, {"help"}} {
		r := x.run(args...)
		if r.Code != api.ExitOK || r.Stderr != "" {
			t.Fatalf("%v: exit %d, stderr %q", args, r.Code, r.Stderr)
		}
		if r.Stdout != rootHelp() {
			t.Errorf("%v does not print the root help", args)
		}
	}

	help := rootHelp()
	fitsOneScreen(t, "the root help", help)
	lines := strings.Split(help, "\n")
	for _, cmd := range commands() {
		summary := expand(cmd.Summary)
		found := false
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[0] == cmd.Name && strings.HasSuffix(line, "  "+summary) {
				found = true
			}
		}
		if found == cmd.Unlisted {
			t.Errorf("listed: %v, unlisted by its registration: %v, %q", found, cmd.Unlisted, cmd.Name)
		}
		if !found && !cmd.Unlisted {
			t.Errorf("the root help has no line for %q with its summary %q", cmd.Name, summary)
		}
	}
	if !strings.HasPrefix(help, brand.Title+": ") {
		t.Errorf("the root help should open with the name: %q", lines[0])
	}
	if len(x.Fake.Calls) != 0 || len(x.Opened) != 0 {
		t.Errorf("help touched the backlog")
	}
}

func TestSummariesAreOneShortLine(t *testing.T) {
	for _, cmd := range commands() {
		s := expand(cmd.Summary)
		switch {
		case s == "":
			t.Errorf("%s has no summary", cmd.Name)
		case strings.ContainsAny(s, "\n\r\t"):
			t.Errorf("%s: the summary is not one line: %q", cmd.Name, s)
		case strings.HasSuffix(s, "."):
			t.Errorf("%s: the summary ends in a full stop: %q", cmd.Name, s)
		case strings.TrimSpace(s) != s:
			t.Errorf("%s: the summary has blank space around it: %q", cmd.Name, s)
		}
	}
}

// Every command has --help that fits one screen (spec, "Done when" 7), reached as
// --help, as -h and as `help <command>`, without a project and without touching a store.
func TestCommandHelpFitsOneScreen(t *testing.T) {
	for _, cmd := range commands() {
		t.Run(cmd.Name, func(t *testing.T) {
			x := newTestCLI(t)
			x.Env = map[string]string{} // no project, no identity, no home
			r := x.run(cmd.Name, "--help")
			if r.Code != api.ExitOK || r.Stderr != "" {
				t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
			}
			fitsOneScreen(t, "the help of "+cmd.Name, r.Stdout)
			if want := "usage: " + brand.Cmd(cmd.Name); !strings.HasPrefix(r.Stdout, want) {
				t.Errorf("the help should open with %q, got %q", want, strings.SplitN(r.Stdout, "\n", 2)[0])
			}
			if strings.ContainsAny(r.Stdout, "{}") && regexp.MustCompile(`\{(cmd|file|env:[A-Z0-9_]*)\}`).MatchString(r.Stdout) {
				t.Errorf("a placeholder was left in the help:\n%s", r.Stdout)
			}
			for _, args := range [][]string{{cmd.Name, "-h"}, {"help", cmd.Name}, {cmd.Name, "--no-such-flag", "extra", "--help"}} {
				if again := x.run(args...); again.Code != api.ExitOK || again.Stdout != r.Stdout {
					t.Errorf("%v: exit %d and different text from --help", args, again.Code)
				}
			}
			if len(x.Fake.Calls) != 0 || len(x.Opened) != 0 {
				t.Errorf("help touched the backlog")
			}
		})
	}
}

// Every flag a command defines appears in its help.
func TestEveryFlagAppearsInHelp(t *testing.T) {
	for _, cmd := range commands() {
		t.Run(cmd.Name, func(t *testing.T) {
			help := commandHelp(cmd)
			var names []string
			flagSet(cmd).VisitAll(func(f *pflag.Flag) {
				if !f.Hidden { // one that is gone and says so
					names = append(names, f.Name)
				}
			})
			sort.Strings(names)
			for _, name := range names {
				// --dup must not be satisfied by --dup-of, nor --label by --no-label.
				re := regexp.MustCompile(`(^|[^-\w])--` + regexp.QuoteMeta(name) + `($|[^-\w])`)
				if !re.MatchString(help) {
					t.Errorf("flag --%s is not in the help of %s", name, cmd.Name)
				}
			}
			if !strings.Contains(help, "--json") {
				t.Errorf("the help of %s does not mention --json", cmd.Name)
			}
		})
	}
}

// Flag definitions that the framework cannot handle are mistakes in a command; catch
// them here rather than on a user's command line.
func TestFlagsAreWellFormed(t *testing.T) {
	for _, cmd := range commands() {
		flagSet(cmd).VisitAll(func(f *pflag.Flag) {
			if f.Shorthand != "" {
				t.Errorf("%s: --%s has the shorthand -%s; only -h is a short flag, because text may start with a dash", cmd.Name, f.Name, f.Shorthand)
			}
			if f.Value.Type() == "stringSlice" {
				t.Errorf("%s: --%s is a StringSlice, which splits a text at its commas; use StringArray", cmd.Name, f.Name)
			}
			if f.Name != strings.ToLower(f.Name) || strings.Contains(f.Name, "_") {
				t.Errorf("%s: flag --%s should be lower case with dashes", cmd.Name, f.Name)
			}
		})
		if flagSet(cmd).Lookup(flagJSON) == nil {
			t.Errorf("%s has no --json; every command takes it", cmd.Name)
		}
	}
}

func TestExpand(t *testing.T) {
	got := expand("{cmd} show T-1; set {env:SESSION} and {env:TEST_CLOCK_FILE}; see {file}; {other} {env:} stay")
	want := brand.Name + " show T-1; set " + brand.Env("SESSION") + " and " + brand.Env("TEST_CLOCK_FILE") + "; see " + brand.ProjectFile() + "; {other} {env:} stay"
	if got != want {
		t.Errorf("expand = %q\nwant     %q", got, want)
	}
}

func TestHelpAsJSONIsOneDocument(t *testing.T) {
	x := newTestCLI(t)
	var doc struct {
		Command string `json:"command"`
		Help    string `json:"help"`
	}
	r := x.run("query", "--help", "--json")
	if r.Code != api.ExitOK || r.Stderr != "" {
		t.Fatalf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	oneJSON(t, r.Stdout, &doc)
	if doc.Command != "query" || doc.Help != commandHelp(registry["query"]) {
		t.Errorf("doc = %+v", doc)
	}

	r = x.run("--json", "help", "query")
	oneJSON(t, r.Stdout, &doc)
	if r.Code != api.ExitOK || doc.Command != "query" {
		t.Errorf("--json help query: exit %d, doc %+v", r.Code, doc)
	}

	for _, args := range [][]string{{"--json"}, {"--help", "--json"}, {"help", "--json"}} {
		doc.Command = ""
		r = x.run(args...)
		oneJSON(t, r.Stdout, &doc)
		if r.Code != api.ExitOK || doc.Command != "" || doc.Help != rootHelp() {
			t.Errorf("%v: exit %d, doc %+v", args, r.Code, doc)
		}
	}
}

// `add` and `prime` do something else on the loop than in the tracker, and their help
// follows the project. An agent that read the tracker's flags first tried them on the loop
// and was refused (2026-12-24).
func TestHelpFollowsTheProject(t *testing.T) {
	for name, words := range map[string][2]string{
		"add":   {"Files a task", "Notes a leftover in the inbox"},
		"prime": {"the top of the ready queue", "the leftovers in the inbox"},
	} {
		cmd := registry[name]
		fitsOneScreen(t, "the loop's help of "+name, helpText(cmd.LoopHelp))

		tracker := newTestCLI(t).run(name, "--help").Stdout
		if tracker != commandHelp(cmd) || !strings.Contains(tracker, words[0]) {
			t.Errorf("%s in a project on the tracker:\n%s", name, tracker)
		}
		x := newTestCLI(t)
		x.onLoop()
		here := x.run(name, "--help").Stdout
		if here != helpText(cmd.LoopHelp) || !strings.Contains(here, words[1]) {
			t.Errorf("%s on the loop:\n%s", name, here)
		}
		if again := x.run("help", name).Stdout; again != here {
			t.Errorf("`help %s` differs from --help", name)
		}
		if len(x.Fake.Calls) != 0 {
			t.Errorf("%s: help touched the backlog", name)
		}
		// A new project gets the loop, so that is what someone without one reads.
		none := newTestCLI(t)
		none.Env = map[string]string{}
		if got := none.run(name, "--help").Stdout; got != here {
			t.Errorf("%s without a project:\n%s", name, got)
		}
	}

	// No flag that `add` refuses on the loop is named in its help there, and every other is.
	help := helpText(registry["add"].LoopHelp)
	for _, flag := range addTrackerFlags {
		if strings.Contains(help, "--"+flag) {
			t.Errorf("the help of add on the loop names --%s, which is refused there", flag)
		}
	}
	for _, flag := range []string{"--why", "--kind", "--done-when"} {
		if !strings.Contains(help, flag) {
			t.Errorf("the help of add on the loop does not name %s", flag)
		}
	}
}
