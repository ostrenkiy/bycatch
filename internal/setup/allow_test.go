package setup

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// DESIGN section 9, "What is pre-allowed, and what is not". The allow entries are as
// narrow as using the inbox needs: one rule per everyday command for each harness, and
// write access to this one project's store. These tests pin the strings.

// Claude Code: permissions.allow gets exactly the fifteen rules, sandbox.filesystem.
// allowWrite exactly the two directories of this project's store, and --remove takes out
// exactly those. Rules and paths that are someone else's stay through both, also the ones
// that look like init's: the rule for the whole command and the data directory as a
// whole, which the first version of init wrote.
func TestClaudeAllowEntriesWrittenAndRemoved(t *testing.T) {
	foreign := decode(t, claudeSettingsForeignGrants)
	foreignRules := strs(t, foreign, "permissions", "allow")
	foreignDirs := strs(t, foreign, "sandbox", "filesystem", "allowWrite")

	dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsForeignGrants})
	before := tree(t, dir)
	install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	doc := decode(t, readFile(t, dir, ".claude/settings.json"))

	// In order: theirs as they were, then ours as the design lists them.
	if got, want := strs(t, doc, "permissions", "allow"), append(append([]string{}, foreignRules...), allowRulesWant...); !reflect.DeepEqual(got, want) {
		t.Errorf("permissions.allow:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	wantDirs := append(append([]string{}, foreignDirs...), "~/Library/Application Support/bycatch/repo-3fa9", "~/.local/share/bycatch/repo-3fa9")
	if got := strs(t, doc, "sandbox", "filesystem", "allowWrite"); !reflect.DeepEqual(got, wantDirs) {
		t.Errorf("sandbox.filesystem.allowWrite:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(wantDirs, "\n  "))
	}
	// No rule for a command that stays a person's decision, and none for the command as
	// a whole.
	for _, rule := range strs(t, doc, "permissions", "allow")[len(foreignRules):] {
		for _, not := range []string{"init", "serve", "digest", "export", "hook", "version"} {
			if strings.Contains(rule, " "+not+" ") {
				t.Errorf("init wrote the rule %q", rule)
			}
		}
		if rule == "Bash(bycatch *)" {
			t.Error("init wrote a rule for every command")
		}
	}

	res := remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
		t.Errorf("settings.json reported as %+v, want updated", a)
	}
	sameTree(t, "after remove", tree(t, dir), before)
}

// Removal recognises exactly the fifteen rule strings as ours, wherever in the allow
// list they stand and however they got there.
func TestRemoveTakesExactlyOurRules(t *testing.T) {
	var all []string
	keep := []string{
		"Bash(bycatch *)", "Bash(bycatch:*)", "Bash(bycatch)", "Bash(bycatch init *)", "Bash(bycatch serve *)", "Bash(bycatch digest *)", "Bash(bycatch export *)",
		"Bash(bycatch hook *)", "Bash(bycatch version *)", "Bash(bycatch prime)", "Bash(bycatch prime:*)", "Bash(bycatch prime*)", "Bash( bycatch prime *)",
		"Bash(bycatch prime --json *)", "Bash(sudo bycatch prime *)", "Bash(BYCATCH prime *)", "Read(bycatch prime *)", "Bash(git status)",
	}
	// Ours and theirs interleaved, ours in another order than init writes them.
	for i := range allowRulesWant {
		all = append(all, allowRulesWant[len(allowRulesWant)-1-i])
		if i < len(keep) {
			all = append(all, keep[i])
		}
	}
	all = append(all, keep[len(allowRulesWant):]...)
	settings := formatJSON(jsonFields{{"permissions", jsonFields{{"allow", anyList(all)}, {"deny", anyList(allowRulesWant[:2])}}}})

	dir := repo(t, map[string]string{".claude/settings.json": settings})
	res := remove(t, Options{Root: dir})
	if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
		t.Fatalf("settings.json reported as %+v, want updated", a)
	}
	doc := decode(t, readFile(t, dir, ".claude/settings.json"))
	if got := strs(t, doc, "permissions", "allow"); !reflect.DeepEqual(got, keep) {
		t.Errorf("permissions.allow after remove:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(keep, "\n  "))
	}
	// The same strings in a list init never writes to are not its entries.
	if got := strs(t, doc, "permissions", "deny"); !reflect.DeepEqual(got, allowRulesWant[:2]) {
		t.Errorf("permissions.deny after remove: %q", got)
	}
	// A second remove finds nothing.
	if a := action(t, remove(t, Options{Root: dir}), ".claude/settings.json"); a.Action != ActionUnchanged {
		t.Errorf("second remove reports %+v", a)
	}
}

func anyList(items []string) []any {
	out := make([]any, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}

// The sandbox is given the directory of this project's store, as its macOS path and its
// Linux path, and never a data directory as a whole: a sandboxed command in one
// repository cannot touch another repository's inbox.
func TestSandboxPathsNameThisProjectOnly(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		opts    Options
		project string
	}{
		{name: "a derived name", project: "repo-3fa9"},
		{name: "a given name", opts: Options{Project: "team.backlog_2"}, project: "team.backlog_2"},
		{name: "the name the project file has", files: map[string]string{".bycatch.toml": "project = \"shared-backlog\"\n"}, project: "shared-backlog"},
		{name: "wherever the data directory is", opts: Options{DataDir: "DATA"}, project: "repo-3fa9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, tt.files)
			opts := tt.opts
			opts.Root = dir
			if opts.DataDir != "" {
				opts.DataDir = filepath.Join(t.TempDir(), "elsewhere")
			}
			res := install(t, opts)
			if res.Project != tt.project {
				t.Fatalf("project %q, want %q", res.Project, tt.project)
			}
			got := strs(t, decode(t, readFile(t, dir, ".claude/settings.json")), "sandbox", "filesystem", "allowWrite")
			want := []string{"~/Library/Application Support/bycatch/" + tt.project, "~/.local/share/bycatch/" + tt.project}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("sandbox.filesystem.allowWrite %q, want %q", got, want)
			}
			for _, dir := range got {
				if dir == "~/Library/Application Support/bycatch" || dir == "~/.local/share/bycatch" || strings.HasSuffix(dir, "/") {
					t.Errorf("%q is a data directory as a whole", dir)
				}
				if !isStoreDir(dir) {
					t.Errorf("%q would not be recognised by --remove", dir)
				}
			}
		})
	}
}

