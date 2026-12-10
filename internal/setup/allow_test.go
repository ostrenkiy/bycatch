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

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// DESIGN section 9, "What is pre-allowed, and what is not". The allow entries are as
// narrow as using the backlog needs: one rule per everyday command for each harness, and
// write access to this one project's store. These tests pin the strings.

// Claude Code: permissions.allow gets exactly the fourteen rules, sandbox.filesystem.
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
	wantDirs := append(append([]string{}, foreignDirs...), "~/Library/Application Support/tq/repo-3fa9", "~/.local/share/tq/repo-3fa9")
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
		if rule == "Bash(tq *)" {
			t.Error("init wrote a rule for every command")
		}
	}

	res := remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
		t.Errorf("settings.json reported as %+v, want updated", a)
	}
	sameTree(t, "after remove", tree(t, dir), before)
}

// Removal recognises exactly the fourteen rule strings as ours, wherever in the allow
// list they stand and however they got there.
func TestRemoveTakesExactlyOurRules(t *testing.T) {
	var all []string
	keep := []string{
		"Bash(tq *)", "Bash(tq:*)", "Bash(tq)", "Bash(tq init *)", "Bash(tq serve *)", "Bash(tq digest *)", "Bash(tq export *)",
		"Bash(tq hook *)", "Bash(tq version *)", "Bash(tq prime)", "Bash(tq prime:*)", "Bash(tq prime*)", "Bash( tq prime *)",
		"Bash(tq prime --json *)", "Bash(sudo tq prime *)", "Bash(TQ prime *)", "Read(tq prime *)", "Bash(git status)",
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
// repository cannot touch another repository's backlog.
func TestSandboxPathsNameThisProjectOnly(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		opts    Options
		project string
	}{
		{name: "a derived name", project: "repo-3fa9"},
		{name: "a given name", opts: Options{Project: "team.backlog_2"}, project: "team.backlog_2"},
		{name: "the name the project file has", files: map[string]string{".tq.toml": "project = \"shared-backlog\"\n"}, project: "shared-backlog"},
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
			want := []string{"~/Library/Application Support/tq/" + tt.project, "~/.local/share/tq/" + tt.project}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("sandbox.filesystem.allowWrite %q, want %q", got, want)
			}
			for _, dir := range got {
				if dir == "~/Library/Application Support/tq" || dir == "~/.local/share/tq" || strings.HasSuffix(dir, "/") {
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
		"~/Library/Application Support/tq",
		"~/.local/share/tq",
		"~/.local/share/tq/",
		"~/.local/share/tq/repo-3fa9/",
		"~/.local/share/tq/repo-3fa9/tq.db",
		"~/.local/share/tq/a/b",
		"~/.local/share/tq/../repo-3fa9",
		"~/.local/share/tq/Repo",
		"~/.local/share/tqx/repo-3fa9",
		"~/.local/share/repo-3fa9",
		"~/.config/tq/repo-3fa9",
		"/Users/dev/Library/Application Support/tq/repo-3fa9",
		"~/Library/Application Support/tq/" + strings.Repeat("a", 65),
	}
	ours := []string{
		"~/Library/Application Support/tq/repo-3fa9",
		"~/.local/share/tq/repo-3fa9",
		"~/.local/share/tq/renamed-since",
		"~/Library/Application Support/tq/0",
		"~/.local/share/tq/" + strings.Repeat("a", 64),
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
		".codex/rules/default.rules":  "prefix_rule(pattern=[\"gh\"], decision=\"allow\")\n",
		".codex/rules/tq-extra.rules": "prefix_rule(pattern=[\"tq\", \"export\"], decision=\"prompt\")\n",
		".codex/rules/tqx.rules":      "prefix_rule(pattern=[\"tqx\"], decision=\"allow\")\n",
	}
	dir := repo(t, foreign)
	before := tree(t, dir)

	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := actions(res)[".codex/rules/tq.rules"]; got != ActionCreated {
		t.Errorf("rule file reported as %q, want created", got)
	}
	text := readFile(t, dir, ".codex/rules/tq.rules")
	lines := strings.SplitAfter(text, "\n")
	comment := 0
	for comment < len(lines) && strings.HasPrefix(lines[comment], "#") {
		comment++
	}
	if rules := strings.Join(lines[comment:], ""); rules != codexRulesWant {
		t.Errorf("the rules in the file:\n%s\nwant:\n%s", rules, codexRulesWant)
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
	if got := actions(res)[".codex/rules/tq.rules"]; got != ActionRemoved {
		t.Errorf("rule file reported as %q, want removed", got)
	}
	sameTree(t, "after remove", tree(t, dir), before)

	// --no-allow writes no rule file, and a rule file that is there stays as it is.
	res = install(t, Options{Root: dir, Harnesses: []Harness{Codex}, NoAllow: true})
	if _, ok := actions(res)[".codex/rules/tq.rules"]; ok {
		t.Error("--no-allow reports the rule file")
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/rules/tq.rules")); err == nil {
		t.Error("--no-allow wrote the rule file")
	}
}

// What the two harnesses are told to allow is one list.
func TestBothHarnessesAllowTheSameCommands(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})

	var claude []string
	for _, rule := range strs(t, decode(t, readFile(t, dir, ".claude/settings.json")), "permissions", "allow") {
		command, ok := strings.CutPrefix(rule, "Bash(tq ")
		command, ok2 := strings.CutSuffix(command, " *)")
		if !ok || !ok2 || strings.ContainsAny(command, " *") {
			t.Fatalf("rule %q does not have the form Bash(tq <command> *)", rule)
		}
		claude = append(claude, command)
	}
	var codex []string
	for _, line := range strings.Split(readFile(t, dir, ".codex/rules/tq.rules"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		command, ok := strings.CutPrefix(line, `prefix_rule(pattern=["tq", "`)
		command, ok2 := strings.CutSuffix(command, `"], decision="allow")`)
		if !ok || !ok2 {
			t.Fatalf("line %q is not a rule for one command", line)
		}
		codex = append(codex, command)
	}
	if !reflect.DeepEqual(claude, codex) || !reflect.DeepEqual(claude, everydayCommands) {
		t.Errorf("Claude Code allows %v\nCodex allows       %v\nwant, for both,    %v", claude, codex, everydayCommands)
	}
}

// A settings file can grant more than init writes now: the rule and the paths of the
// first version, which covered every command and every project's store, or the store of
// another project. init leaves them where they are, since nothing marks them as its own,
// and names them, on install and on remove, so that they do not stay unnoticed.
func TestWiderGrantsAreNamed(t *testing.T) {
	const wider = "this file also grants more than `tq init` writes"

	t.Run("on install", func(t *testing.T) {
		dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsForeignGrants})
		a := action(t, install(t, Options{Root: dir}), ".claude/settings.json")
		if a.Action != ActionUpdated || !strings.Contains(a.Note, wider) {
			t.Fatalf("settings.json reported as %+v, want updated with a note about wider grants", a)
		}
		for _, want := range []string{`"Bash(tq *)"`, `"~/Library/Application Support/tq"`, `"~/.local/share/tq/"`, "take it out by hand"} {
			if !strings.Contains(a.Note, want) {
				t.Errorf("the note does not name %s: %s", want, a.Note)
			}
		}
		for _, not := range []string{"Bash(tq:*)", "Bash(tq serve *)", "tqx", "/tmp/build", "repo-3fa9"} {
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
		if gone.Action != ActionUpdated || !strings.Contains(gone.Note, wider) || !strings.Contains(gone.Note, `"Bash(tq *)"`) {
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
		settings := `{"sandbox": {"filesystem": {"allowWrite": ["~/.local/share/tq/other-1a2b", "~/.local/share/tq/repo-3fa9"]}}}` + "\n"
		dir := repo(t, map[string]string{".claude/settings.json": settings})
		a := action(t, install(t, Options{Root: dir}), ".claude/settings.json")
		if !strings.Contains(a.Note, wider) || !strings.Contains(a.Note, `"~/.local/share/tq/other-1a2b"`) || strings.Contains(a.Note, "repo-3fa9") {
			t.Errorf("settings.json reported as %+v, want a note naming the other project's store and not this one's", a)
		}
	})

	// The note is about what Claude Code is told to allow. The Codex hooks file takes
	// nothing but hooks, so a stray list in it is not read as grants.
	t.Run("only in the Claude Code settings", func(t *testing.T) {
		hooks := strings.Replace(codexHooksNew, "{\n", "{\n  \"permissions\": {\"allow\": [\"Bash(tq *)\"]},\n", 1)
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

// DESIGN section 9: --only project writes the project file alone, for people who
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
		wantActions(t, res, ".tq.toml=created", store+"=created")
		if res.Project != "repo-3fa9" {
			t.Errorf("project %q", res.Project)
		}
		sameList(t, "files written", changed(before, tree(t, dir)), []string{".tq.toml"})
		sameTree(t, "the repository", tree(t, dir), map[string]string{"README.md": "hello\n", ".tq.toml": projectFileText("repo-3fa9")})
		if info, err := os.Stat(store); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Errorf("the store directory: %v, %v", info, err)
		}
		next := strings.Join(res.Next, "\n")
		for _, want := range []string{"Commit", "Only the project file was set up", "plugin", "`tq init` without --only"} {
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
		wantActions(t, again, ".tq.toml=unchanged", store+"=unchanged")
		sameTree(t, "after the second install", tree(t, dir), map[string]string{"README.md": "hello\n", ".tq.toml": projectFileText("repo-3fa9")})

		res = remove(t, Options{Root: dir, DataDir: data, Harnesses: only})
		wantActions(t, res, ".tq.toml=removed")
		if res.Project != "repo-3fa9" || !strings.Contains(strings.Join(res.Next, "\n"), "`tq init --project repo-3fa9`") {
			t.Errorf("remove reports project %q and next steps %q", res.Project, res.Next)
		}
		sameTree(t, "after remove", tree(t, dir), before)
		if _, err := os.Stat(store); err != nil {
			t.Errorf("remove took the store directory away: %v", err)
		}
		wantActions(t, remove(t, Options{Root: dir, Harnesses: only}), ".tq.toml=unchanged")
	})

	t.Run("a harness setup that is there is left alone", func(t *testing.T) {
		dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsBefore, "AGENTS.md": "# Agents\n"})
		install(t, Options{Root: dir})
		full := tree(t, dir)

		// Installing the project file alone over a full setup changes nothing.
		wantActions(t, install(t, Options{Root: dir, Harnesses: only}), ".tq.toml=unchanged")
		sameTree(t, "after --only project over a full setup", tree(t, dir), full)

		// Removing it alone removes it, as asked, and says what now has no project.
		res := remove(t, Options{Root: dir, Harnesses: only})
		wantActions(t, res, ".tq.toml=removed")
		note := action(t, res, ".tq.toml").Note
		for _, want := range []string{"Claude Code", "Codex", "finds no project now", "`tq init --remove`"} {
			if !strings.Contains(note, want) {
				t.Errorf("the note does not mention %q: %s", want, note)
			}
		}
		delete(full, ".tq.toml")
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
		if got := readFile(t, dir, ".tq.toml"); got != projectFileText("team-backlog") {
			t.Errorf("the project file was rewritten:\n%s", got)
		}
	})
}

