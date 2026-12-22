// Package brand holds the product name in one place.
//
// "tq" is a working name. To rename the product, change Name here, rename the cmd/tq
// directory and the module path, and rebuild: the environment prefix, the project file,
// the data directory, the installed skill and the marker comments all derive from Name.
package brand

import "strings"

// Name is the command name and the root of every derived name.
const Name = "tq"

// Tagline is the one-line description used in help and generated files.
const Tagline = "a shared backlog for coding agents that outlives any single session"

// EnvPrefix is the prefix of every environment variable the tool reads, e.g. "TQ_".
func EnvPrefix() string { return strings.ToUpper(Name) + "_" }

// Env returns the full name of an environment variable, e.g. Env("SESSION") == "TQ_SESSION".
func Env(suffix string) string { return EnvPrefix() + suffix }

// ProjectFile is the committed file that names the project, e.g. ".tq.toml".
func ProjectFile() string { return "." + Name + ".toml" }

// RulesFile is the committed file that says what a repository does with what sessions
// leave behind, e.g. ".tq.rules.toml". Where it exists, the repository is on the loop.
func RulesFile() string { return "." + Name + ".rules.toml" }

// DataDirName is the directory name under the user data directory, e.g. "tq".
func DataDirName() string { return Name }

// SystemActor is the actor recorded on events the tool raises by itself
// (claim expiry, retry-cap problems).
func SystemActor() string { return Name }

// Cmd renders a command line for hints, suggestions and help text, so that no other
// package spells the name: Cmd("reopen", "T-41") is "tq reopen T-41".
func Cmd(args ...string) string {
	if len(args) == 0 {
		return Name
	}
	return Name + " " + strings.Join(args, " ")
}

// SkillName is the name of the installed skill and of its directory.
func SkillName() string { return Name }

// MarkerBegin and MarkerEnd delimit the block the tool manages inside shared files
// such as AGENTS.md, so init is idempotent and init --remove takes out only its own text.
func MarkerBegin() string { return "<!-- " + Name + ":begin -->" }

// MarkerEnd closes the managed block.
func MarkerEnd() string { return "<!-- " + Name + ":end -->" }
