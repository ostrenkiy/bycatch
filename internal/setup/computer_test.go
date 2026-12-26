package setup

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A computer whose user has settings of their own in both harnesses.
func newComputer(t *testing.T, files map[string]string) Computer {
	t.Helper()
	home := t.TempDir()
	c := Computer{Home: home, DataDir: filepath.Join(home, "data", brand.Name), Claude: filepath.Join(home, ".claude"), Codex: filepath.Join(home, ".codex")}
	for _, dir := range []string{c.Claude, c.Codex} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		path := filepath.Join(home, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

// homeTree lists what is below a directory: each file with its text, each folder.
func homeTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			out[rel+"/"] = ""
		case d.Type()&fs.ModeSymlink != 0:
			to, err := os.Readlink(p)
			out[rel] = "-> " + to
			return err
		default:
			text, err := os.ReadFile(p)
			out[rel] = string(text)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameHome(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for name, text := range want {
		if now, ok := got[name]; !ok || now != text {
			t.Errorf("%s: %s was\n%s\nand is (there: %v)\n%s", what, name, text, ok, now)
		}
	}
	for name := range got {
		if _, ok := want[name]; !ok {
			t.Errorf("%s: %s is new", what, name)
		}
	}
}

func installAll(t *testing.T, c Computer) ComputerResult {
	t.Helper()
	res, err := InstallComputer(c)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// What the setup of a computer puts in, its --remove takes out again, to the byte.
func TestAComputerIsAsItWasAfterRemove(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"nothing there": {},
		"settings of the user's own": {
			".claude/settings.json":     "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"say done\"}]}]\n  },\n  \"permissions\": {\"allow\": [\"Bash(ls *)\"]},\n  \"sandbox\": {\"excludedCommands\": [\"docker *\"]}\n}\n",
			".claude/CLAUDE.md":         "Be brief.\n",
			".claude/skills/x/SKILL.md": "mine\n",
			".codex/config.toml":        "model = \"o\"\n",
			".codex/AGENTS.md":          "Be brief.",
			".codex/hooks.json":         "{\"hooks\": {\"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"say done\"}]}]}}",
			".zshrc":                    "alias ll='ls -l'\n",
		},
		"Windows line ends": {
			".claude/settings.json": "{\r\n\t\"model\": \"opus\"\r\n}\r\n",
			".codex/AGENTS.md":      "Be brief.\r\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer(t, files)
			if files[".zshrc"] != "" {
				c.Profile, c.PathDir = filepath.Join(c.Home, ".zshrc"), filepath.Join(c.Home, ".local", "bin")
			}
			before := homeTree(t, c.Home)
			if !installAll(t, c).Changed() {
				t.Fatal("nothing was set up")
			}
			after := homeTree(t, c.Home)
			if res := installAll(t, c); res.Changed() {
				t.Errorf("a second run changed something: %+v", res.Actions)
			}
			sameHome(t, "after a second run", homeTree(t, c.Home), after)
			if _, err := RemoveComputer(c); err != nil {
				t.Fatal(err)
			}
			got := homeTree(t, c.Home)
			delete(got, "data/")
			delete(got, "data/"+brand.Name+"/")
			sameHome(t, "after --remove", got, before)
		})
	}
}

// The parts of a look back need no question on a person's own computer. What opens a project asks, and
// a repository gets no rule for either.
func TestALookBackAsksOnce(t *testing.T) {
	c := newComputer(t, nil)
	installAll(t, c)
	tree := homeTree(t, c.Home)
	claude, codex := tree[".claude/settings.json"], tree[".codex/rules/"+brand.Name+".rules"]
	for _, rule := range []string{`"Bash(bycatch lookback)"`, `"Bash(bycatch lookback --help)"`, `"Bash(bycatch lookback --all)"`, `"Bash(bycatch lookback --part *)"`} {
		if !strings.Contains(claude, rule) {
			t.Errorf("no rule %s:\n%s", rule, claude)
		}
	}
	if n := strings.Count(claude, "lookback"); n != 4 {
		t.Errorf("%d rules for the look back:\n%s", n, claude)
	}
	if !strings.Contains(codex, `"lookback", "--part"]`) || strings.Contains(codex, `"lookback"]`) {
		t.Errorf("the rules of Codex:\n%s", codex)
	}
	if strings.Contains(rulesText(), "lookback") {
		t.Error("a repository allows the look back")
	}
}

// Many people keep these files in a folder of dotfiles and link to them.
func TestAComputerWithLinkedSettings(t *testing.T) {
	c := newComputer(t, map[string]string{"dotfiles/settings.json": "{\"model\": \"opus\"}\n"})
	link := filepath.Join(c.Claude, "settings.json")
	if err := os.Symlink(filepath.Join("..", "dotfiles", "settings.json"), link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	before := homeTree(t, c.Home)
	installAll(t, c)
	if got := homeTree(t, c.Home); !strings.HasPrefix(got[".claude/settings.json"], "-> ") {
		t.Error("the link was replaced by a file")
	} else if !strings.Contains(got["dotfiles/settings.json"], "hook session-start") {
		t.Error("the hooks are not in the file that the link leads to")
	}
	if _, err := RemoveComputer(c); err != nil {
		t.Fatal(err)
	}
	got := homeTree(t, c.Home)
	delete(got, "data/")
	delete(got, "data/"+brand.Name+"/")
	sameHome(t, "after --remove", got, before)
}

// The plugin brings hooks and a skill. The setup leaves them to it, and takes out its own when the
// plugin came later. Codex does not see the plugin.
func TestAComputerWithThePlugin(t *testing.T) {
	c := newComputer(t, map[string]string{".claude/settings.json": "{}\n"})
	installAll(t, c)
	settings := filepath.Join(c.Claude, "settings.json")
	text, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	with := strings.Replace(string(text), "{", "{\"enabledPlugins\": {\""+brand.Name+"@"+brand.Name+"\": true}, ", 1)
	if err := os.WriteFile(settings, []byte(with), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := installAll(t, c); !res.Plugin {
		t.Error("the plugin was not seen")
	}
	got := homeTree(t, c.Home)
	if text := got[".claude/settings.json"]; strings.Contains(text, " hook ") || !strings.Contains(text, "Bash("+brand.Name+" add *)") {
		t.Errorf("the settings beside the plugin:\n%s", text)
	}
	if _, ok := got[".claude/skills/"+brand.SkillName()+"/SKILL.md"]; ok {
		t.Error("the skill is there beside the one of the plugin")
	}
	if !strings.Contains(got[".codex/hooks.json"], " hook ") {
		t.Error("Codex has no hooks")
	}
}

// The hooks change with the choice of --below, and are never there twice.
func TestAComputerThatLooksBelow(t *testing.T) {
	c := newComputer(t, nil)
	for _, c.Below = range []bool{false, true, false} {
		installAll(t, c)
		text := homeTree(t, c.Home)[".claude/settings.json"]
		want := 0
		if c.Below {
			want = 4
		}
		if n, below := strings.Count(text, " hook "), strings.Count(text, " --below"); n != 4 || below != want {
			t.Errorf("--below %v: %d hooks, %d of them with it:\n%s", c.Below, n, below, text)
		}
	}
}

// A new answer replaces the one before, and everything else in the rules stays.
func TestAComputerGetsAnotherHome(t *testing.T) {
	c := newComputer(t, nil)
	for _, answer := range []string{"files", "Linear, team Web"} {
		choices, bad := rules.Topics[0].Choices(answer)
		if bad != nil {
			t.Fatal(bad)
		}
		c.Homes = choices
		installAll(t, c)
	}
	r, err := rules.LoadPersonal(c.DataDir, c.Home)
	if err != nil {
		t.Fatal(err)
	}
	task, _ := r.Kind("task")
	decision, _ := r.Kind("decision")
	if task.Spot() != "Linear, team Web" || decision.Home != rules.HomeUndecided {
		t.Errorf("tasks go to %q (%s), decisions to %q", task.Spot(), task.Home, decision.Home)
	}
}

// Settings with nothing in them were there before, and are there after: only a file that the setup
// made goes with it.
func TestComputerLeavesEmptySettings(t *testing.T) {
	for _, bare := range []string{"{}", "{}\n"} {
		c := newComputer(t, map[string]string{".claude/settings.json": bare})
		before := homeTree(t, c.Home)
		for range 2 {
			if _, err := InstallComputer(c); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := RemoveComputer(c); err != nil {
			t.Fatal(err)
		}
		after := homeTree(t, c.Home)
		if strings.TrimSpace(after[".claude/settings.json"]) != "{}" {
			t.Errorf("settings.json is %q", after[".claude/settings.json"])
		}
		after[".claude/settings.json"] = bare
		for name := range after { // the folder of the notes stays
			if strings.HasPrefix(name, "data/") {
				delete(after, name)
			}
		}
		sameHome(t, "after the removal", after, before)
	}
}