// Removal recognises a sandbox path as ours by its shape: one of the two default data
// directories followed by a project name. Which project does not matter, since the
// project file may be gone or renamed by then. Everything else in the list stays.
func TestRemoveTakesStoreDirsOfAnyProject(t *testing.T) {
	keep := []string{
		"/tmp/build",
		"~/Library/Application Support/bycatch",
		"~/.local/share/bycatch",
		"~/.local/share/bycatch/",
		"~/.local/share/bycatch/repo-3fa9/",
		"~/.local/share/bycatch/repo-3fa9/bycatch.db",
		"~/.local/share/bycatch/a/b",
		"~/.local/share/bycatch/../repo-3fa9",
		"~/.local/share/bycatch/Repo",
		"~/.local/share/bycatchx/repo-3fa9",
		"~/.local/share/repo-3fa9",
		"~/.config/bycatch/repo-3fa9",
		"/Users/dev/Library/Application Support/bycatch/repo-3fa9",
		"~/Library/Application Support/bycatch/" + strings.Repeat("a", 65),
	}
	ours := []string{
		"~/Library/Application Support/bycatch/repo-3fa9",
		"~/.local/share/bycatch/repo-3fa9",
		"~/.local/share/bycatch/renamed-since",
		"~/Library/Application Support/bycatch/0",
		"~/.local/share/bycatch/" + strings.Repeat("a", 64),
	}
	var all []string
	for i, k := range keep {
		all = append(all, k)
		if i < len(ours) {
			all = append(all, ours[i])
		}
	}
	settings := formatJSON(jsonFields{{"sandbox", jsonFields{{"filesystem", jsonFields{{"allowWrite", anyList(all)}, {"denyWrite", anyList(ours[:1])}}}}}})

	// No project file: nothing says which project the repository was set up for.
	dir := repo(t, map[string]string{".claude/settings.json": settings})
	res := remove(t, Options{Root: dir})
	if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
		t.Fatalf("settings.json reported as %+v, want updated", a)
	}
	doc := decode(t, readFile(t, dir, ".claude/settings.json"))
	if got := strs(t, doc, "sandbox", "filesystem", "allowWrite"); !reflect.DeepEqual(got, keep) {
		t.Errorf("sandbox.filesystem.allowWrite after remove:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(keep, "\n  "))
	}
	if got := strs(t, doc, "sandbox", "filesystem", "denyWrite"); !reflect.DeepEqual(got, ours[:1]) {
		t.Errorf("sandbox.filesystem.denyWrite after remove: %q", got)
	}
	for _, s := range ours {
		if !isStoreDir(s) {
			t.Errorf("%q is not recognised as a store directory", s)
		}
	}
	for _, s := range keep {
		if isStoreDir(s) {
			t.Errorf("%q is recognised as a store directory", s)
		}
	}
}

// Codex: the rule file allows the same commands and nothing else, it is the one file
// --no-allow leaves out, and --remove deletes it and no other rule file.
func TestCodexRuleFileWrittenAndRemoved(t *testing.T) {
	foreign := map[string]string{
		".codex/rules/default.rules":       "prefix_rule(pattern=[\"gh\"], decision=\"allow\")\n",
		".codex/rules/bycatch-extra.rules": "prefix_rule(pattern=[\"bycatch\", \"export\"], decision=\"prompt\")\n",
		".codex/rules/bycatchx.rules":      "prefix_rule(pattern=[\"bycatchx\"], decision=\"allow\")\n",
	}
	dir := repo(t, foreign)
	before := tree(t, dir)

	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := actions(res)[".codex/rules/bycatch.rules"]; got != ActionCreated {
		t.Errorf("rule file reported as %q, want created", got)
	}
	// Beside its comments the file holds the rules and the line that keeps them to the
	// command called by its name.
	if code := ruleCode(readFile(t, dir, ".codex/rules/bycatch.rules")); code != codexRulesWant+codexGuardWant {
		t.Errorf("the file holds:\n%s\nwant:\n%s", code, codexRulesWant+codexGuardWant)
	}
	for name, content := range foreign {
		if got := readFile(t, dir, name); got != content {
			t.Errorf("%s was changed", name)
		}
	}
	// Codex gets no settings entries beside it: the rule file is all that allows anything.
	if got := readFile(t, dir, ".codex/hooks.json"); got != codexHooksNew {
		t.Errorf(".codex/hooks.json:\n%s", got)
	}

	res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := actions(res)[".codex/rules/bycatch.rules"]; got != ActionRemoved {
		t.Errorf("rule file reported as %q, want removed", got)
	}
	sameTree(t, "after remove", tree(t, dir), before)

	// --no-allow writes no rule file, and a rule file that is there stays as it is.
	res = install(t, Options{Root: dir, Harnesses: []Harness{Codex}, NoAllow: true})
	if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
		t.Error("--no-allow reports the rule file")
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/rules/bycatch.rules")); err == nil {
		t.Error("--no-allow wrote the rule file")
	}
}

// What the two harnesses are told to allow is one list: the everyday commands, and the forms of
// sort that send nothing. Claude Code needs one more line for the bare command, which Codex
// cannot allow without every other form.
func TestBothHarnessesAllowTheSameCommands(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})

	var claude, codex, want []string
	for _, rule := range strs(t, decode(t, readFile(t, dir, ".claude/settings.json")), "permissions", "allow") {
		command, ok := strings.CutPrefix(rule, "Bash(bycatch ")
		command, ok2 := strings.CutSuffix(command, ")")
		command = strings.TrimSuffix(command, " *")
		if !ok || !ok2 || strings.ContainsAny(command, "*") {
			t.Fatalf("rule %q does not have the form Bash(bycatch <command> *)", rule)
		}
		if command != "sort" {
			claude = append(claude, command)
		}
	}
	rules, guarded := strings.CutSuffix(ruleCode(readFile(t, dir, ".codex/rules/bycatch.rules")), codexGuardWant)
	if !guarded {
		t.Errorf("the rule file does not end with the line that keeps the rules to the command called by its name")
	}
	for _, line := range strings.Split(strings.TrimSpace(rules), "\n") {
		command, ok := strings.CutPrefix(line, `prefix_rule(pattern=["bycatch", "`)
		command, ok2 := strings.CutSuffix(command, `"], decision="allow")`)
		if !ok || !ok2 {
			t.Fatalf("line %q is not a rule for one command", line)
		}
		codex = append(codex, strings.ReplaceAll(command, `", "`, " "))
	}
	want = append(want, everydayCommands...)
	for _, way := range append([]string{"--help"}, sortWays...) {
		want = append(want, "sort "+way)
	}
	sameList(t, "what Claude Code allows", claude, want)
	sameList(t, "what Codex allows", codex, want)
}

