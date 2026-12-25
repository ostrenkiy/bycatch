// Package brand holds the product name in one place.
//
// To rename the product, change Name and Title here, rename the cmd/bycatch directory and the
// module path, and rebuild: the environment prefix, the project file, the data directory,
// the installed skill and the marker comments all derive from Name. What was made under the
// name before is still found by Former.
package brand

import (
	"os"
	"strings"
)

// Name is the command name and the root of every derived name.
const Name = "bycatch"

// Title is the product's name in a sentence. What a person types is Name.
const Title = "Bycatch"

// Former is the name the product had up to v0.4.0. Setups made then are still in use: their
// variables, project files, stores and entries in shared files are read where nothing under
// the new name takes their place (Settled, project.EnvFrom, setup's former.go).
const Former = "tq"

// Tagline is the one-line description used in help and generated files.
const Tagline = "an inbox for what coding agent sessions leave behind"

// EnvPrefix is the prefix of every environment variable the tool reads, e.g. "BYCATCH_".
func EnvPrefix() string { return strings.ToUpper(Name) + "_" }

// Env returns the full name of an environment variable, e.g. Env("SESSION") == "BYCATCH_SESSION".
func Env(suffix string) string { return EnvPrefix() + suffix }

// ProjectFile is the committed file that names the project, e.g. ".bycatch.toml".
func ProjectFile() string { return "." + Name + ".toml" }

// RulesFile is the committed file that says what a repository does with what sessions
// leave behind, e.g. ".bycatch.rules.toml". Where it exists, the repository is on the loop.
func RulesFile() string { return "." + Name + ".rules.toml" }

// DataDirName is the directory name under the user data directory, e.g. "Bycatch".
func DataDirName() string { return Name }

// SystemActor is the actor recorded on events the tool raises by itself
// (claim expiry, retry-cap problems).
func SystemActor() string { return Name }

// Cmd renders a command line for hints, suggestions and help text, so that no other
// package spells the name: Cmd("reopen", "T-41") is "bycatch reopen T-41".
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

// FormerEnvPrefix is EnvPrefix under the former name.
func FormerEnvPrefix() string { return strings.ToUpper(Former) + "_" }

// FormerProjectFile is ProjectFile under the former name.
func FormerProjectFile() string { return "." + Former + ".toml" }

// FormerRulesFile is RulesFile under the former name.
func FormerRulesFile() string { return "." + Former + ".rules.toml" }

// FormerMarkerBegin is MarkerBegin under the former name.
func FormerMarkerBegin() string { return "<!-- " + Former + ":begin -->" }

// FormerMarkerEnd is MarkerEnd under the former name.
func FormerMarkerEnd() string { return "<!-- " + Former + ":end -->" }

// Settled is path, or former where only that exists: what was set up under the former name
// stays in use where it is, and nothing is moved without being asked.
func Settled(path, former string) string {
	if _, err := os.Lstat(path); err == nil {
		return path
	}
	if _, err := os.Lstat(former); err == nil {
		return former
	}
	return path
}
