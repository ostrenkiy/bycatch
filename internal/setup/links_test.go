package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// link makes a symbolic link in a test repository.
func link(t *testing.T, dir, target, name string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
}

// Repositories link one instruction or settings file to another so that two tools read
// the same text. A link at one of init's paths stays a link: the change is made to the
// file it names, and --remove gives that file back as it was.
func TestLinksAreWrittenThrough(t *testing.T) {
	tests := []struct {
		name   string
		files  map[string]string
		target string // what the link says
		at     string // where the link stands
		real   string // the file the change should land in
		want   string // its content after install
	}{
		{
			name:   "AGENTS.md is a link to CLAUDE.md",
			files:  map[string]string{"CLAUDE.md": "# Project\n\nUse tabs.\n"},
			target: "CLAUDE.md", at: "AGENTS.md", real: "CLAUDE.md",
			want: "# Project\n\nUse tabs.\n\n" + AgentsBlock() + "\n",
		},
		{
			name:   "AGENTS.md is a link to an empty file in another directory",
			files:  map[string]string{"docs/agents.md": ""},
			target: "docs/agents.md", at: "AGENTS.md", real: "docs/agents.md",
			want: AgentsBlock() + "\n",
		},
		{
			name:   "settings.json is a link out of its directory",
			files:  map[string]string{"config/claude.json": claudeSettingsBefore},
			target: "../config/claude.json", at: ".claude/settings.json", real: "config/claude.json",
			want: claudeSettingsAfter,
		},
		{
			name:   "hooks.json is a link to an empty object",
			files:  map[string]string{"shared/hooks.json": "{}\n"},
			target: "../shared/hooks.json", at: ".codex/hooks.json", real: "shared/hooks.json",
			want: codexHooksNew,
		},
		{
			name:   "a chain of two links",
			files:  map[string]string{"docs/agents.md": "Text.\n"},
			target: "docs/latest.md", at: "AGENTS.md", real: "docs/agents.md",
			want: "Text.\n\n" + AgentsBlock() + "\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, tt.files)
			if tt.name == "a chain of two links" {
				link(t, dir, "agents.md", "docs/latest.md")
			}
			link(t, dir, tt.target, tt.at)
			before := tree(t, dir)

			res := install(t, Options{Root: dir})
			a := action(t, res, tt.at)
			if a.Action != ActionUpdated || !strings.Contains(a.Note, "symbolic link; the change was made to "+tt.real) {
				t.Errorf("%s reported as %+v, want updated with a note naming %s", tt.at, a, tt.real)
			}
			installed := tree(t, dir)
			if installed[tt.at] != "-> "+tt.target {
				t.Errorf("%s is no longer the link it was: %q", tt.at, installed[tt.at])
			}
			if installed[tt.real] != tt.want {
				t.Errorf("%s:\n%s\nwant:\n%s", tt.real, installed[tt.real], tt.want)
			}

			again := install(t, Options{Root: dir})
			if got := action(t, again, tt.at); got.Action != ActionUnchanged || got.Note != "" {
				t.Errorf("second run reports %+v", got)
			}
			sameTree(t, "after the second install", tree(t, dir), installed)

			res = remove(t, Options{Root: dir})
			if got := action(t, res, tt.at).Action; got != ActionUpdated {
				t.Errorf("remove reports %s as %q, want updated: the file behind a link is not init's to delete", tt.at, got)
			}
			sameTree(t, "after remove", tree(t, dir), before)
		})
	}
}