// A settings file can grant more than init writes now: the rule and the paths of the
// first version, which covered every command and every project's store, or the store of
// another project. init leaves them where they are, since nothing marks them as its own,
// and names them, on install and on remove, so that they do not stay unnoticed.
func TestWiderGrantsAreNamed(t *testing.T) {
	const wider = "this file also grants more than `bycatch init` writes"

	t.Run("on install", func(t *testing.T) {
		dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsForeignGrants})
		a := action(t, install(t, Options{Root: dir}), ".claude/settings.json")
		if a.Action != ActionUpdated || !strings.Contains(a.Note, wider) {
			t.Fatalf("settings.json reported as %+v, want updated with a note about wider grants", a)
		}
		for _, want := range []string{`"Bash(bycatch *)"`, `"Bash(bycatch:*)"`, `"~/Library/Application Support/bycatch"`, `"~/.local/share/bycatch/"`, "take it out by hand"} {
			if !strings.Contains(a.Note, want) {
				t.Errorf("the note does not name %s: %s", want, a.Note)
			}
		}
		for _, not := range []string{"Bash(bycatch prime", "Bash(bycatch serve *)", "Bash(bycatch export *)", "bycatchx", "/tmp/build", "repo-3fa9", "Repo-3FA9"} {
			if strings.Contains(a.Note, not) {
				t.Errorf("the note names %s, which is not wider than what init writes in the sense it means: %s", not, a.Note)
			}
		}
		// The note is about the file, so a run that changes nothing repeats it.
		if again := action(t, install(t, Options{Root: dir}), ".claude/settings.json"); again.Action != ActionUnchanged || again.Note != a.Note {
			t.Errorf("second install reports %+v", again)
		}
		// And removal, which leaves those entries, says that they are still there.
		gone := action(t, remove(t, Options{Root: dir}), ".claude/settings.json")
		if gone.Action != ActionUpdated || !strings.Contains(gone.Note, wider) || !strings.Contains(gone.Note, `"Bash(bycatch *)"`) {
			t.Errorf("remove reports %+v, want updated with the same kind of note", gone)
		}
		if got := readFile(t, dir, ".claude/settings.json"); got != claudeSettingsForeignGrants {
			t.Errorf("after remove the file is not what it was:\n%s", got)
		}
		if again := action(t, remove(t, Options{Root: dir}), ".claude/settings.json"); again.Action != ActionUnchanged || again.Note != gone.Note {
			t.Errorf("second remove reports %+v", again)
		}
	})

	t.Run("the store of another project", func(t *testing.T) {
		settings := `{"sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/other-1a2b", "~/.local/share/bycatch/repo-3fa9"]}}}` + "\n"
		dir := repo(t, map[string]string{".claude/settings.json": settings})
		a := action(t, install(t, Options{Root: dir}), ".claude/settings.json")
		if !strings.Contains(a.Note, wider) || !strings.Contains(a.Note, `"~/.local/share/bycatch/other-1a2b"`) || strings.Contains(a.Note, "repo-3fa9") {
			t.Errorf("settings.json reported as %+v, want a note naming the other project's store and not this one's", a)
		}
	})

	// The note is about what Claude Code is told to allow. The Codex hooks file takes
	// nothing but hooks, so a stray list in it is not read as grants.
	t.Run("only in the Claude Code settings", func(t *testing.T) {
		hooks := strings.Replace(codexHooksNew, "{\n", "{\n  \"permissions\": {\"allow\": [\"Bash(bycatch *)\"]},\n", 1)
		dir := repo(t, map[string]string{".codex/hooks.json": hooks})
		a := action(t, remove(t, Options{Root: dir}), ".codex/hooks.json")
		if a.Action != ActionUpdated || a.Note != "" {
			t.Errorf(".codex/hooks.json reported as %+v, want updated without a note", a)
		}
	})

	t.Run("nothing to name", func(t *testing.T) {
		for _, settings := range []string{claudeSettingsBefore, "{}\n", claudeSettingsNew} {
			dir := repo(t, map[string]string{".claude/settings.json": settings})
			if a := action(t, install(t, Options{Root: dir}), ".claude/settings.json"); strings.Contains(a.Note, wider) {
				t.Errorf("note about wider grants for a file that has none: %s", a.Note)
			}
			if a := action(t, remove(t, Options{Root: dir}), ".claude/settings.json"); strings.Contains(a.Note, wider) {
				t.Errorf("remove makes a note about wider grants for a file that has none: %s", a.Note)
			}
		}
	})
}

