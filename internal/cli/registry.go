package cli

import (
	"fmt"
	"sort"

	"github.com/spf13/pflag"
)

// Command is one entry of the command line. Each lives in its own file, cmd_<name>.go,
// and registers itself from init.
type Command struct {
	// Name is the word typed after the program name.
	Name string

	// Summary is one line for the root help: lower case, no full stop, short enough
	// that two spaces, the longest command name and the summary fit 80 columns.
	Summary string

	// Help is the hand-written text that --help prints. It may use up to 23 lines of
	// 80 columns; the framework adds one line naming --json and --help. Every flag the
	// command defines has to appear in it. The placeholders of expand ({cmd},
	// {env:NAME}, {file}) stand for the names derived from the product name.
	Help string

	// LoopHelp, when set, is printed in place of Help except where a repository uses the
	// tracker. It is for a command that does something else on the loop: with Help alone
	// an agent there reads of flags first that are refused. It is held to the same size.
	LoopHelp string

	// Flags declares the command's own flags. --json and --help are added by the
	// framework. Repeatable flags are StringArray, never StringSlice, which would
	// split a text at its commas.
	Flags func(f *pflag.FlagSet)

	// Run does the work. A returned *api.Error is printed and sets the exit code;
	// Exit(n) sets an exit code without printing; nil is success.
	Run func(c *Context) error

	// NeverFail makes the process exit 0 whatever happens, with at most one line on
	// stderr: a harness session must not fail because its backlog is unreachable.
	NeverFail bool

	// Unlisted leaves the command off the root help, whose screen is full. Its own --help
	// stays, and something a person does see has to name it.
	Unlisted bool
}

// commandOrder is the order of the root help and of DESIGN section 7: setup, the
// session's own loop, the views, the escape hatches. `sort` stands behind `add`, which
// notes what it sorts.
var commandOrder = []string{
	"setup", "check", "init", "prime", "add", "sort", "claim", "show", "note", "update", "done", "reopen", "cancel",
	"ask", "answer", "ready", "groom", "homes", "night", "lookback", "health", "digest", "query", "export", "serve", "login", "logout", "move", "hook", "version",
}

var registry = map[string]*Command{}

// register adds a command. It panics on a mistake that would otherwise surface as a
// confusing command line, because registration runs at start-up of every invocation.
func register(cmd *Command) {
	switch {
	case cmd.Name == "":
		panic("cli: a command without a name")
	case registry[cmd.Name] != nil:
		panic(fmt.Sprintf("cli: command %q is registered twice", cmd.Name))
	case cmd.Run == nil:
		panic(fmt.Sprintf("cli: command %q has no Run", cmd.Name))
	}
	registry[cmd.Name] = cmd
}

// commands returns the registered commands in help order. A command missing from
// commandOrder still shows up, after the others, so that forgetting to list it cannot
// hide it.
func commands() []*Command {
	var out []*Command
	listed := map[string]bool{}
	for _, name := range commandOrder {
		listed[name] = true
		if cmd := registry[name]; cmd != nil {
			out = append(out, cmd)
		}
	}
	var extra []string
	for name := range registry {
		if !listed[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(extra)
	for _, name := range extra {
		out = append(out, registry[name])
	}
	return out
}

// flagSet builds the flags of one invocation: the framework's own and the command's.
// A fresh set per invocation keeps values from leaking between runs in one process.
func flagSet(cmd *Command) *pflag.FlagSet {
	f := pflag.NewFlagSet(cmd.Name, pflag.ContinueOnError)
	f.SortFlags = false
	f.Usage = func() {}
	f.Bool(flagJSON, false, "")
	f.Bool(flagHelp, false, "")
	if cmd.Flags != nil {
		cmd.Flags(f)
	}
	return f
}

const (
	flagJSON = "json"
	flagHelp = "help"
)
