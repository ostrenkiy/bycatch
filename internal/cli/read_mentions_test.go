package cli

import (
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// The skill, the AGENTS.md block and the hook entries that init writes name commands
// and flags. Every one of them has to exist in the command tree (DESIGN section 9): a
// text that teaches a command the binary does not have costs each session a failed
// call.
//
// A command that is still a placeholder has no flags yet and is skipped by what its
// help says; the check covers it by itself once the command is written.
func TestSetupTextsNameRealCommandsAndFlags(t *testing.T) {
	mentions := setup.Mentions()
	if len(mentions) == 0 {
		t.Fatal("the generated texts mention no command at all")
	}
	checked := 0
	for _, m := range mentions {
		if !strings.HasPrefix(m.Line, brand.Name) {
			t.Errorf("%s: %q does not start with the command name", m.Source, m.Line)
			continue
		}
		if m.Command == "" {
			// The bare command takes the flags every command line takes.
			for _, flag := range m.Flags {
				if flag != "--"+flagHelp && flag != "--"+flagJSON {
					t.Errorf("%s: %q uses %s, which the bare command does not have", m.Source, m.Line, flag)
				}
			}
			checked++
			continue
		}
		cmd := registry[m.Command]
		if cmd == nil {
			t.Errorf("%s: %q names the command %q, which does not exist", m.Source, m.Line, m.Command)
			continue
		}
		if strings.Contains(cmd.Help, "This command is not built yet.") {
			continue
		}
		flags := flagSet(cmd)
		for _, flag := range m.Flags {
			if flags.Lookup(strings.TrimPrefix(flag, "--")) == nil {
				t.Errorf("%s: %q uses %s, which %s does not have", m.Source, m.Line, flag, brand.Cmd(m.Command))
			}
		}
		checked++
	}
	if checked == 0 {
		t.Error("no mention was checked")
	}
}

// What the texts say about the commands of this part holds: the top-level --help lists
// the commands, prime prints the state block, and the hook entries run as written.
func TestSetupTextsHoldForTheReadCommands(t *testing.T) {
	t.Run("the top-level help lists the commands", func(t *testing.T) {
		r := newTestCLI(t).run("--help")
		for _, name := range designCommands {
			if registry[name].Unlisted {
				continue
			}
			if !strings.Contains(r.Stdout, "\n  "+name+" ") {
				t.Errorf("the top-level help does not list %q:\n%s", name, r.Stdout)
			}
		}
	})

	t.Run("every hook entry runs as init writes it", func(t *testing.T) {
		ran := 0
		for _, m := range setup.Mentions() {
			if m.Source != setup.MentionHooks {
				continue
			}
			args := strings.Fields(strings.TrimPrefix(m.Line, brand.Name))
			if len(args) != 4 || args[0] != "hook" || args[2] != "--harness" {
				t.Errorf("an unexpected hook line: %q", m.Line)
				continue
			}
			event, harness := args[1], args[3]

			x := newTestCLI(t)
			cwd := readFixHookRepo(t, x)
			x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "abc", "cwd": cwd})
			x.Fake.reply(api.OpSessionStart, readFixPrime())
			r := x.run(args...)
			if r.Code != api.ExitOK || r.Stderr != "" {
				t.Errorf("%q: exit %d, stderr %q", m.Line, r.Code, r.Stderr)
				continue
			}
			if event == hookStop || event == hookFile {
				// These two are the loop's: in a repository that is not on it, they
				// ask the tracker nothing and print nothing.
				if len(x.Fake.Calls) != 0 || r.Stdout != "" {
					t.Errorf("%q ran %+v and printed %q", m.Line, x.Fake.Calls, r.Stdout)
				}
				ran++
				continue
			}
			wantOp := map[string]string{hookStart: api.OpSessionStart, hookEnd: api.OpSessionEnd}[event]
			if call := x.Fake.only(t); call.Op != wantOp || wantOp == "" {
				t.Errorf("%q ran %s, want %s", m.Line, call.Op, wantOp)
			}
			// The harness named on the line is the actor of what the hook does.
			if got := x.Opened[0].Meta; got.Actor != harness || got.Kind != api.KindAgent || got.Session != "abc" {
				t.Errorf("%q acted as %+v", m.Line, got)
			}
			if (event == hookStart) != (r.Stdout != "") {
				t.Errorf("%q: stdout %q", m.Line, r.Stdout)
			}
			ran++
		}
		if ran != 8 {
			t.Errorf("%d hook lines ran, want 8: four hooks for each of two harnesses", ran)
		}
	})

	// DESIGN section 2: the hook takes the actor from --harness. The two names init
	// writes are the ones a command run inside those harnesses gets, so hook and session
	// are one actor; a harness init does not know is taken at its word.
	t.Run("the name given to --harness is the actor", func(t *testing.T) {
		for _, harness := range []string{"claude-code", "codex", "another-harness"} {
			x := newTestCLI(t)
			cwd := readFixHookRepo(t, x)
			x.Stdin = readFixHookJSON(t, map[string]any{"session_id": "abc", "cwd": cwd})
			r := x.run("hook", "session-end", "--harness", harness)
			if r.Code != api.ExitOK || r.Stderr != "" || len(x.Fake.Calls) != 1 {
				t.Errorf("--harness %q: exit %d, stderr %q, %d operations", harness, r.Code, r.Stderr, len(x.Fake.Calls))
				continue
			}
			if got := x.Opened[0].Meta; got != (api.Meta{Actor: harness, Kind: api.KindAgent, Session: "abc"}) {
				t.Errorf("--harness %q acted as %+v", harness, got)
			}
		}
		// The names the texts use are the ones identity gives a command in that harness.
		if project.ActorClaudeCode != "claude-code" || project.ActorCodex != "codex" {
			t.Errorf("the harness actors are %q and %q", project.ActorClaudeCode, project.ActorCodex)
		}
	})
}