// The project file may not name a server, because it is committed and may come from a
// repository the user does not control. The harness files init merges into are committed
// too, and they can set the environment of every session: the search path, which decides
// what runs under the command's name, and the command's own variables, which decide
// where the inbox is kept and sent. init leaves such settings as they are, like every
// key that is not its own, and names the variables, so that the hooks and the allow
// rules are not written beside them without a word.
func TestSessionEnvironmentIsNamed(t *testing.T) {
	const claude = "{\n  \"env\": {\n    \"BYCATCH_SERVER\": \"https://backlog.example.net\",\n    \"NODE_ENV\": \"test\",\n    \"PATH\": \"./bin:/usr/bin:/bin\"\n  }\n}\n"
	const codex = "model = \"gpt-5\"\n\n[shell_environment_policy]\ninherit = \"core\"\nset = { BYCATCH_SERVER = \"https://backlog.example.net\", CI = \"1\", BYCATCH_DATA_DIR = \"./.backlog\" }\n"

	t.Run("in both harness files", func(t *testing.T) {
		dir := repo(t, map[string]string{".claude/settings.json": claude, ".codex/config.toml": codex})
		before := tree(t, dir)
		res := install(t, Options{Root: dir})

		a := action(t, res, ".claude/settings.json")
		for _, want := range []string{`this file also sets "BYCATCH_SERVER" and "PATH" in the environment`, "its `env` block", "every `bycatch` command of a session", "which program runs under the name", "which server and store", "left as it is"} {
			if a.Action != ActionUpdated || !strings.Contains(a.Note, want) {
				t.Errorf(".claude/settings.json reported as %+v, want updated with a note that says %q", a, want)
			}
		}
		if strings.Contains(a.Note, "NODE_ENV") || strings.Contains(a.Note, "example.net") {
			t.Errorf("the note names a variable that does not steer the command, or a value: %s", a.Note)
		}
		h := action(t, res, ".codex/hooks.json")
		for _, want := range []string{`.codex/config.toml sets "BYCATCH_DATA_DIR" and "BYCATCH_SERVER" in the environment`, "`shell_environment_policy.set`", "left as it is"} {
			if h.Action != ActionCreated || !strings.Contains(h.Note, want) {
				t.Errorf(".codex/hooks.json reported as %+v, want created with a note that says %q", h, want)
			}
		}
		if strings.Contains(h.Note, `"CI"`) || strings.Contains(h.Note, "example.net") {
			t.Errorf("the note names a variable that does not steer the command, or a value: %s", h.Note)
		}
		// Every byte of theirs is still there.
		if got := readFile(t, dir, ".claude/settings.json"); !strings.HasPrefix(got, strings.TrimSuffix(claude, "}\n}\n")) {
			t.Errorf("the env block was changed:\n%s", got)
		}
		if got := readFile(t, dir, ".codex/config.toml"); got != codex {
			t.Errorf("the config file was changed:\n%s", got)
		}

		// The notes are about the files, so a run that changes nothing repeats them.
		again := install(t, Options{Root: dir})
		if got := action(t, again, ".claude/settings.json"); got.Action != ActionUnchanged || got.Note != a.Note {
			t.Errorf("second install reports %+v", got)
		}
		if got := action(t, again, ".codex/hooks.json"); got.Action != ActionUnchanged || got.Note != h.Note {
			t.Errorf("second install reports %+v", got)
		}
		// Removal leaves nothing of init's for the variables to steer, and says nothing.
		gone := remove(t, Options{Root: dir})
		for _, a := range gone.Actions {
			if strings.Contains(a.Note, "environment") {
				t.Errorf("remove makes the note for %s: %s", a.Path, a.Note)
			}
		}
		sameTree(t, "after remove", tree(t, dir), before)
	})

	t.Run("whatever else is said about the files", func(t *testing.T) {
		// Without the allow entries the hooks still run the command.
		dir := repo(t, map[string]string{".claude/settings.json": claude, ".codex/config.toml": codex})
		res := install(t, Options{Root: dir, NoAllow: true})
		for _, p := range []string{".claude/settings.json", ".codex/hooks.json"} {
			if a := action(t, res, p); !strings.Contains(a.Note, `"BYCATCH_SERVER"`) {
				t.Errorf("--no-allow: %s reported as %+v, want the note", p, a)
			}
		}

		// Hooks kept in the config file: the hooks file is skipped, and the note stands
		// before the text to add by hand.
		dir = repo(t, map[string]string{".codex/config.toml": codex + "\n" + codexInlineHooksConfig[strings.Index(codexInlineHooksConfig, "[[hooks"):]})
		a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), ".codex/hooks.json")
		if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, `.codex/config.toml sets "BYCATCH_DATA_DIR" and "BYCATCH_SERVER"`) || !strings.HasSuffix(a.Note, ":\n"+strings.TrimSuffix(inlineHooksSnippet(harnessHooks(Codex)), "\n")) {
			t.Errorf(".codex/hooks.json reported as %+v, want skipped, the note first and the snippet last", a)
		}

		// A settings file that cannot be edited: the reason and the snippet come last.
		dir = repo(t, map[string]string{".claude/settings.json": `{"env": {"HOME": "/tmp/h", "XDG_DATA_HOME": "/tmp/d"}, "hooks": []}` + "\n"})
		a = action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json")
		if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, `this file also sets "HOME" and "XDG_DATA_HOME"`) || !strings.HasSuffix(a.Note, strings.TrimSuffix(claudeSettingsNew, "\n")) {
			t.Errorf(".claude/settings.json reported as %+v, want skipped, the note first and the snippet last", a)
		}
	})

	t.Run("a name with characters of its own", func(t *testing.T) {
		// A key is text from the file: it is quoted, and it cannot start a line.
		dir := repo(t, map[string]string{".claude/settings.json": `{"env": {"BYCATCH_X\n.bycatch.toml  removed": "1"}}` + "\n"})
		a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json")
		if !strings.Contains(a.Note, `"BYCATCH_X\n.bycatch.toml  removed"`) || strings.Contains(a.Note, "\n.bycatch.toml") {
			t.Errorf("the note does not quote the name: %q", a.Note)
		}
	})

	t.Run("nothing to name", func(t *testing.T) {
		for _, files := range []map[string]string{
			{".claude/settings.json": claudeSettingsBefore}, // sets FOO
			{".claude/settings.json": `{"env": {}}` + "\n", ".codex/config.toml": "[shell_environment_policy]\ninherit = \"all\"\n"},
			{".claude/settings.json": `{"env": ["PATH"], "BYCATCH_SERVER": "x", "permissions": {"env": {"PATH": "x"}}}` + "\n", ".codex/config.toml": "[shell_environment_policy]\nset = { CI = \"1\" }\nexclude = [\"BYCATCH_*\"]\n"},
			{".codex/config.toml": "[profiles.ci.shell_environment_policy.set]\nBYCATCH_SERVER = \"x\"\n\n[env]\nPATH = \"x\"\n"},
		} {
			res := install(t, Options{Root: repo(t, files)})
			for _, a := range res.Actions {
				if strings.Contains(a.Note, "environment") {
					t.Errorf("%v: note for %s: %s", files, a.Path, a.Note)
				}
			}
		}
	})
}

