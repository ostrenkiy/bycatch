package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// What `init` of v0.4.0, the last version under the former name, made in a repository with
// formerRules as its AGENTS.md and formerSettings as its settings. The files are what that
// program wrote, so they are not to be brought in line with the texts of today.
const (
	formerRules    = "# Rules\n\nRun make.\n"
	formerSettings = "{\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(make *)\",\n      \"Bash(tq sort *)\"\n    ]\n  }\n}\n"
)

// formerRepo is a repository as v0.4.0 set it up, with the loop or with the tracker.
func formerRepo(t *testing.T, kind string) string {
	t.Helper()
	files := map[string]string{}
	for _, part := range strings.Split(readFile(t, "testdata", "v0.4.0-"+kind+".txt"), "\n-- ") {
		name, content, ok := strings.Cut(strings.TrimPrefix(part, "-- "), " --\n")
		if !ok {
			t.Fatalf("no name in %q", part)
		}
		files[name] = strings.TrimSuffix(content, "\n") + "\n"
	}
	return repo(t, files)
}

// An install brings a repository over: afterwards nothing in it calls the former name but
// what is not ours or has a reason, the settings are the ones it had, and a second run has
// nothing to do.
func TestInstallOverTheFormerName(t *testing.T) {
	for _, kind := range []string{"loop", "tracker"} {
		t.Run(kind, func(t *testing.T) {
			dir := formerRepo(t, kind)
			before := tree(t, dir)
			res := install(t, Options{Root: dir})
			if res.Project != "repo-3fa9" {
				t.Errorf("the project is %q, want the one it was", res.Project)
			}
			after := tree(t, dir)
			for name := range after {
				if strings.Contains(name, brand.Former) {
					t.Errorf("%s is still there", name)
				}
			}
			for _, name := range []string{".bycatch.toml", ".claude/skills/bycatch/SKILL.md", ".agents/skills/bycatch/SKILL.md", ".codex/rules/bycatch.rules"} {
				if after[name] == "" {
					t.Errorf("%s is not there", name)
				}
			}
			if a := action(t, res, ".bycatch.toml"); a.Action != ActionCreated || !strings.Contains(a.Note, brand.FormerProjectFile()) {
				t.Errorf("the project file is reported as %+v", a)
			}
			for name := range after {
				if info, err := os.Stat(filepath.Join(dir, name)); err != nil || info.IsDir() {
					continue
				}
				text := readFile(t, dir, name)
				// A person's own rule stays, and so do the places of a store that was not moved.
				for _, own := range []string{`"Bash(tq sort *)"`, "Application Support/tq/repo-3fa9", ".local/share/tq/repo-3fa9"} {
					if name == ".claude/settings.json" && strings.Count(text, own) != 1 {
						t.Errorf("%s holds %s %d times", name, own, strings.Count(text, own))
					}
					text = strings.ReplaceAll(text, own, "")
				}
				for _, word := range strings.FieldsFunc(text, func(r rune) bool { return r < '0' || r > '9' && r < 'A' || r > 'Z' && r < 'a' || r > 'z' }) {
					if word == brand.Former {
						t.Errorf("%s still names %s:\n%s", name, brand.Former, text)
						break
					}
				}
			}
			if strings.Count(readFile(t, dir, "AGENTS.md"), brand.MarkerBegin()) != 1 {
				t.Errorf("AGENTS.md:\n%s", readFile(t, dir, "AGENTS.md"))
			}
			if old := before[brand.FormerRulesFile()]; old != "" {
				got := readFile(t, dir, brand.RulesFile())
				if uncommented(got) != uncommented(readFile(t, formerRepo(t, kind), brand.FormerRulesFile())) {
					t.Errorf("the choices changed on the way:\n%s", got)
				}
			}

			again := install(t, Options{Root: dir})
			for _, a := range again.Actions {
				if a.Action != ActionUnchanged {
					t.Errorf("second run: %s reported as %q", a.Path, a.Action)
				}
			}
			sameTree(t, "after the second install", tree(t, dir), after)
		})
	}
}

// uncommented is a TOML file without its comments, which is all that may differ.
func uncommented(text string) string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if at := strings.Index(line, "#"); at == 0 || at > 0 && !strings.ContainsAny(line[:at], `"'`) {
			line = line[:at]
		}
		if at := strings.LastIndex(line, "  # "); at > 0 {
			line = line[:at]
		}
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// Taking the setup out works in one step from either name, and leaves what was there first.
func TestRemoveOfTheFormerName(t *testing.T) {
	for _, kind := range []string{"loop", "tracker"} {
		for _, moved := range []bool{false, true} {
			name := kind + ", not brought over"
			rules := brand.FormerRulesFile()
			if moved {
				name, rules = kind+", brought over", brand.RulesFile()
			}
			t.Run(name, func(t *testing.T) {
				dir := formerRepo(t, kind)
				if moved {
					install(t, Options{Root: dir})
				}
				remove(t, Options{Root: dir})
				got := tree(t, dir)
				// The rules file is a person's: remove leaves it under either name.
				if (got[rules] != "") != (kind == "loop") {
					t.Errorf("the rules file: %v", got)
				}
				delete(got, rules)
				sameTree(t, "after remove", got, tree(t, repo(t, map[string]string{"AGENTS.md": formerRules, ".claude/settings.json": formerSettings})))
			})
		}
	}
}

// --no-allow leaves the allow entries of both names alone, and still replaces the hooks.
func TestNoAllowOverTheFormerName(t *testing.T) {
	dir := formerRepo(t, "loop")
	install(t, Options{Root: dir, NoAllow: true})
	got := readFile(t, dir, ".claude/settings.json")
	if !strings.Contains(got, `"Bash(tq add *)"`) || strings.Contains(got, `"Bash(bycatch add *)"`) {
		t.Errorf("the allow rules changed:\n%s", got)
	}
	if strings.Contains(got, "tq hook ") || !strings.Contains(got, "bycatch hook stop") {
		t.Errorf("the hooks are not those of today:\n%s", got)
	}
}

// A store that is still in the place of the former name is reachable from the sandbox where
// an install of that time wrote its entries, and nowhere else.
func TestNoteForAStoreOfTheFormerName(t *testing.T) {
	const moved = "do not cover a store that was moved"
	home := t.TempDir()
	setHome(t, home)
	data := filepath.Join(home, ".local", "share", brand.Former)
	store := filepath.Join(data, "repo-3fa9")
	if a := action(t, install(t, Options{Root: formerRepo(t, "loop"), DataDir: data}), store); strings.Contains(a.Note, moved) {
		t.Errorf("the entries reach it, and the note says they do not: %q", a.Note)
	}
	if a := action(t, install(t, Options{Root: repo(t, nil), DataDir: data}), store); !strings.Contains(a.Note, moved) {
		t.Errorf("no note, though no entry reaches it: %q", a.Note)
	}
}