// A file that is ours as a whole can be a link too, as when one skill file serves both
// harnesses. It is written through; removal takes the link and says so.
func TestLinkedSkillFile(t *testing.T) {
	dir := repo(t, nil)
	if err := os.MkdirAll(filepath.Join(dir, ".agents/skills/tq"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, dir, "../../../.agents/skills/tq/SKILL.md", ".claude/skills/tq/SKILL.md")

	res := install(t, Options{Root: dir})
	if got := action(t, res, ".claude/skills/tq/SKILL.md").Action; got != ActionCreated {
		t.Errorf("the linked skill reported as %q, want created", got)
	}
	installed := tree(t, dir)
	if installed[".claude/skills/tq/SKILL.md"] != "-> ../../../.agents/skills/tq/SKILL.md" || installed[".agents/skills/tq/SKILL.md"] != SkillText() {
		t.Errorf("the link or the skill behind it is not as expected")
	}
	for _, a := range install(t, Options{Root: dir}).Actions {
		if a.Action != ActionUnchanged {
			t.Errorf("second run: %s reported as %q", a.Path, a.Action)
		}
	}

	// A removal that fails after the link is gone puts the link back as a link.
	readOnly(t, filepath.Join(dir, ".codex/rules"))
	if _, err := Remove(Options{Root: dir}); err == nil {
		t.Fatal("no error")
	}
	sameTree(t, "after the failed remove", tree(t, dir), installed)
	if err := os.Chmod(filepath.Join(dir, ".codex/rules"), 0o755); err != nil {
		t.Fatal(err)
	}

	res = remove(t, Options{Root: dir})
	a := action(t, res, ".claude/skills/tq/SKILL.md")
	if a.Action != ActionRemoved || !strings.Contains(a.Note, "symbolic link") {
		t.Errorf("the linked skill reported as %+v, want removed with a note that it was a link", a)
	}
	sameTree(t, "after remove", tree(t, dir), map[string]string{})
}

// A link at a shared file that init may not or cannot follow is someone's arrangement,
// like a settings file with comments: that file is reported as skipped, with what to add
// by hand, and the rest of the setup goes ahead. Nothing behind the link is touched.
func TestLinksThatAreNotFollowed(t *testing.T) {
	tests := []struct {
		name  string
		path  string
		setup func(t *testing.T, dir, outside string)
		why   string
		add   string // what the note gives to add by hand
	}{
		{
			name: "a relative link out of the repository", path: "AGENTS.md",
			setup: func(t *testing.T, dir, outside string) {
				link(t, dir, "../"+filepath.Base(outside)+"/notes.md", "AGENTS.md")
			},
			why: "leads out of the repository", add: AgentsBlock(),
		},
		{
			name: "an absolute link", path: "AGENTS.md",
			setup: func(t *testing.T, dir, outside string) { link(t, dir, filepath.Join(outside, "notes.md"), "AGENTS.md") },
			why:   "leads out of the repository", add: AgentsBlock(),
		},
		{
			name: "two links that point at each other", path: "AGENTS.md",
			setup: func(t *testing.T, dir, outside string) {
				link(t, dir, "OTHER.md", "AGENTS.md")
				link(t, dir, "AGENTS.md", "OTHER.md")
			},
			why: "too many symbolic links", add: AgentsBlock(),
		},
		{
			name: "a link into a directory that does not exist", path: "AGENTS.md",
			setup: func(t *testing.T, dir, outside string) {
				link(t, dir, "missing/dir/agents.md", "AGENTS.md")
			},
			why: "passes through a directory that is missing", add: AgentsBlock(),
		},
		{
			name: "settings linked out of the repository", path: ".claude/settings.json",
			setup: func(t *testing.T, dir, outside string) {
				link(t, dir, filepath.Join(outside, "notes.md"), ".claude/settings.json")
			},
			why: "leads out of the repository", add: strings.TrimSuffix(claudeSettingsNew, "\n"),
		},
		{
			name: "hooks linked through a directory that is itself a link", path: ".codex/hooks.json",
			setup: func(t *testing.T, dir, outside string) {
				// .codex is config/codex, so "../shared.json" from inside it is
				// config/shared.json, not shared.json at the root.
				if err := os.MkdirAll(filepath.Join(dir, "config/codex"), 0o755); err != nil {
					t.Fatal(err)
				}
				link(t, dir, "config/codex", ".codex")
				link(t, dir, "../shared.json", "config/codex/hooks.json")
				if err := os.WriteFile(filepath.Join(dir, "shared.json"), []byte("{}\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			why: "passes through a directory that is missing or is itself a link", add: strings.TrimSuffix(codexHooksNew, "\n"),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			dir, outside := filepath.Join(parent, "repo"), filepath.Join(parent, "outside")
			for _, d := range []string{dir, outside} {
				if err := os.Mkdir(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(outside, "notes.md"), []byte("not ours\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			tt.setup(t, dir, outside)
			before := tree(t, parent)

			res := install(t, Options{Root: dir})
			a := action(t, res, tt.path)
			if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, "the path is a symbolic link that was not followed (") || !strings.Contains(a.Note, tt.why) || !strings.HasSuffix(a.Note, ":\n"+tt.add) {
				t.Errorf("%s reported as %+v\nwant skipped, the reason %q, and the text to add by hand", tt.path, a, tt.why)
			}
			for _, other := range res.Actions {
				if other.Path != tt.path && other.Action != ActionCreated {
					t.Errorf("%s reported as %q; one link that is not followed should not hold up the rest", other.Path, other.Action)
				}
			}
			installed := tree(t, parent)
			for name, content := range before {
				if installed[name] != content {
					t.Errorf("%s was changed by the install", name)
				}
			}

			again := install(t, Options{Root: dir})
			if got := action(t, again, tt.path); got != a {
				t.Errorf("second run reports %+v", got)
			}
			sameTree(t, "after the second install", tree(t, parent), installed)

			res = remove(t, Options{Root: dir})
			if got := action(t, res, tt.path); got.Action != ActionSkipped || !strings.Contains(got.Note, "not followed") {
				t.Errorf("remove reports %s as %+v, want skipped", tt.path, got)
			}
			sameTree(t, "after remove", tree(t, parent), before)
		})
	}
}

// A path that is ours as a whole is different: the setup is incomplete without it, so a
// link there that leads out of the repository stops the run. Removal takes such a link
// away as the directory entry it is, and never looks behind it.
func TestOwnedPathLinkedOutOfTheRepository(t *testing.T) {
	parent := t.TempDir()
	dir, outside := filepath.Join(parent, "repo"), filepath.Join(parent, "outside")
	for _, d := range []string{dir, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "elsewhere.rules"), []byte("not ours\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link(t, dir, filepath.Join(outside, "elsewhere.rules"), ".codex/rules/tq.rules")
	before := tree(t, parent)

	_, err := Install(Options{Root: dir, Rand: suffix()})
	if err == nil {
		t.Fatal("no error")
	}
	e := apiError(t, err, api.CodeConflict)
	if !strings.Contains(e.Message, "cannot write .codex/rules/tq.rules") || !strings.Contains(e.Message, "leads out of the repository") {
		t.Errorf("message: %s", e.Message)
	}
	sameTree(t, "after the failed install", tree(t, parent), before)

	res := remove(t, Options{Root: dir})
	a := action(t, res, ".codex/rules/tq.rules")
	if a.Action != ActionRemoved || !strings.Contains(a.Note, "the link was removed, not the file it names") {
		t.Errorf("the rule file reported as %+v", a)
	}
	sameTree(t, "after remove", tree(t, parent), map[string]string{"repo/": "", "outside/": "", "outside/elsewhere.rules": "not ours\n"})
}