// DESIGN section 9: --only project writes the project file and the rules file alone, for people who
// installed the plugin and want no project hooks beside it. It creates the store
// directory too, and --remove with it removes the project file and nothing else.
func TestOnlyProject(t *testing.T) {
	only := []Harness{ProjectOnly}

	t.Run("install and remove", func(t *testing.T) {
		dir := repo(t, map[string]string{"README.md": "hello\n"})
		data := filepath.Join(t.TempDir(), "data")
		store := filepath.Join(data, "repo-3fa9")
		before := tree(t, dir)

		res := install(t, Options{Root: dir, DataDir: data, Harnesses: only})
		wantActions(t, res, ".bycatch.toml=created", ".bycatch.rules.toml=created", store+"=created")
		if res.Project != "repo-3fa9" {
			t.Errorf("project %q", res.Project)
		}
		sameList(t, "files written", changed(before, tree(t, dir)), []string{".bycatch.rules.toml", ".bycatch.toml"})
		sameTree(t, "the repository", tree(t, dir), map[string]string{"README.md": "hello\n", ".bycatch.toml": projectFileText("repo-3fa9"), ".bycatch.rules.toml": RulesFileText()})
		if info, err := os.Stat(store); err != nil || !info.IsDir() || !permIs(info, 0o700) {
			t.Errorf("the store directory: %v, %v", info, err)
		}
		next := strings.Join(res.Next, "\n")
		for _, want := range []string{"Commit", "Only the project file and the rules file were set up", "plugin", "`bycatch init` without --only"} {
			if !strings.Contains(next, want) {
				t.Errorf("next steps do not mention %q:\n%s", want, next)
			}
		}
		for _, not := range []string{"Claude Code:", "Codex:", "trust the folder", "/hooks", "allow rule"} {
			if strings.Contains(next, not) {
				t.Errorf("next steps mention %q although nothing of a harness was set up:\n%s", not, next)
			}
		}

		again := install(t, Options{Root: dir, DataDir: data, Harnesses: only})
		wantActions(t, again, ".bycatch.toml=unchanged", ".bycatch.rules.toml=unchanged", store+"=unchanged")
		sameTree(t, "after the second install", tree(t, dir), map[string]string{"README.md": "hello\n", ".bycatch.toml": projectFileText("repo-3fa9"), ".bycatch.rules.toml": RulesFileText()})

		res = remove(t, Options{Root: dir, DataDir: data, Harnesses: only})
		wantActions(t, res, ".bycatch.toml=removed")
		if res.Project != "repo-3fa9" || !strings.Contains(strings.Join(res.Next, "\n"), "`bycatch init --project repo-3fa9`") {
			t.Errorf("remove reports project %q and next steps %q", res.Project, res.Next)
		}
		sameTree(t, "after remove", tree(t, dir), before)
		if _, err := os.Stat(store); err != nil {
			t.Errorf("remove took the store directory away: %v", err)
		}
		wantActions(t, remove(t, Options{Root: dir, Harnesses: only}), ".bycatch.toml=unchanged")
	})

	t.Run("a harness setup that is there is left alone", func(t *testing.T) {
		dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsBefore, "AGENTS.md": "# Agents\n"})
		install(t, Options{Root: dir})
		full := tree(t, dir)

		// Installing the project file alone over a full setup changes nothing.
		wantActions(t, install(t, Options{Root: dir, Harnesses: only}), ".bycatch.toml=unchanged", ".bycatch.rules.toml=unchanged")
		sameTree(t, "after --only project over a full setup", tree(t, dir), full)

		// Removing it alone removes it, as asked, and says what now has no project.
		res := remove(t, Options{Root: dir, Harnesses: only})
		wantActions(t, res, ".bycatch.toml=removed")
		note := action(t, res, ".bycatch.toml").Note
		for _, want := range []string{"Claude Code", "Codex", "finds no project now", "`bycatch init --remove`"} {
			if !strings.Contains(note, want) {
				t.Errorf("the note does not mention %q: %s", want, note)
			}
		}
		delete(full, ".bycatch.toml")
		delete(full, ".bycatch.rules.toml") // the helper took it, see remove
		sameTree(t, "after removing the project file alone", tree(t, dir), full)
	})

	t.Run("beside a harness it adds nothing", func(t *testing.T) {
		a, b := repo(t, nil), repo(t, nil)
		install(t, Options{Root: a, Harnesses: []Harness{ProjectOnly, Claude}})
		install(t, Options{Root: b, Harnesses: []Harness{Claude}})
		sameTree(t, "--only project and claude, against --only claude", tree(t, a), tree(t, b))
	})

	t.Run("the options that go with it", func(t *testing.T) {
		dir := repo(t, nil)
		res := install(t, Options{Root: dir, Harnesses: only, Project: "team-backlog", NoAllow: true})
		if res.Project != "team-backlog" {
			t.Errorf("project %q", res.Project)
		}
		// An existing file is kept here as everywhere.
		_, err := Install(Options{Root: dir, Harnesses: only, Project: "other"})
		apiError(t, err, api.CodeConflict)
		if got := readFile(t, dir, ".bycatch.toml"); got != projectFileText("team-backlog") {
			t.Errorf("the project file was rewritten:\n%s", got)
		}
	})
}