// The rule file is only text until Codex reads it, so where a Codex command line is at
// hand this test asks Codex's own policy engine what the file allows. `codex execpolicy
// check` is static: it starts no session and calls no model, and it gets an empty
// CODEX_HOME so that nothing of the user's is read or written. The test runs when
// TQ_TEST_CODEX names the binary and is skipped otherwise, so the suite needs nothing
// installed.
func TestRuleFileAsCodexReadsIt(t *testing.T) {
	codex := os.Getenv(brand.Env("TEST_CODEX"))
	if codex == "" {
		t.Skipf("set %s to a codex binary to check the rule file with `codex execpolicy check`", brand.Env("TEST_CODEX"))
	}
	dir := repo(t, nil)
	install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	rules := filepath.Join(dir, ".codex", "rules", "tq.rules")
	home := t.TempDir()

	// decision is what Codex decides for one command line: "allow", or "" when no rule
	// matches, which leaves the command to the sandbox and the approval prompt.
	decision := func(words ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, codex, append([]string{"execpolicy", "check", "--rules", rules, "--"}, words...)...)
		cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("codex execpolicy check %q: %v\n%s", words, err, out)
		}
		var result struct {
			MatchedRules []json.RawMessage `json:"matchedRules"`
			Decision     string            `json:"decision"`
		}
		if err := json.Unmarshal(out, &result); err != nil {
			t.Fatalf("codex execpolicy check %q printed %q: %v", words, out, err)
		}
		if (len(result.MatchedRules) == 0) != (result.Decision == "") {
			t.Fatalf("codex execpolicy check %q: %s", words, out)
		}
		return result.Decision
	}

	allowed := [][]string{
		{"tq", "claim", "--next"},
		{"tq", "note", "T-1", "--handoff", "text"},
		{"tq", "add", "Fix flaky login test", "--done-when", "passes 50 runs"},
		{"tq", "query", "select * from tasks", "--json"},
	}
	for _, c := range everydayCommands {
		allowed = append(allowed, []string{"tq", c}, []string{"tq", c, "--help"})
	}
	for _, words := range allowed {
		if got := decision(words...); got != "allow" {
			t.Errorf("%q: decision %q, want allow", words, got)
		}
	}
	refused := [][]string{
		{"tq"}, {"tq", "--help"},
		{"tq", "serve"}, {"tq", "serve", "--addr", "0.0.0.0:7878"},
		{"tq", "init"}, {"tq", "init", "--remove"},
		{"tq", "digest"}, {"tq", "digest", "--push"},
		{"tq", "export"},
		{"tq", "hook", "session-start", "--harness", "codex"},
		{"tq", "version"},
		{"tq", "primex"}, {"tq", "prime --next"}, {"tq", "--json", "prime"}, {"tq", "Prime"},
		{"other", "claim", "--next"}, {"tqx", "prime"}, {"claim", "--next"}, {"sh", "-c", "tq prime"},
	}
	for _, words := range refused {
		if got := decision(words...); got != "" {
			t.Errorf("%q: decision %q, want no rule to match", words, got)
		}
	}
}