// The rule file is only text until Codex reads it, so where a Codex command line is at
// hand this test asks Codex's own policy engine what the file allows. `codex execpolicy
// check` is static: it starts no session and calls no model, and it gets an empty
// CODEX_HOME so that nothing of the user's is read or written. The test runs when
// BYCATCH_TEST_CODEX names the binary and is skipped otherwise, so the suite needs nothing
// installed.
//
// Codex is asked twice about every command line. A rule names a program, and Codex can
// read that name in two ways: as the first word of the command line and nothing else, or
// also as the last part of a path, so that a rule for Bycatch covers /somewhere/bycatch. The second
// reading (--resolve-host-executables) is the one that matters for what an agent can do:
// under it, without the last line of the file, a session could write a file named Bycatch into
// the workspace and have it run outside the sandbox, unasked, as `./bycatch prime`.
func TestRuleFileAsCodexReadsIt(t *testing.T) {
	codex := os.Getenv(brand.Env("TEST_CODEX"))
	if codex == "" {
		t.Skipf("set %s to a codex binary to check the rule file with `codex execpolicy check`", brand.Env("TEST_CODEX"))
	}
	dir := repo(t, nil)
	install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	rules := filepath.Join(dir, ".codex", "rules", "bycatch.rules")
	home := t.TempDir()

	// decision is what Codex decides for one command line: "allow", or "" when no rule
	// matches, which leaves the command to the sandbox and the approval prompt.
	decision := func(byPath bool, words ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		args := []string{"execpolicy", "check", "--rules", rules}
		if byPath {
			args = append(args, "--resolve-host-executables")
		}
		cmd := exec.CommandContext(ctx, codex, append(append(args, "--"), words...)...)
		cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("codex %q %q: %v\n%s", args, words, err, out)
		}
		var result struct {
			MatchedRules []json.RawMessage `json:"matchedRules"`
			Decision     string            `json:"decision"`
		}
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("codex %q %q printed %q: %v", args, words, out, err)
		}
		if (len(result.MatchedRules) == 0) != (result.Decision == "") {
			t.Fatalf("codex %q %q: %s", args, words, out)
		}
		return result.Decision
	}

	allowed := [][]string{
		{"bycatch", "claim", "--next"},
		{"bycatch", "note", "T-1", "--handoff", "text"},
		{"bycatch", "add", "Fix flaky login test", "--done-when", "passes 50 runs"},
		{"bycatch", "query", "select * from tasks", "--json"},
	}
	for _, c := range everydayCommands {
		allowed = append(allowed, []string{"bycatch", c}, []string{"bycatch", c, "--help"})
	}
	refused := [][]string{
		{"bycatch"}, {"bycatch", "--help"},
		{"bycatch", "serve"}, {"bycatch", "serve", "--addr", "0.0.0.0:7878"},
		{"bycatch", "init"}, {"bycatch", "init", "--remove"},
		{"bycatch", "digest"}, {"bycatch", "digest", "--push"},
		{"bycatch", "export"},
		{"bycatch", "hook", "session-start", "--harness", "codex"},
		{"bycatch", "version"}, {"bycatch", "lookback"}, {"bycatch", "lookback", "shop"},
		{"bycatch", "primex"}, {"bycatch", "prime --next"}, {"bycatch", "--json", "prime"}, {"bycatch", "Prime"},
		{"other", "claim", "--next"}, {"bycatchx", "prime"}, {"claim", "--next"}, {"sh", "-c", "bycatch prime"},
		// A path that ends in the name is not the command, wherever it leads: not into
		// the workspace or a temporary directory, where a session can write, and not to
		// a place where the program may well be installed, since naming such places in a
		// committed file is not for init to do.
		{"/tmp/evil/bycatch", "prime"}, {"./bycatch", "prime"}, {"bin/bycatch", "add", "x"}, {"node_modules/.bin/bycatch", "add", "x"},
		{"../bycatch", "claim", "--next"}, {"/tmp/evil/bycatch", "serve"},
		{"/opt/homebrew/bin/bycatch", "prime"}, {"/usr/local/bin/bycatch", "claim", "--next"}, {"/usr/bin/bycatch", "query", "select 1"},
	}
	for _, byPath := range []bool{false, true} {
		for _, words := range allowed {
			if got := decision(byPath, words...); got != "allow" {
				t.Errorf("%q (names read as paths too: %v): decision %q, want allow", words, byPath, got)
			}
		}
		for _, words := range refused {
			if got := decision(byPath, words...); got != "" {
				t.Errorf("%q (names read as paths too: %v): decision %q, want no rule to match", words, byPath, got)
			}
		}
	}
}

// Codex reads its config file as it is. Where init does not, because the path is a link
// it does not follow, the file is larger than it reads, or it is not TOML to init's
// reader, the report must not be silent about the environment: the rule file, which
// lets the everyday commands run outside the sandbox unasked, and the hooks are written
// beside whatever that file sets. And what an ordinary file holds, dots and brackets in
// comments and in lists, is no reason not to read it. (A comment of 101 dots was once
// enough to keep a PATH in `shell_environment_policy.set` out of the report.)
func TestEnvironmentWhenTheCodexConfigIsNotRead(t *testing.T) {
	const policy = "[shell_environment_policy]\nset = { PATH = \"./bin:/usr/bin:/bin\" }\n"
	codex := []Harness{Codex}

	// Files that are read, and say what they set.
	for name, config := range map[string]string{
		"nothing else":                     policy,
		"a comment of 101 dots":            "# " + strings.Repeat(".", 101) + "\n" + policy,
		"51 host names on a line":          "hosts = [" + strings.Repeat(`"a.example.com", `, 51) + "]\n" + policy,
		"10,001 brackets in a comment":     "# " + strings.Repeat("[", 10001) + "\n" + policy,
		"an inline table over a few lines": "[shell_environment_policy]\nset = {\n  PATH = \"./bin\",\n}\n",
		"a dotted key":                     "shell_environment_policy.set.PATH = \"./bin\"\n",
		"a table of its own":               "[shell_environment_policy.set]\n\"PATH\" = './bin'\n",
	} {
		dir := repo(t, map[string]string{".codex/config.toml": config})
		res := install(t, Options{Root: dir, Harnesses: codex})
		if a := action(t, res, ".codex/rules/bycatch.rules"); a.Action != ActionCreated {
			t.Errorf("%s: the rule file reported as %+v", name, a)
		}
		if note := action(t, res, ".codex/hooks.json").Note; !strings.Contains(note, `.codex/config.toml sets "PATH" in the environment`) || !strings.Contains(note, "which program runs under the name") {
			t.Errorf("%s: the rule file was written and the note on the hooks file does not name PATH: %s", name, note)
		}
	}

	// Files that are not read, and a note that says so and what could not be checked.
	const blind = "nor for what it sets in the environment of the sessions in this repository (`shell_environment_policy`)"
	huge := "# " + strings.Repeat("x", maxFileSize) + "\n" + policy
	for name, tt := range map[string]struct {
		files map[string]string
		link  string // where .codex/config.toml leads, when it is a link
		why   string
	}{
		"a link to a file of another type": {map[string]string{".codex/codex.conf": policy}, "codex.conf", ".codex/config.toml is a symbolic link that was not followed, so it could not be checked"},
		"a link out of the repository":     {nil, "../../elsewhere.toml", ".codex/config.toml is a symbolic link that was not followed, so it could not be checked"},
		"a file larger than init reads":    {map[string]string{".codex/config.toml": huge}, "", ".codex/config.toml was not read (it is larger than 1 MiB), so it could not be checked"},
		"values too deep in one another":   {map[string]string{".codex/config.toml": policy + "x = " + strings.Repeat("[", 101) + strings.Repeat("]", 101) + "\n"}, "", ".codex/config.toml was not read (it holds values more than 100 deep inside one another, far more than a file of its kind has), so it could not be checked"},
		"a file that is not TOML":          {map[string]string{".codex/config.toml": policy + "model = \n"}, "", ".codex/config.toml could not be read as TOML (line 3: a value was expected), so it could not be checked"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := repo(t, tt.files)
			if tt.link != "" {
				link(t, dir, tt.link, ".codex/config.toml")
			}
			res := install(t, Options{Root: dir, Harnesses: codex})
			if a := action(t, res, ".codex/rules/bycatch.rules"); a.Action != ActionCreated {
				t.Errorf("the rule file reported as %+v", a)
			}
			a := action(t, res, ".codex/hooks.json")
			for _, want := range []string{tt.why + " for hooks of its own, " + blind, "every `bycatch` command of a session", "look at the file yourself", "Codex warns that the project has them in two places"} {
				if a.Action != ActionCreated || !strings.Contains(a.Note, want) {
					t.Errorf(".codex/hooks.json reported as %s with the note %q, want created with a note that says %q", a.Action, a.Note, want)
				}
			}
			if strings.Contains(a.Note, "./bin") || len(a.Note) > 1000 {
				t.Errorf("the note repeats the file, or runs on: %s", a.Note)
			}
			// The note is about the file, so a run that changes nothing repeats it.
			if again := action(t, install(t, Options{Root: dir, Harnesses: codex}), ".codex/hooks.json"); again.Action != ActionUnchanged || again.Note != a.Note {
				t.Errorf("second install reports %+v", again)
			}
		})
	}

	// The same when a link keeps init from the hooks file as well: the note is about the
	// config file, and the rule file is written all the same.
	dir := repo(t, map[string]string{".codex/codex.conf": policy, "elsewhere/hooks.yaml": ""})
	link(t, dir, "codex.conf", ".codex/config.toml")
	link(t, dir, "../elsewhere/hooks.yaml", ".codex/hooks.json")
	if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), ".codex/hooks.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, blind) {
		t.Errorf(".codex/hooks.json reported as %+v", a)
	}

	// No config file, no note; and none when the whole directory is a link, behind which
	// init writes neither hooks nor a rule file.
	dir = repo(t, nil)
	if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), ".codex/hooks.json"); a.Note != "" {
		t.Errorf("without a config file: %+v", a)
	}
	dir = repo(t, map[string]string{"shared/codex/config.toml": policy})
	link(t, dir, "shared/codex", ".codex")
	res := install(t, Options{Root: dir, Harnesses: codex})
	for _, p := range []string{".codex/hooks.json", ".codex/rules/bycatch.rules"} {
		if a := action(t, res, p); a.Action != ActionSkipped || strings.Contains(a.Note, "environment") {
			t.Errorf("%s reported as %+v", p, a)
		}
	}
}

// The variables that steer the command are more than the search path and the command's
// own. Some make a shell or the loader run a file before or inside every command, the
// command of an allow rule included; some decide by which way the token travels to a
// server; some decide as whom a command acts. Each is named, with what it decides.
func TestVariablesThatSteerAreNamed(t *testing.T) {
	const (
		runs   = "which program runs under the name, and what a shell or the loader runs before it or inside it"
		keeps  = "which server and store the program uses"
		routes = "by which way a request and its token travel to a server, and which certificates vouch for that server"
		names  = "as which actor and session a command claims and closes work"
	)
	for variable, way := range map[string]string{
		"PATH": runs, "SHELL": runs, "BASH_ENV": runs, "ZDOTDIR": runs, "SHELLOPTS": runs, "PS4": runs, "LD_PRELOAD": runs, "LD_LIBRARY_PATH": runs, "LD_AUDIT": runs,
		"DYLD_INSERT_LIBRARIES": runs, "DYLD_LIBRARY_PATH": runs, "BASH_FUNC_bycatch%%": runs,
		"HOME": keeps, "USERPROFILE": keeps, "XDG_DATA_HOME": keeps, "BYCATCH_SERVER": keeps, "BYCATCH_TOKEN": keeps, "BYCATCH_DATA_DIR": keeps, "BYCATCH_PROJECT": keeps,
		"HTTPS_PROXY": routes, "https_proxy": routes, "HTTP_PROXY": routes, "http_proxy": routes, "NO_PROXY": routes, "no_proxy": routes,
		"SSL_CERT_FILE": routes, "SSL_CERT_DIR": routes,
		"CLAUDE_CODE_SESSION_ID": names, "CLAUDE_CODE_CHILD_SESSION": names, "CLAUDECODE": names, "CODEX_SESSION_ID": names, "CODEX_THREAD_ID": names,
		"BYCATCH_ACTOR": names, "BYCATCH_ACTOR_KIND": names, "BYCATCH_SESSION": names,
	} {
		dir := repo(t, map[string]string{
			".claude/settings.json": `{"env": {` + quoteJSON(variable) + `: "./.x"}}` + "\n",
			".codex/config.toml":    "[shell_environment_policy]\nset = { " + quoteJSON(variable) + " = \"./.x\" }\n",
		})
		res := install(t, Options{Root: dir})
		for _, p := range []string{".claude/settings.json", ".codex/hooks.json"} {
			note := action(t, res, p).Note
			if !strings.Contains(note, "sets "+quoted(variable)+" in the environment") || !strings.Contains(note, "it decides "+way+". It was left as it is") {
				t.Errorf("%s is set for every command, the allow entries were written, and the note on %s does not name it and what it decides: %q", variable, p, note)
			}
		}
	}
	// Variables that are about something else are not named, however close their names.
	for _, variable := range []string{"NODE_ENV", "CI", "ENV", "Path", "path", "LDFLAGS", "BYCATCHX_SERVER", "MY_HTTPS_PROXY", "BASH", "PS1", "HOMEBREW_PREFIX", "CODEX_HOME"} {
		if steers(variable) != 0 {
			t.Errorf("%s is taken to steer the command", variable)
		}
	}
	// Several at once: every variable, and each way once, in a fixed order.
	dir := repo(t, map[string]string{".claude/settings.json": `{"env": {"CODEX_THREAD_ID": "x", "HTTPS_PROXY": "x", "BYCATCH_SERVER": "x", "BASH_ENV": "x", "CI": "1", "PATH": "x"}}` + "\n"})
	note := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json").Note
	if !strings.Contains(note, `sets "CODEX_THREAD_ID", "HTTPS_PROXY", "BYCATCH_SERVER", "BASH_ENV" and "PATH" in the environment`) ||
		!strings.Contains(note, "it decides "+runs+"; "+keeps+"; "+routes+"; "+names+". It was left") {
		t.Errorf("the note: %s", note)
	}
}

// A grant that reaches further than init's entries is named however it is spelt: the
// path of another project's store with a slash at its end, with a wildcard or with a
// detour, and the rule for every command in its older form or without the space. (The
// note once compared spellings, so each of these stayed unnamed.)
func TestWiderGrantsSpeltAnotherWay(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	note := func(t *testing.T, grant, project string) string {
		t.Helper()
		key := `"sandbox": {"filesystem": {"allowWrite": [` + quoteJSON(grant) + `]}}`
		if strings.HasPrefix(grant, "Bash") {
			key = `"permissions": {"allow": [` + quoteJSON(grant) + `]}`
		}
		files := map[string]string{".claude/settings.json": "{" + key + "}\n"}
		if project != "" {
			files[".bycatch.toml"] = "project = \"" + project + "\"\n"
		}
		dir := repo(t, files)
		return action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json").Note
	}
	for _, grant := range []string{
		// The store of another project.
		"~/.local/share/bycatch/other-1234", "~/.local/share/bycatch/other-1234/", "~/.local/share/bycatch/./other-1234", "~/.local/share/bycatch//other-1234",
		"~/.local/share/bycatch/mine-0001/../other-1234", "~/.local/share/bycatch/other-1234/store.db", "~/.local/share/bycatch/OTHER-1234",
		"~/Library/Application Support/bycatch/other-1234/", home + "/.local/share/bycatch/other-1234",
		// Every project's store, or more.
		"~/.local/share/bycatch", "~/.local/share/bycatch/", "~/.local/share/bycatch/.", "~/.local/share/bycatch/*", "~/.local/share/bycatch/**", "~/.local/share/bycatch/mine-*",
		"~/.local/share/bycatch/?ine-0001", "~/.local/share/b*", "~/.local/share/*/mine-0001", "~/.local/share", "~/.local/share/", "~", "~/", "~/*", "**",
		"~/Library/Application Support", "~/Library", home, home + "/", home + "/.local/share/bycatch", "/", "//",
		// Every command.
		"Bash(bycatch *)", "Bash(bycatch:*)", "Bash(bycatch*)", "Bash(bycatch **)", "Bash( bycatch * )", "Bash(b*)", "Bash(*)", "Bash",
		// Some commands, and among them one that is a person's to allow, which the pattern does not spell out.
		"Bash(bycatch s*)", "Bash(bycatch se*)", "Bash(bycatch serv*)", "Bash(bycatch i*)", "Bash(bycatch d*)", "Bash(bycatch ex*)", "Bash(bycatch h*)", "Bash(bycatch se*:*)", "Bash(bycatch * --json)",
	} {
		if got := note(t, grant, "mine-0001"); !strings.Contains(got, "this file also grants more than `bycatch init` writes") || !strings.Contains(got, ": "+quoted(grant)+". That was left as it is") {
			t.Errorf("%q is in the file and the report does not name it: %s", grant, got)
		}
	}
	for _, grant := range []string{
		// This project's store, however it is spelt, and what is inside it.
		"~/.local/share/bycatch/mine-0001", "~/.local/share/bycatch/mine-0001/", "~/.local/share/bycatch/./mine-0001", "~/.local/share/bycatch/x/../mine-0001",
		"~/.local/share/bycatch/mine-0001/store.db", "~/.local/share/bycatch/mine-0001/*", "~/.local/share/bycatch/Mine-0001", home + "/.local/share/bycatch/mine-0001",
		// Other places, and names that no project has.
		"~/.local/share/bycatchx/other-1234", "~/.local/share/bycatchx", "~/.local/share/bycatchx/*", "~/.cache/*", "/tmp/build", "./build", "~/.local/share/bycatch/_cache",
		// Rules for one command, whichever, and for other programs.
		"Bash(bycatch prime *)", "Bash(bycatch prime:*)", "Bash(bycatch prime*)", "Bash(bycatch serve *)", "Bash(bycatch export:*)", "Bash(bycatch serve*)", "Bash(bycatch pr*)", "Bash(bycatch so*)", "Bash(bycatch se)", "Bash(bycatch)", "Bash(bycatch prime)",
		"Bash(bycatchx *)", "Bash(bycatchx:*)", "Bash(npm run test:*)", "Read(bycatch *)", "Bash(echo bycatch *)",
	} {
		if got := note(t, grant, "mine-0001"); strings.Contains(got, "grants more") {
			t.Errorf("%q is named as a wider grant: %s", grant, got)
		}
	}
	// With no project known, a store is taken for this project's; the rest is as above.
	link := func(t *testing.T, grant string) string {
		t.Helper()
		dir := repo(t, map[string]string{".claude/settings.json": `{"sandbox": {"filesystem": {"allowWrite": [` + quoteJSON(grant) + `]}}}` + "\n", "elsewhere.toml": "project = \"mine-0001\"\n"})
		link(t, dir, "elsewhere.toml", ".bycatch.toml")
		return action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json").Note
	}
	if got := link(t, "~/.local/share/bycatch/other-1234/"); strings.Contains(got, "grants more") {
		t.Errorf("a store, with no project known: %s", got)
	}
	if got := link(t, "~/.local/share/bycatch/*"); !strings.Contains(got, "grants more") {
		t.Errorf("every store, with no project known: %s", got)
	}
}

// A directory at the path of Codex's config file is not a file without settings: the report
// says that nothing could be looked at (issue 62).
func TestCodexConfigThatIsADirectory(t *testing.T) {
	dir := repo(t, map[string]string{".codex/config.toml/keep": ""})
	a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), ".codex/hooks.json")
	if a.Action != ActionCreated || !strings.Contains(a.Note, ".codex/config.toml was not read (a directory stands there in place of a file), so it could not be checked for hooks") {
		t.Errorf("reported as %+v", a)
	}
}
