package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

const claudeSettingsBefore = `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          { "type": "command", "command": "./scripts/check.sh" }
        ]
      }
    ],
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          { "type": "command", "command": "echo hello" }
        ]
      }
    ]
  },
  "permissions": {
    "allow": ["Bash(npm run test:*)", "Read(~/.zshrc)"],
    "deny": ["Bash(curl *)"]
  },
  "env": { "FOO": "bar" }
}
`

// What init makes of the file above: every original byte in place, our entries after the
// ones that were there, laid out the way their neighbours are.
const claudeSettingsAfter = `{
  "$schema": "https://json.schemastore.org/claude-code-settings.json",
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          { "type": "command", "command": "./scripts/check.sh" }
        ]
      }
    ],
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          { "type": "command", "command": "echo hello" }
        ]
      },
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness claude-code || true",
            "timeout": 10
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Read|Edit|Write|NotebookEdit|Bash|PowerShell",
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook file --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook stop --harness claude-code || true",
            "timeout": 10
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-end --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ]
  },
  "permissions": {
    "allow": ["Bash(npm run test:*)", "Read(~/.zshrc)", "Bash(bycatch sort)", "Bash(bycatch sort --help)", "Bash(bycatch sort --show *)", "Bash(bycatch sort --ask *)", "Bash(bycatch sort --done *)", "Bash(bycatch sort --drop *)", "Bash(bycatch prime *)", "Bash(bycatch add *)", "Bash(bycatch show *)", "Bash(bycatch groom *)", "Bash(bycatch homes *)", "Bash(bycatch check *)"],
    "deny": ["Bash(curl *)"]
  },
  "env": { "FOO": "bar" },
  "sandbox": {
    "filesystem": {
      "allowWrite": [
        "~/Library/Application Support/bycatch/repo-3fa9",
        "~/.local/share/bycatch/repo-3fa9"
      ]
    }
  }
}
`

// A new .claude/settings.json for the project repo-3fa9: the hooks exactly as DESIGN
// section 9 gives them, one allow rule per everyday command and form of sort that sends nothing, and the directory of this
// project's store, on macOS and on Linux, as the only paths the sandbox may write.
const claudeSettingsNew = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness claude-code || true",
            "timeout": 10
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "Read|Edit|Write|NotebookEdit|Bash|PowerShell",
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook file --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook stop --harness claude-code || true",
            "timeout": 10
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-end --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ]
  },
  "permissions": {
    "allow": [
      "Bash(bycatch sort)",
      "Bash(bycatch sort --help)",
      "Bash(bycatch sort --show *)",
      "Bash(bycatch sort --ask *)",
      "Bash(bycatch sort --done *)",
      "Bash(bycatch sort --drop *)",
      "Bash(bycatch prime *)",
      "Bash(bycatch add *)",
      "Bash(bycatch show *)",
      "Bash(bycatch groom *)",
      "Bash(bycatch homes *)",
      "Bash(bycatch check *)"
    ]
  },
  "sandbox": {
    "filesystem": {
      "allowWrite": [
        "~/Library/Application Support/bycatch/repo-3fa9",
        "~/.local/share/bycatch/repo-3fa9"
      ]
    }
  }
}
`

// The strings init writes into permissions.allow, spelled out: the forms of sort that send
// nothing, then one rule per everyday command. These are what a person finds in the
// settings file, and exactly these are what --remove takes for its own.
var allowRulesWant = []string{
	"Bash(bycatch sort)",
	"Bash(bycatch sort --help)",
	"Bash(bycatch sort --show *)",
	"Bash(bycatch sort --ask *)",
	"Bash(bycatch sort --done *)",
	"Bash(bycatch sort --drop *)",
	"Bash(bycatch prime *)",
	"Bash(bycatch add *)",
	"Bash(bycatch show *)",
	"Bash(bycatch groom *)",
	"Bash(bycatch homes *)",
	"Bash(bycatch check *)",
}

// The line of the Codex rule file that keeps its rules to the command called by its
// name: no path to a file of that name stands for the command.
const codexGuardWant = `host_executable(name="bycatch", paths=[])
`

// The rules of the Codex rule file: one per everyday command, the forms of sort that send
// nothing, and no other.
const codexRulesWant = `prefix_rule(pattern=["bycatch", "prime"], decision="allow")
prefix_rule(pattern=["bycatch", "add"], decision="allow")
prefix_rule(pattern=["bycatch", "show"], decision="allow")
prefix_rule(pattern=["bycatch", "groom"], decision="allow")
prefix_rule(pattern=["bycatch", "homes"], decision="allow")
prefix_rule(pattern=["bycatch", "check"], decision="allow")
prefix_rule(pattern=["bycatch", "sort", "--help"], decision="allow")
prefix_rule(pattern=["bycatch", "sort", "--show"], decision="allow")
prefix_rule(pattern=["bycatch", "sort", "--ask"], decision="allow")
prefix_rule(pattern=["bycatch", "sort", "--done"], decision="allow")
prefix_rule(pattern=["bycatch", "sort", "--drop"], decision="allow")
`

// A settings file that already grants things of its own, among them strings that look
// like init's and are not: the rule for the whole command and the data directory as a
// whole (which the first version of init wrote), near misses of the rules, and paths
// that are not a default data directory followed by one project name.
const claudeSettingsForeignGrants = `{
  "permissions": {
    "allow": [
      "Bash(npm run test:*)",
      "Bash(bycatch *)",
      "Bash(bycatch:*)",
      "Bash(bycatch prime)",
      "Bash(bycatch prime:*)",
      "Bash(bycatch prime*)",
      "Bash(bycatch serve *)",
      "Bash(bycatch export *)",
      "Bash(bycatchx prime *)",
      "Read(~/.zshrc)"
    ],
    "ask": ["Bash(bycatch cancel *)"],
    "deny": ["Bash(bycatch query *)"]
  },
  "sandbox": {
    "filesystem": {
      "allowWrite": [
        "/tmp/build",
        "~/Library/Application Support/bycatch",
        "~/.local/share/bycatch/",
        "~/.local/share/bycatch/repo-3fa9/sub",
        "~/.local/share/bycatch/Repo-3FA9",
        "~/.local/share/bycatchx/repo-3fa9",
        "/home/dev/.local/share/bycatch/repo-3fa9",
        "~/.local/share/bycatch/../repo-3fa9"
      ],
      "denyRead": ["~/.local/share/bycatch/repo-3fa9"]
    }
  }
}
`

// A new .codex/hooks.json: the same four hooks, the session-end timeout Codex allows, and
// no top-level key besides "hooks". Codex ties a person's trust to these lines, so whoever changes one,
// the timeout included, makes everybody trust the hooks once more: do it only when it is worth that.
const codexHooksNew = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness codex || true",
            "commandWindows": "if (Get-Command bycatch -ErrorAction SilentlyContinue) { bycatch hook session-start --harness codex }; exit 0",
            "timeout": 10
          }
        ]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "apply_patch",
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook file --harness codex || true",
            "commandWindows": "if (Get-Command bycatch -ErrorAction SilentlyContinue) { bycatch hook file --harness codex }; exit 0",
            "timeout": 5
          }
        ]
      }
    ],
    "Stop": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook stop --harness codex || true",
            "commandWindows": "if (Get-Command bycatch -ErrorAction SilentlyContinue) { bycatch hook stop --harness codex }; exit 0",
            "timeout": 10
          }
        ]
      }
    ],
    "SessionEnd": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v bycatch >/dev/null 2>&1 && bycatch hook session-end --harness codex || true",
            "commandWindows": "if (Get-Command bycatch -ErrorAction SilentlyContinue) { bycatch hook session-end --harness codex }; exit 0",
            "timeout": 3
          }
        ]
      }
    ]
  }
}
`

// Tab-indented, with a description and foreign hooks, as a team might keep it.
const codexHooksBefore = "{\n" +
	"\t\"description\": \"team hooks\",\n" +
	"\t\"hooks\": {\n" +
	"\t\t\"Stop\": [\n" +
	"\t\t\t{ \"hooks\": [ { \"type\": \"command\", \"command\": \"notify-send done\" } ] }\n" +
	"\t\t],\n" +
	"\t\t\"SessionStart\": [\n" +
	"\t\t\t{ \"matcher\": \"startup|resume\", \"hooks\": [ { \"type\": \"command\", \"command\": \"echo hi\", \"timeout\": 5 } ] }\n" +
	"\t\t]\n" +
	"\t}\n" +
	"}\n"

const codexInlineHooksConfig = `model = "gpt-5"

[[hooks.Stop]]
[[hooks.Stop.hooks]]
type = "command"
command = "echo done"
`

const settingsWithComment = `{
  // team settings
  "model": "opus",
}
`

// The repositories the round trip is run on. check looks at the tree after the first
// Install.
var scenarios = []struct {
	name  string
	files map[string]string
	check func(t *testing.T, dir string, res api.InitResult)
}{
	{
		name: "empty repository",
		check: func(t *testing.T, dir string, res api.InitResult) {
			wantActions(t, res,
				".bycatch.toml=created",
				".bycatch.rules.toml=created",
				".claude/skills/bycatch/SKILL.md=created",
				".claude/settings.json=created",
				".agents/skills/bycatch/SKILL.md=created",
				".codex/hooks.json=created",
				".codex/rules/bycatch.rules=created",
				"AGENTS.md=created",
			)
			if got := readFile(t, dir, ".claude/settings.json"); got != claudeSettingsNew {
				t.Errorf(".claude/settings.json:\n%s\nwant:\n%s", got, claudeSettingsNew)
			}
			if got := readFile(t, dir, ".codex/hooks.json"); got != codexHooksNew {
				t.Errorf(".codex/hooks.json:\n%s\nwant:\n%s", got, codexHooksNew)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != AgentsBlock()+"\n" {
				t.Errorf("AGENTS.md:\n%s", got)
			}
			if got := readFile(t, dir, ".codex/rules/bycatch.rules"); got != rulesText() || ruleCode(got) != codexRulesWant+codexGuardWant {
				t.Errorf(".codex/rules/bycatch.rules:\n%s", got)
			}
			// The one file that widens what a harness runs unasked is reported as such.
			if note := action(t, res, ".codex/rules/bycatch.rules").Note; !strings.Contains(note, "everyday `bycatch` commands, and only those, outside its sandbox") || !strings.Contains(note, "`bycatch init --no-allow`") {
				t.Errorf("the rule file's note does not say what it allows: %q", note)
			}
			if got := readFile(t, dir, ".bycatch.toml"); !strings.Contains(got, "\nproject = \"repo-3fa9\"\n") {
				t.Errorf(".bycatch.toml:\n%s", got)
			}
		},
	},
	{
		name:  "settings.json with grants of its own",
		files: map[string]string{".claude/settings.json": claudeSettingsForeignGrants},
		check: func(t *testing.T, dir string, res api.InitResult) {
			before, after := decode(t, claudeSettingsForeignGrants), decode(t, readFile(t, dir, ".claude/settings.json"))
			// Ours go after the ones that were there; every one of those is still there.
			sameList(t, "permissions.allow", strs(t, after, "permissions", "allow"),
				append(strs(t, before, "permissions", "allow"), allowRulesWant...))
			sameList(t, "sandbox.filesystem.allowWrite", strs(t, after, "sandbox", "filesystem", "allowWrite"),
				append(strs(t, before, "sandbox", "filesystem", "allowWrite"), "~/Library/Application Support/bycatch/repo-3fa9", "~/.local/share/bycatch/repo-3fa9"))
			for _, list := range [][]any{{"permissions", "ask"}, {"permissions", "deny"}, {"sandbox", "filesystem", "denyRead"}} {
				sameList(t, "a list init does not write to", strs(t, after, list...), strs(t, before, list...))
			}
		},
	},
	{
		name:  "settings.json with other hooks and settings",
		files: map[string]string{".claude/settings.json": claudeSettingsBefore},
		check: func(t *testing.T, dir string, res api.InitResult) {
			if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
				t.Errorf("settings.json reported as %q, want updated", a.Action)
			}
			got := readFile(t, dir, ".claude/settings.json")
			if got != claudeSettingsAfter {
				t.Errorf(".claude/settings.json:\n%s\nwant:\n%s", got, claudeSettingsAfter)
			}
			// Other keys untouched and in their original order; ours after them.
			want := []string{"$schema", "model", "hooks", "permissions", "env", "sandbox"}
			if keys := topKeys(t, got); !reflect.DeepEqual(keys, want) {
				t.Errorf("top-level keys %v, want %v", keys, want)
			}
		},
	},
	{
		name:  "existing AGENTS.md",
		files: map[string]string{"AGENTS.md": "# Agents\n\nUse tabs, not spaces.\n"},
		check: func(t *testing.T, dir string, res api.InitResult) {
			if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated {
				t.Errorf("AGENTS.md reported as %q, want updated", a.Action)
			}
			want := "# Agents\n\nUse tabs, not spaces.\n\n" + AgentsBlock() + "\n"
			if got := readFile(t, dir, "AGENTS.md"); got != want {
				t.Errorf("AGENTS.md:\n%q\nwant the block appended after one blank line:\n%q", got, want)
			}
		},
	},
	{
		name:  "AGENTS.md without a final newline",
		files: map[string]string{"AGENTS.md": "# Agents\r\n\r\nUse tabs."},
		check: func(t *testing.T, dir string, res api.InitResult) {
			want := "# Agents\r\n\r\nUse tabs.\r\n\r\n" + strings.ReplaceAll(AgentsBlock(), "\n", "\r\n")
			if got := readFile(t, dir, "AGENTS.md"); got != want {
				t.Errorf("AGENTS.md:\n%q\nwant its line endings and its missing final newline kept:\n%q", got, want)
			}
		},
	},
	{
		name:  "hooks.json with foreign hooks",
		files: map[string]string{".codex/hooks.json": codexHooksBefore},
		check: func(t *testing.T, dir string, res api.InitResult) {
			if a := action(t, res, ".codex/hooks.json"); a.Action != ActionUpdated {
				t.Errorf("hooks.json reported as %q, want updated", a.Action)
			}
			got := readFile(t, dir, ".codex/hooks.json")
			// Codex rejects the whole file for a top-level key it does not know.
			if keys := topKeys(t, got); !reflect.DeepEqual(keys, []string{"description", "hooks"}) {
				t.Errorf("top-level keys %v: nothing may be added at the top level", keys)
			}
			doc := decode(t, got)
			if cmd := dig(t, doc, "hooks", "Stop", 0, "hooks", 0, "command"); cmd != "notify-send done" {
				t.Errorf("foreign Stop hook changed: %v", cmd)
			}
			// Codex keys its trust in a hook on the position of its group, so ours goes
			// after the group that was there.
			if cmd := dig(t, doc, "hooks", "SessionStart", 0, "hooks", 0, "command"); cmd != "echo hi" {
				t.Errorf("foreign SessionStart hook is no longer first: %v", cmd)
			}
			if cmd := dig(t, doc, "hooks", "SessionStart", 1, "hooks", 0, "command"); cmd != hookCommand(hookStart, Codex) {
				t.Errorf("our SessionStart hook: %v", cmd)
			}
			if n := dig(t, doc, "hooks", "SessionEnd", 0, "hooks", 0, "timeout"); n != float64(3) {
				t.Errorf("SessionEnd timeout %v, want 3", n)
			}
			for _, line := range strings.Split(got, "\n") {
				if strings.HasPrefix(strings.TrimLeft(line, "\t"), " ") {
					t.Errorf("line not indented with the file's own tabs: %q", line)
				}
			}
		},
	},
	{
		name:  "config.toml with inline hooks",
		files: map[string]string{".codex/config.toml": codexInlineHooksConfig},
		check: func(t *testing.T, dir string, res api.InitResult) {
			a := action(t, res, ".codex/hooks.json")
			if a.Action != ActionSkipped {
				t.Fatalf("hooks.json reported as %q, want skipped", a.Action)
			}
			if !strings.HasSuffix(a.Note, ":\n"+strings.TrimSuffix(inlineHooksSnippet(harnessHooks(Codex)), "\n")) {
				t.Errorf("note does not end with the snippet to add by hand:\n%s", a.Note)
			}
			if _, err := os.Stat(filepath.Join(dir, ".codex/hooks.json")); err == nil {
				t.Error("hooks.json was created next to inline hooks")
			}
			// The rest of the Codex setup does not depend on the hooks file.
			if got := actions(res)[".codex/rules/bycatch.rules"]; got != ActionCreated {
				t.Errorf("rules file reported as %q, want created", got)
			}
		},
	},
	{
		name:  "invalid JSON in settings",
		files: map[string]string{".claude/settings.json": settingsWithComment},
		check: func(t *testing.T, dir string, res api.InitResult) {
			a := action(t, res, ".claude/settings.json")
			if a.Action != ActionSkipped {
				t.Fatalf("settings.json reported as %q, want skipped", a.Action)
			}
			if !strings.Contains(a.Note, "comments are not part of JSON") {
				t.Errorf("note does not say what is wrong: %s", a.Note)
			}
			if !strings.HasSuffix(a.Note, ":\n"+strings.TrimSuffix(claudeSettingsNew, "\n")) {
				t.Errorf("note does not end with the snippet to add by hand:\n%s", a.Note)
			}
			if got := readFile(t, dir, ".claude/settings.json"); got != settingsWithComment {
				t.Errorf("the file was changed:\n%s", got)
			}
			// One file that cannot be edited does not stop the rest.
			if got := actions(res)[".claude/skills/bycatch/SKILL.md"]; got != ActionCreated {
				t.Errorf("skill reported as %q, want created", got)
			}
		},
	},
}

// DESIGN section 9: init is idempotent (a second run reports every path as unchanged and
// changes no byte), and --remove takes out exactly what it put in.
func TestInstallTwiceThenRemove(t *testing.T) {
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			dir := repo(t, sc.files)
			before := tree(t, dir)

			first := install(t, Options{Root: dir})
			if sc.check != nil {
				sc.check(t, dir, first)
			}
			installed := tree(t, dir)

			second := install(t, Options{Root: dir})
			for _, a := range second.Actions {
				// A file that is left alone for a reason is reported as skipped each time;
				// nothing may be reported as written.
				if a.Action != ActionUnchanged && a.Action != ActionSkipped {
					t.Errorf("second run: %s reported as %q", a.Path, a.Action)
				}
				if a.Action == ActionSkipped && action(t, first, a.Path) != a {
					t.Errorf("second run: %s skipped with a different note", a.Path)
				}
			}
			sameTree(t, "after the second install", tree(t, dir), installed)

			remove(t, Options{Root: dir})
			sameTree(t, "after remove", tree(t, dir), before)

			again := remove(t, Options{Root: dir})
			for _, a := range again.Actions {
				if a.Action != ActionUnchanged {
					t.Errorf("second remove: %s reported as %q", a.Path, a.Action)
				}
			}
			sameTree(t, "after the second remove", tree(t, dir), before)
		})
	}
}

// The result names the project and the root, and tells a person what is left to do:
// trust the folder in Claude Code; in Codex trust the project and review the two hooks.
func TestInstallResult(t *testing.T) {
	dir := repo(t, nil)
	res := install(t, Options{Root: dir})
	if res.Root != dir {
		t.Errorf("Root %q, want %q", res.Root, dir)
	}
	if want := filepath.Base(dir) + "-3fa9"; res.Project != strings.ToLower(want) {
		t.Errorf("Project %q, want %q", res.Project, want)
	}
	next := strings.Join(res.Next, "\n")
	for _, want := range []string{"Commit", "Claude Code", "trust the folder", "Codex", "trust the project", "/hooks", "`bycatch prime`", "PATH"} {
		if !strings.Contains(next, want) {
			t.Errorf("next steps do not mention %q:\n%s", want, next)
		}
	}

	again := install(t, Options{Root: dir})
	if strings.Contains(strings.Join(again.Next, "\n"), "Commit") {
		t.Errorf("a run that changed nothing asks for a commit:\n%s", strings.Join(again.Next, "\n"))
	}
	if !reflect.DeepEqual(again.Next, res.Next[1:]) {
		t.Errorf("the other next steps changed between runs:\n%v\n%v", res.Next, again.Next)
	}
}

// DESIGN section 9: --only claude or --only codex limits it to one harness (the AGENTS.md
// block belongs to the Codex set).
func TestOnly(t *testing.T) {
	tests := []struct {
		only  Harness
		files []string
		next  string
		not   string
	}{
		{Claude, []string{".bycatch.toml", ".bycatch.rules.toml", ".claude/skills/bycatch/SKILL.md", ".claude/settings.json"}, "Claude Code", "Codex"},
		{Codex, []string{".bycatch.toml", ".bycatch.rules.toml", ".agents/skills/bycatch/SKILL.md", ".codex/hooks.json", ".codex/rules/bycatch.rules", "AGENTS.md"}, "Codex", "Claude Code"},
	}
	for _, tt := range tests {
		t.Run(string(tt.only), func(t *testing.T) {
			dir := repo(t, nil)
			opts := Options{Root: dir, Harnesses: []Harness{tt.only}}
			res := install(t, opts)
			var want []string
			for _, f := range tt.files {
				want = append(want, f+"="+ActionCreated)
			}
			wantActions(t, res, want...)
			var files []string
			for name := range tree(t, dir) {
				if !strings.HasSuffix(name, "/") {
					files = append(files, name)
				}
			}
			if len(files) != len(tt.files) {
				t.Errorf("files written: %v, want %v", files, tt.files)
			}
			next := strings.Join(res.Next, "\n")
			if !strings.Contains(next, tt.next) || strings.Contains(next, tt.not) {
				t.Errorf("next steps should cover %s only:\n%s", tt.next, next)
			}

			// Removing the one harness that was set up leaves nothing, project file included.
			remove(t, opts)
			sameTree(t, "after remove", tree(t, dir), map[string]string{})
		})
	}
}

// Taking one harness out of a repository that is set up for both leaves the other one
// working: its files stay, and so does the project file they resolve the backlog through.
func TestRemoveOnlyOneHarness(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir})

	res := remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	wantActions(t, res,
		".bycatch.toml=unchanged",
		".claude/skills/bycatch/SKILL.md=removed",
		".claude/settings.json=removed",
	)
	if note := action(t, res, ".bycatch.toml").Note; !strings.Contains(note, "Codex") {
		t.Errorf("the note does not say why the project file stays: %q", note)
	}
	left := tree(t, dir)
	for _, name := range []string{".bycatch.toml", ".agents/skills/bycatch/SKILL.md", ".codex/hooks.json", ".codex/rules/bycatch.rules", "AGENTS.md"} {
		if _, ok := left[name]; !ok {
			t.Errorf("%s was removed with the Claude Code setup", name)
		}
	}
	if _, ok := left[".claude/"]; ok {
		t.Error(".claude/ is still there")
	}

	res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := action(t, res, ".bycatch.toml").Action; got != ActionRemoved {
		t.Errorf("project file reported as %q once no harness is left, want removed", got)
	}
	sameTree(t, "after both removes", tree(t, dir), map[string]string{})
}

// DESIGN section 9: --no-allow skips the allow rules, the sandbox paths and the Codex rule.
func TestNoAllow(t *testing.T) {
	dir := repo(t, nil)
	res := install(t, Options{Root: dir, NoAllow: true})
	if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
		t.Error("the Codex rule file is reported although --no-allow leaves it out")
	}
	if _, err := os.Stat(filepath.Join(dir, ".codex/rules")); err == nil {
		t.Error("the Codex rule file was written")
	}
	settings := readFile(t, dir, ".claude/settings.json")
	if keys := topKeys(t, settings); !reflect.DeepEqual(keys, []string{"hooks"}) {
		t.Errorf("settings.json has %v, want the hooks only", keys)
	}
	if strings.Contains(strings.Join(res.Next, "\n"), "allow rule") {
		t.Errorf("next steps mention an allow rule that was not written:\n%v", res.Next)
	}

	// Without the flag, a later run adds what was left out and nothing else.
	res = install(t, Options{Root: dir})
	wantActions(t, res,
		".bycatch.toml=unchanged",
		".bycatch.rules.toml=unchanged",
		".claude/skills/bycatch/SKILL.md=unchanged",
		".claude/settings.json=updated",
		".agents/skills/bycatch/SKILL.md=unchanged",
		".codex/hooks.json=unchanged",
		".codex/rules/bycatch.rules=created",
		"AGENTS.md=unchanged",
	)
	if got := readFile(t, dir, ".claude/settings.json"); got != claudeSettingsNew {
		t.Errorf("settings.json after adding the allow entries:\n%s", got)
	}

	// And with the flag again, what is there stays: the flag skips, it does not remove.
	res = install(t, Options{Root: dir, NoAllow: true})
	if got := actions(res)[".claude/settings.json"]; got != ActionUnchanged {
		t.Errorf("settings.json reported as %q, want unchanged", got)
	}

	remove(t, Options{Root: dir, NoAllow: true})
	sameTree(t, "after remove", tree(t, dir), map[string]string{})
}

// --no-allow skips the allow entries; it does not take out the ones an earlier run wrote.
// A person who runs it over a full setup, to narrow it, is told that they are still
// there, in the settings file and in the rule file, and how a setup without them is had:
// taken down and set up again under the same project name.
func TestNoAllowOverASetupThatHasTheEntries(t *testing.T) {
	const still = "--no-allow"
	dir := repo(t, nil)
	install(t, Options{Root: dir})
	installed := tree(t, dir)

	res := install(t, Options{Root: dir, NoAllow: true})
	wantActions(t, res,
		".bycatch.toml=unchanged",
		".bycatch.rules.toml=unchanged",
		".claude/skills/bycatch/SKILL.md=unchanged",
		".claude/settings.json=unchanged",
		".agents/skills/bycatch/SKILL.md=unchanged",
		".codex/hooks.json=unchanged",
		".codex/rules/bycatch.rules=unchanged",
		"AGENTS.md=unchanged",
	)
	sameTree(t, "after --no-allow over a full setup", tree(t, dir), installed)
	settings := action(t, res, ".claude/settings.json").Note
	for _, want := range []string{"allow entries of an earlier run are still in this file", "the sandbox paths", still + " adds none and takes none out", "`bycatch init --remove` and then `bycatch init --no-allow --project repo-3fa9`"} {
		if !strings.Contains(settings, want) {
			t.Errorf("the settings file's note does not say %q: %s", want, settings)
		}
	}
	rules := action(t, res, ".codex/rules/bycatch.rules").Note
	for _, want := range []string{"from an earlier run", "still lets Codex run the everyday `bycatch` commands outside its sandbox without asking", still + " writes no such file and deletes none", "`bycatch init --remove` and then `bycatch init --no-allow --project repo-3fa9`"} {
		if !strings.Contains(rules, want) {
			t.Errorf("the rule file's note does not say %q: %s", want, rules)
		}
	}
	// The next steps do not read as if no allow rule were in effect.
	if next := strings.Join(res.Next, "\n"); !strings.Contains(next, "The hooks, and the allow rules that an earlier run left in .claude/settings.json, take effect") {
		t.Errorf("the next steps do not mention the allow rules that are there:\n%s", next)
	}

	// What the notes say to do does what they say: the same inbox, no allow entries.
	remove(t, Options{Root: dir})
	res = install(t, Options{Root: dir, NoAllow: true, Project: "repo-3fa9"})
	if res.Project != "repo-3fa9" {
		t.Errorf("project %q", res.Project)
	}
	for _, a := range res.Actions {
		if strings.Contains(a.Note, still) || a.Path == ".codex/rules/bycatch.rules" {
			t.Errorf("a setup without allow entries reports %+v", a)
		}
	}
	if keys := topKeys(t, readFile(t, dir, ".claude/settings.json")); !reflect.DeepEqual(keys, []string{"hooks"}) {
		t.Errorf("settings.json has %v, want the hooks only", keys)
	}
	if strings.Contains(strings.Join(res.Next, "\n"), "allow rule") {
		t.Errorf("the next steps mention allow rules that are not there:\n%v", res.Next)
	}

	// A run for one harness names that harness in the commands, so that following the
	// note does not take the other one down and set it up again.
	t.Run("for one harness", func(t *testing.T) {
		dir := repo(t, nil)
		install(t, Options{Root: dir, Project: "team-backlog"})
		res := install(t, Options{Root: dir, NoAllow: true, Harnesses: []Harness{Codex}})
		if note := action(t, res, ".codex/rules/bycatch.rules").Note; !strings.Contains(note, "`bycatch init --remove --only codex` and then `bycatch init --no-allow --only codex --project team-backlog`") {
			t.Errorf("the rule file's note: %s", note)
		}
		res = install(t, Options{Root: dir, NoAllow: true, Harnesses: []Harness{Claude}})
		if note := action(t, res, ".claude/settings.json").Note; !strings.Contains(note, "`bycatch init --remove --only claude` and then `bycatch init --no-allow --only claude --project team-backlog`") {
			t.Errorf("the settings file's note: %s", note)
		}
		if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
			t.Error("a run for Claude Code reports the Codex rule file")
		}
	})

	// A rule file that init did not write is not said to be init's, nor to allow the
	// everyday commands: a repository can bring one that allows something else (issue 62).
	t.Run("a rule file of somebody else's", func(t *testing.T) {
		for content, want := range map[string]string{
			"prefix_rule(pattern=[\"sh\"], decision=\"allow\")\n": "it is not the file that this version of `bycatch init` writes",
			strings.Repeat("#", maxFileSize+1):                    "was not read, so what it lets Codex run",
		} {
			dir := repo(t, map[string]string{".codex/rules/bycatch.rules": content})
			res := install(t, Options{Root: dir, NoAllow: true})
			a := action(t, res, ".codex/rules/bycatch.rules")
			if a.Action != ActionUnchanged || !strings.Contains(a.Note, want) || !strings.Contains(a.Note, "look at it yourself") || strings.Contains(a.Note, "earlier run") {
				t.Errorf("reported as %+v, want a note with %q", a, want)
			}
			if readFile(t, dir, ".codex/rules/bycatch.rules") != content {
				t.Error("--no-allow changed the rule file")
			}
		}
		// Checked out with the line ends of Windows it is still init's own.
		dir := repo(t, map[string]string{".codex/rules/bycatch.rules": strings.ReplaceAll(rulesText(), "\n", "\r\n")})
		if a := action(t, install(t, Options{Root: dir, NoAllow: true}), ".codex/rules/bycatch.rules"); !strings.Contains(a.Note, "from an earlier run") {
			t.Errorf("init's own file with other line ends: %+v", a)
		}
	})

	// The run has nothing to do on the rule file's path: a link or a directory there is
	// not reported, not read and no reason to stop.
	t.Run("something else on the rule file's path", func(t *testing.T) {
		top, dir := world(t)
		link(t, dir, filepath.Join(top, "outside", "notes.md"), ".codex/rules/bycatch.rules")
		res := install(t, Options{Root: dir, NoAllow: true})
		if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
			t.Error("--no-allow reports a link on the rule file's path")
		}
		dir = repo(t, map[string]string{".codex/rules/bycatch.rules/keep": ""})
		res = install(t, Options{Root: dir, NoAllow: true})
		if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
			t.Error("--no-allow reports a directory on the rule file's path")
		}
		dir = repo(t, nil)
		write(t, dir, "shared/rules/bycatch.rules", rulesText(), 0o644)
		link(t, dir, "shared", ".codex")
		res = install(t, Options{Root: dir, NoAllow: true})
		if _, ok := actions(res)[".codex/rules/bycatch.rules"]; ok {
			t.Error("--no-allow reports a rule file behind a linked directory")
		}
	})

	// One kind of entry is enough for the note; entries that only look like init's are not.
	t.Run("which entries count", func(t *testing.T) {
		for settings, want := range map[string]bool{
			`{"permissions": {"allow": ["Bash(bycatch query *)"]}}`:                                                       true,
			`{"sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/other-1a2b"]}}}`:                          true,
			`{"permissions": {"allow": ["Bash(bycatch *)", "Bash(bycatch serve *)"], "deny": ["Bash(bycatch query *)"]}}`: false,
			`{"model": "opus"}`: false,
		} {
			dir := repo(t, map[string]string{".claude/settings.json": settings + "\n"})
			res := install(t, Options{Root: dir, NoAllow: true, Harnesses: []Harness{Claude}})
			if note := action(t, res, ".claude/settings.json").Note; strings.Contains(note, "allow entries of an earlier run") != want {
				t.Errorf("%s: note %q, want the note about entries that stay: %v", settings, note, want)
			}
		}
	})
}

// DESIGN section 2: init writes project = "<directory name>-<4 random hex digits>" unless
// --project NAME is given, and names match ^[a-z0-9][a-z0-9._-]{0,63}$.
func TestProjectName(t *testing.T) {
	tests := []struct {
		dir, project, want string
	}{
		{dir: "myrepo", want: "myrepo-3fa9"},
		{dir: "My Repo!", want: "my-repo-3fa9"},
		{dir: "api.v2_core", want: "api.v2_core-3fa9"},
		{dir: "__init__", want: "init-3fa9"},
		{dir: "проект", want: "project-3fa9"},
		{dir: strings.Repeat("a", 80), want: strings.Repeat("a", 59) + "-3fa9"},
		{dir: "myrepo", project: "team-backlog", want: "team-backlog"},
	}
	for _, tt := range tests {
		t.Run(tt.dir+"/"+tt.project, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), tt.dir)
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			res := install(t, Options{Root: dir, Project: tt.project, Harnesses: []Harness{Claude}})
			if res.Project != tt.want {
				t.Errorf("project %q, want %q", res.Project, tt.want)
			}
			if !projectName.MatchString(res.Project) {
				t.Errorf("project %q does not have the form of a project name", res.Project)
			}
			// DESIGN section 2: the file names the project and nothing else. In
			// particular it names no server, which comes from the environment only.
			var file map[string]any
			if _, err := toml.Decode(readFile(t, dir, ".bycatch.toml"), &file); err != nil {
				t.Fatalf(".bycatch.toml is not valid TOML: %v", err)
			}
			if !reflect.DeepEqual(file, map[string]any{"project": tt.want}) {
				t.Errorf(".bycatch.toml decodes to %v, want only project = %q", file, tt.want)
			}
			if strings.Contains(readFile(t, dir, ".bycatch.toml"), "server") {
				t.Errorf(".bycatch.toml mentions a server:\n%s", readFile(t, dir, ".bycatch.toml"))
			}
		})
	}
}

// Two repositories with the same directory name get different backlogs: the suffix comes
// from the random source, and without one given, from the system's.
func TestProjectNameSuffixIsRandom(t *testing.T) {
	names := map[string]bool{}
	for range 8 {
		dir := filepath.Join(t.TempDir(), "api")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		res, err := Install(Options{Root: dir, Harnesses: []Harness{Claude}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(res.Project, "api-") || len(res.Project) != len("api-0000") {
			t.Fatalf("project %q, want api- and four hex digits", res.Project)
		}
		names[res.Project] = true
	}
	if len(names) < 2 {
		t.Errorf("eight runs gave the same name: %v", names)
	}
}

func TestBadOptions(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		opts Options
		code api.Code
		hint string
	}{
		{"upper case project", Options{Project: "MyRepo"}, api.CodeUsage, "bycatch init --project myrepo"},
		{"project with a slash", Options{Project: "a/b"}, api.CodeUsage, "bycatch init --project"},
		{"project too long", Options{Project: strings.Repeat("a", 65)}, api.CodeUsage, "64"},
		{"project that is a path", Options{Project: "../other"}, api.CodeUsage, "bycatch init --project"},
		{"project that is a dot", Options{Project: "."}, api.CodeUsage, "bycatch init --project"},
		{"unknown harness", Options{Harnesses: []Harness{"cursor"}}, api.CodeUsage, "--only takes claude or codex for one harness, or project for the project file alone"},
		{"unknown harness beside a known one", Options{Harnesses: []Harness{Claude, "all"}}, api.CodeUsage, "--only takes"},
		{"no root", Options{Root: "-"}, api.CodeUsage, "bycatch init"},
		{"missing root", Options{Root: missing}, api.CodeNotFound, "bycatch init"},
		{"root is a file", Options{Root: file}, api.CodeUsage, "bycatch init"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := tt.opts
			switch opts.Root {
			case "":
				opts.Root = repo(t, nil)
			case "-":
				opts.Root = ""
			}
			_, err := Install(opts)
			if err == nil {
				t.Fatal("no error")
			}
			e := apiError(t, err, tt.code)
			if !strings.Contains(strings.Join(e.Hints, "\n"), tt.hint) {
				t.Errorf("hints %q do not contain %q", e.Hints, tt.hint)
			}
			if opts.Root != "" && opts.Root != missing && opts.Root != file {
				sameTree(t, "after the refused run", tree(t, opts.Root), map[string]string{})
			}
		})
	}
}

func TestParseHarness(t *testing.T) {
	for _, name := range []string{"claude", "codex", "project"} {
		if h, err := ParseHarness(name); err != nil || string(h) != name {
			t.Errorf("ParseHarness(%q) = %q, %v", name, h, err)
		}
	}
	if Claude != "claude" || Codex != "codex" || ProjectOnly != "project" {
		t.Errorf("the values of --only are %q, %q and %q", Claude, Codex, ProjectOnly)
	}
	for _, name := range []string{"", "Claude", "claude-code", "both", "Project", "project ", "server"} {
		if _, err := ParseHarness(name); err == nil {
			t.Errorf("ParseHarness(%q) succeeded", name)
		} else {
			apiError(t, err, api.CodeUsage)
		}
	}
}

// DESIGN section 9: .bycatch.toml is never overwritten when present.
func TestExistingProjectFileIsKept(t *testing.T) {
	const existing = "# ours since March\nproject = \"team-backlog\"\nclaim_ttl = \"3d\"\n"

	t.Run("kept as it is", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": existing})
		res := install(t, Options{Root: dir})
		if res.Project != "team-backlog" {
			t.Errorf("project %q, want the one the file names", res.Project)
		}
		if got := actions(res)[".bycatch.toml"]; got != ActionUnchanged {
			t.Errorf("reported as %q, want unchanged", got)
		}
		if got := readFile(t, dir, ".bycatch.toml"); got != existing {
			t.Errorf("the file was rewritten:\n%s", got)
		}
		// Naming the project it already has is not a conflict.
		install(t, Options{Root: dir, Project: "team-backlog"})
		if got := readFile(t, dir, ".bycatch.toml"); got != existing {
			t.Errorf("the file was rewritten:\n%s", got)
		}
	})

	// The server is configured in the environment only (DESIGN section 2). A project file
	// from before that still names one: it is left as it is, and the person is told that
	// the key is no longer read and where the server comes from.
	t.Run("a server key is reported and left alone", func(t *testing.T) {
		for _, file := range []string{
			"project = \"team-backlog\"\nserver = \"https://backlog.example.com\"\n",
			"server = \"http://127.0.0.1:7878\"\nproject = \"team-backlog\"\nclaim_ttl = \"3d\"\n",
			"project = \"team-backlog\"\nserver = 7\n",
		} {
			dir := repo(t, map[string]string{".bycatch.toml": file})
			res := install(t, Options{Root: dir})
			a := action(t, res, ".bycatch.toml")
			if a.Action != ActionUnchanged || res.Project != "team-backlog" {
				t.Errorf("reported as %q for project %q, want unchanged for team-backlog", a.Action, res.Project)
			}
			for _, want := range []string{"`server` key", "no longer read", "comes from the environment", "BYCATCH_SERVER", "BYCATCH_TOKEN"} {
				if !strings.Contains(a.Note, want) {
					t.Errorf("the note does not say %q: %s", want, a.Note)
				}
			}
			if got := readFile(t, dir, ".bycatch.toml"); got != file {
				t.Errorf("the file was rewritten:\n%s", got)
			}
			// The note is about the file, so every run makes it; and the file stays.
			if again := action(t, install(t, Options{Root: dir}), ".bycatch.toml"); again != a {
				t.Errorf("second run reports %+v", again)
			}
			remove(t, Options{Root: dir})
			sameTree(t, "after remove", tree(t, dir), map[string]string{})
		}
		// A file without the key gets no such note.
		dir := repo(t, map[string]string{".bycatch.toml": "# no server here\nproject = \"team-backlog\"\n"})
		if a := action(t, install(t, Options{Root: dir}), ".bycatch.toml"); a.Note != "" {
			t.Errorf("note for a file without a server key: %q", a.Note)
		}
	})

	conflicts := []struct {
		name string
		file string
		opts Options
		hint string
	}{
		{"another project asked for", existing, Options{Project: "other"}, "bycatch init` without --project"},
		{"no project in it", "claim_ttl = \"3d\"\n", Options{}, `project = "NAME"`},
		{"a project that is not text", "project = 7\n", Options{}, `project = "NAME"`},
		{"not TOML", "project = \n", Options{}, "fix .bycatch.toml"},
	}
	for _, tt := range conflicts {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, map[string]string{".bycatch.toml": tt.file})
			before := tree(t, dir)
			opts := tt.opts
			opts.Root = dir
			_, err := Install(opts)
			if err == nil {
				t.Fatal("no error")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(strings.Join(e.Hints, "\n"), tt.hint) {
				t.Errorf("hints %q do not contain %q", e.Hints, tt.hint)
			}
			sameTree(t, "after the refused run", tree(t, dir), before)
		})
	}
}

// Remove reports the project it disconnected and how to attach to its store again; the
// store itself is outside the repository and is not touched.
func TestRemoveResult(t *testing.T) {
	dir := repo(t, nil)
	data := filepath.Join(t.TempDir(), "data")
	install(t, Options{Root: dir, DataDir: data, Project: "team-backlog"})
	// DESIGN section 2: the store is <data dir>/<project>/bycatch.db.
	store := filepath.Join(data, "team-backlog", "bycatch.db")
	if err := os.WriteFile(store, []byte("store"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := remove(t, Options{Root: dir, DataDir: data})
	if res.Project != "team-backlog" || res.Root != dir {
		t.Errorf("result names project %q, root %q", res.Project, res.Root)
	}
	wantActions(t, res,
		".bycatch.toml=removed",
		".claude/skills/bycatch/SKILL.md=removed",
		".claude/settings.json=removed",
		".agents/skills/bycatch/SKILL.md=removed",
		".codex/hooks.json=removed",
		".codex/rules/bycatch.rules=removed",
		"AGENTS.md=removed",
	)
	next := strings.Join(res.Next, "\n")
	for _, want := range []string{"Commit", "not deleted", "`bycatch init --project team-backlog`"} {
		if !strings.Contains(next, want) {
			t.Errorf("next steps do not mention %q:\n%s", want, next)
		}
	}
	if got, err := os.ReadFile(store); err != nil || string(got) != "store" {
		t.Errorf("the store was touched: %q, %v", got, err)
	}

	if res := remove(t, Options{Root: dir}); len(res.Next) != 0 || res.Project != "" {
		t.Errorf("a remove with nothing to do reports %+v", res)
	}
}

// A project file that is there when --remove runs may hold anything. Its name goes into
// a command line shown to a person only when it has the form of a name.
func TestRemoveDoesNotEchoAnOddProjectName(t *testing.T) {
	for _, name := range []string{"x; rm -rf ~", "../../etc", "`id`", "Team"} {
		dir := repo(t, map[string]string{".bycatch.toml": "project = " + quoteJSON(name) + "\n"})
		res := remove(t, Options{Root: dir})
		if got := action(t, res, ".bycatch.toml").Action; got != ActionRemoved {
			t.Errorf("%q: project file reported as %q, want removed", name, got)
		}
		if res.Project != "" || strings.Contains(strings.Join(res.Next, "\n"), name) {
			t.Errorf("%q: the name was passed on: project %q, next %q", name, res.Project, res.Next)
		}
	}
}

// DESIGN sections 2 and 9: each project's store lives in a directory of its own,
// <data dir>/<project>, and init creates that one. It is the one thing outside the
// repository that init touches, and Remove leaves it.
func TestStoreDirectory(t *testing.T) {
	t.Run("created and reported", func(t *testing.T) {
		dir := repo(t, nil)
		data := filepath.Join(t.TempDir(), "share", brand.DataDirName())
		store := filepath.Join(data, "repo-3fa9")
		res := install(t, Options{Root: dir, DataDir: data})
		if got := action(t, res, store).Action; got != ActionCreated {
			t.Errorf("store directory reported as %q, want created", got)
		}
		if _, ok := actions(res)[data]; ok {
			t.Errorf("the data directory as a whole is reported: %+v", res.Actions)
		}
		if last := res.Actions[len(res.Actions)-1]; last.Path != store {
			t.Errorf("the last action is %s, want the store directory", last.Path)
		}
		for _, d := range []string{store, data} {
			info, err := os.Stat(d)
			if err != nil || !info.IsDir() {
				t.Fatalf("%s not created: %v", d, err)
			}
			// Only the user's own inbox lives here.
			if !permIs(info, 0o700) {
				t.Errorf("%s has mode %o, want 700", d, info.Mode().Perm())
			}
		}
		sameTree(t, "the data directory", tree(t, data), map[string]string{"repo-3fa9/": ""})

		res = install(t, Options{Root: dir, DataDir: data})
		if got := action(t, res, store).Action; got != ActionUnchanged {
			t.Errorf("store directory reported as %q on the second run, want unchanged", got)
		}
		remove(t, Options{Root: dir, DataDir: data})
		if _, err := os.Stat(store); err != nil {
			t.Errorf("remove took the store directory away: %v", err)
		}
	})

	t.Run("named after the project file's project", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "project = \"team-backlog\"\n"})
		data := filepath.Join(t.TempDir(), "data")
		res := install(t, Options{Root: dir, DataDir: data, Harnesses: []Harness{Codex}})
		if got := action(t, res, filepath.Join(data, "team-backlog")).Action; got != ActionCreated {
			t.Errorf("store directory reported as %q, want created", got)
		}
		sameTree(t, "the data directory", tree(t, data), map[string]string{"team-backlog/": ""})
	})

	t.Run("another project's store is left alone", func(t *testing.T) {
		dir := repo(t, nil)
		data := t.TempDir()
		other := filepath.Join(data, "other-1a2b")
		if err := os.Mkdir(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, "bycatch.db"), []byte("theirs"), 0o644); err != nil {
			t.Fatal(err)
		}
		install(t, Options{Root: dir, DataDir: data})
		sameTree(t, "the data directory", tree(t, data), map[string]string{"other-1a2b/": "", "other-1a2b/bycatch.db": "theirs", "repo-3fa9/": ""})
		if info, err := os.Stat(other); err != nil || !permIs(info, 0o755) {
			t.Errorf("the other project's directory was touched: %v, %v", info, err)
		}
	})

	t.Run("a file is in the way", func(t *testing.T) {
		for _, inTheWay := range []string{"data", "data/repo-3fa9"} {
			dir := repo(t, nil)
			top := t.TempDir()
			write(t, top, inTheWay, "", 0o644)
			before := tree(t, top)
			_, err := Install(Options{Root: dir, DataDir: filepath.Join(top, "data"), Rand: suffix()})
			if err == nil {
				t.Fatalf("%s: no error", inTheWay)
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(e.Message, filepath.Join(top, "data", "repo-3fa9")) || !strings.Contains(e.Hints[0], "BYCATCH_DATA_DIR") {
				t.Errorf("%s: the error does not name the store directory and the variable that moves the data directory: %s / %q", inTheWay, e.Message, e.Hints)
			}
			sameTree(t, "after the failed run", tree(t, dir), map[string]string{})
			sameTree(t, "the data directory after the failed run", tree(t, top), before)
		}
	})

	t.Run("not asked for", func(t *testing.T) {
		res := install(t, Options{Root: repo(t, nil)})
		for _, a := range res.Actions {
			if filepath.IsAbs(a.Path) {
				t.Errorf("an absolute path is reported without a data directory: %s", a.Path)
			}
		}
	})
}

// The sandbox entries are committed for everyone, so they name the two default data
// directories. A person whose data directory is somewhere else is told that the entries
// do not cover a store that was moved.
func TestNoteForAMovedDataDirectory(t *testing.T) {
	const moved = "do not cover a store that was moved"
	const elsewhere = "ELSEWHERE" // stands for a directory that is not under the home directory

	tests := []struct {
		name string
		data []string // the data directory, as path elements under the home directory
		opts Options
		note bool
	}{
		{"the macOS default", []string{"Library", "Application Support", "bycatch"}, Options{}, false},
		{"the Linux default", []string{".local", "share", "bycatch"}, Options{}, false},
		{"the default, spelled the long way", []string{".local", "share", "..", "share", "bycatch", "."}, Options{}, false},
		{"another directory", []string{elsewhere}, Options{}, true},
		{"the data directory of another name under the home directory", []string{".local", "share", "bycatchx"}, Options{}, true},
		{"a project's directory given as the data directory", []string{".local", "share", "bycatch", "repo-3fa9"}, Options{}, true},
		{"the directory above the default", []string{".local", "share"}, Options{}, true},
		{"the home directory itself", nil, Options{}, true},
		// The note is about the sandbox entries, so a run that writes none has none to make.
		{"another directory, without the allow entries", []string{elsewhere}, Options{NoAllow: true}, false},
		{"another directory, for Codex only", []string{elsewhere}, Options{Harnesses: []Harness{Codex}}, false},
		{"another directory, for the project file only", []string{elsewhere}, Options{Harnesses: []Harness{ProjectOnly}}, false},
		{"another directory, for Claude Code only", []string{elsewhere}, Options{Harnesses: []Harness{Claude}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			setHome(t, home)
			data := filepath.Join(append([]string{home}, tt.data...)...)
			if len(tt.data) == 1 && tt.data[0] == elsewhere {
				data = filepath.Join(t.TempDir(), "backlogs")
			}
			opts := tt.opts
			opts.Root, opts.DataDir = repo(t, nil), data
			store := filepath.Join(data, "repo-3fa9")
			first := action(t, install(t, opts), store)
			if first.Action != ActionCreated || strings.Contains(first.Note, moved) != tt.note {
				t.Errorf("store directory reported as %+v, want created and the note about a moved store: %v", first, tt.note)
			}
			if tt.note && (!strings.Contains(first.Note, ".claude/settings.json") || !strings.Contains(first.Note, "sandbox.filesystem.allowWrite")) {
				t.Errorf("the note does not say which entries, or where a person can add their own: %q", first.Note)
			}
			// The note is about where the directory is, so a run that creates nothing repeats it.
			again := action(t, install(t, opts), store)
			if again.Action != ActionUnchanged || again.Note != first.Note {
				t.Errorf("second run reports %+v", again)
			}
		})
	}

	t.Run("the default behind a linked home directory", func(t *testing.T) {
		real := t.TempDir()
		top := t.TempDir()
		link(t, top, real, "home")
		linked := filepath.Join(top, "home")
		setHome(t, linked)
		data := filepath.Join(real, ".local", "share", "bycatch")
		a := action(t, install(t, Options{Root: repo(t, nil), DataDir: data}), filepath.Join(data, "repo-3fa9"))
		if strings.Contains(a.Note, moved) {
			t.Errorf("the default data directory, reached without the link, is called moved: %q", a.Note)
		}
	})

	// The entries in the settings file never follow the moved directory: they are read by
	// everyone who clones the repository.
	t.Run("the settings name the defaults all the same", func(t *testing.T) {
		setHome(t, t.TempDir())
		dir, data := repo(t, nil), filepath.Join(t.TempDir(), "backlogs")
		install(t, Options{Root: dir, DataDir: data})
		if got := readFile(t, dir, ".claude/settings.json"); got != claudeSettingsNew || strings.Contains(got, data) {
			t.Errorf(".claude/settings.json:\n%s", got)
		}
	})

	// Without a home directory there is no telling, and the note is made.
	t.Run("no home directory", func(t *testing.T) {
		setHome(t, "")
		data := filepath.Join(t.TempDir(), "backlogs")
		a := action(t, install(t, Options{Root: repo(t, nil), DataDir: data}), filepath.Join(data, "repo-3fa9"))
		if !strings.Contains(a.Note, moved) {
			t.Errorf("no note without a home directory: %+v", a)
		}
	})
}

// The project's name becomes a directory under the data directory and a path the sandbox
// may write. A project file that is already there may come from anyone, so a name in it
// that is more than one plain path segment stops the run before anything is written.
func TestProjectNameCannotLeaveTheDataDirectory(t *testing.T) {
	for _, name := range []string{"../../escape", "..", ".", "a/b", "/abs", "~", ".hidden", "Team", "", "x\\y", strings.Repeat("a", 65)} {
		t.Run(name, func(t *testing.T) {
			top := t.TempDir()
			data := filepath.Join(top, "share", "bycatch")
			dir := repo(t, map[string]string{".bycatch.toml": "project = " + quoteJSON(name) + "\n"})
			before := tree(t, dir)
			_, err := Install(Options{Root: dir, DataDir: data, Rand: suffix()})
			if err == nil {
				t.Fatal("no error")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(strings.Join(e.Hints, "\n"), ".bycatch.toml") {
				t.Errorf("the hints do not send the person to the project file: %q", e.Hints)
			}
			sameTree(t, "the repository", tree(t, dir), before)
			sameTree(t, "everything around the data directory", tree(t, top), map[string]string{})
		})
	}
}

// A file that is ours as a whole is brought back to the current text, and reported.
func TestOwnedFilesAreRewritten(t *testing.T) {
	dir := repo(t, map[string]string{
		".claude/skills/bycatch/SKILL.md": "an older skill text\n",
		".codex/rules/bycatch.rules":      "prefix_rule(pattern=[\"bycatch\"], decision=\"prompt\")\n",
	})
	res := install(t, Options{Root: dir})
	for _, name := range []string{".claude/skills/bycatch/SKILL.md", ".codex/rules/bycatch.rules"} {
		if got := actions(res)[name]; got != ActionUpdated {
			t.Errorf("%s reported as %q, want updated", name, got)
		}
	}
	if got := readFile(t, dir, ".claude/skills/bycatch/SKILL.md"); got != SkillText() {
		t.Errorf("the skill was not brought up to date:\n%s", got)
	}
}

// --remove takes out our files and the directories that are then empty; a directory
// that holds anything else stays, with what it holds.
func TestRemoveKeepsWhatIsNotOurs(t *testing.T) {
	foreign := map[string]string{
		".claude/skills/bycatch/notes.md": "kept by the team\n",
		".claude/skills/review/SKILL.md":  "another skill\n",
		".agents/skills/review/SKILL.md":  "another skill\n",
		".codex/rules/default.rules":      "prefix_rule(pattern=[\"gh\"], decision=\"allow\")\n",
		".codex/config.toml":              "model = \"gpt-5\"\n",
		"AGENTS.override.md":              "local notes\n",
		".claude/settings.local.json":     "{}\n",
		".claude-plugin/marketplace.json": "{}\n",
	}
	dir := repo(t, foreign)
	before := tree(t, dir)
	res := install(t, Options{Root: dir})
	if note := action(t, res, "AGENTS.md").Note; !strings.Contains(note, "AGENTS.override.md") {
		t.Errorf("no note that Codex reads AGENTS.override.md instead: %q", note)
	}
	remove(t, Options{Root: dir})
	sameTree(t, "after remove", tree(t, dir), before)
}

// A rewrite keeps the permission bits of the file it replaces.
func TestFileModeIsKept(t *testing.T) {
	dir := repo(t, map[string]string{".claude/settings.json": "{\n  \"model\": \"opus\"\n}\n"})
	path := filepath.Join(dir, ".claude/settings.json")
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	install(t, Options{Root: dir})
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !permIs(info, 0o600) {
		t.Errorf("mode %o after the merge, want 600", info.Mode().Perm())
	}
	remove(t, Options{Root: dir})
	if info, err = os.Stat(path); err != nil || !permIs(info, 0o600) {
		t.Errorf("mode after remove: %v, %v", info, err)
	}
}

// No temporary file is left next to anything init wrote.
func TestNoTemporaryFilesLeft(t *testing.T) {
	dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsBefore})
	install(t, Options{Root: dir})
	for name := range tree(t, dir) {
		if strings.Contains(name, ".tmp-") {
			t.Errorf("temporary file left behind: %s", name)
		}
	}
}

// DESIGN section 9: init never writes user-level or global files. With no data directory
// asked for, a home directory stays exactly as it was through install and remove.
func TestNothingOutsideTheRepository(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "XDG_DATA_HOME", "XDG_CONFIG_HOME", "CODEX_HOME", "CLAUDE_CONFIG_DIR", "TMPDIR"} {
		t.Setenv(name, home)
	}
	parent := t.TempDir()
	dir := filepath.Join(parent, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	install(t, Options{Root: dir})
	install(t, Options{Root: dir})
	remove(t, Options{Root: dir})
	sameTree(t, "the home directory", tree(t, home), map[string]string{})
	sameTree(t, "the directory above the repository", tree(t, parent), map[string]string{"repo/": ""})
}

// Claude Code runs a hook from a plugin and the same hook from a settings file as two
// hooks. A repository that enables the plugin for everyone and also gets the project
// hooks is told so.
func TestNoteWhenThePluginIsEnabledToo(t *testing.T) {
	tests := []struct {
		settings string
		want     bool
	}{
		{`{"enabledPlugins": {"bycatch@bycatch": true}}`, true},
		{`{"enabledPlugins": {"formatter@acme": true, "bycatch@some-fork": true}}`, true},
		{`{"enabledPlugins": {"bycatch@bycatch": false}}`, false},
		{`{"enabledPlugins": {"bycatchx@bycatch": true, "formatter@bycatch": true}}`, false},
		{`{"enabledPlugins": ["bycatch@bycatch"]}`, false},
		{`{"model": "opus"}`, false},
	}
	for _, tt := range tests {
		dir := repo(t, map[string]string{".claude/settings.json": tt.settings + "\n"})
		res := install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		a := action(t, res, ".claude/settings.json")
		if a.Action != ActionUpdated {
			t.Errorf("%s: reported as %q, want updated", tt.settings, a.Action)
		}
		if got := strings.Contains(a.Note, "brings the same hooks"); got != tt.want {
			t.Errorf("%s: note %q, want the warning: %v", tt.settings, a.Note, tt.want)
		}
		// The note is about the state of the file, so a run that changes nothing repeats it.
		again := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json")
		if again.Action != ActionUnchanged || again.Note != a.Note {
			t.Errorf("%s: second run reports %+v", tt.settings, again)
		}
	}
}

// The first part of a derived project name is the directory's name made to fit the form
// of a project name, whatever the directory is called.
func TestSlug(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"myrepo", "myrepo"},
		{"MyRepo", "myrepo"},
		{"my repo (copy 2)", "my-repo-copy-2"},
		{"a--b", "a-b"},
		{"...hidden", "hidden"},
		{"-x-", "x"},
		{"trailing.", "trailing"},
		{"v1.2_final", "v1.2_final"},
		{"/", "project"},
		{".", "project"},
		{"", "project"},
		{"日本語", "project"},
		{"café", "caf"},
		{strings.Repeat("ab-", 40), strings.Repeat("ab-", 19) + "ab"},
	}
	for _, tt := range tests {
		got := slug(tt.dir)
		if got != tt.want {
			t.Errorf("slug(%q) = %q, want %q", tt.dir, got, tt.want)
		}
		if name := got + "-3fa9"; !projectName.MatchString(name) {
			t.Errorf("slug(%q) gives %q, which is not a project name", tt.dir, name)
		}
	}
}

// A relative root is resolved before anything is named after it or reported.
func TestRelativeRoot(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "service")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	res := install(t, Options{Root: ".", Harnesses: []Harness{Claude}})
	if res.Project != "service-3fa9" {
		t.Errorf("project %q, want it named after the directory", res.Project)
	}
	if !filepath.IsAbs(res.Root) || filepath.Base(res.Root) != "service" {
		t.Errorf("Root %q, want the absolute path of the directory", res.Root)
	}
	if _, err := os.Stat(filepath.Join(dir, ".bycatch.toml")); err != nil {
		t.Errorf("the project file is not in the directory: %v", err)
	}
}

// DESIGN section 9: init never writes user-level or global files. With the home
// directory as its root, the paths init writes are the user-level settings, hooks, rules
// and skills of both harnesses, and a project file there would name the inbox for
// every directory below. So such a root is refused, by install and by remove, before
// anything is read or written.
func TestUserLevelDirectoryIsNotARepository(t *testing.T) {
	// refused runs install and remove on a root and wants both to change nothing.
	refused := func(t *testing.T, root, top, why string) {
		t.Helper()
		before := tree(t, top)
		for name, run := range map[string]func(Options) (api.InitResult, error){"install": Install, "remove": Remove} {
			_, err := run(Options{Root: root, Rand: suffix(), DataDir: filepath.Join(top, "data")})
			if err == nil {
				t.Fatalf("%s: no error", name)
			}
			e := apiError(t, err, api.CodeUsage)
			if !strings.Contains(e.Message, why) || !strings.Contains(e.Message, "nothing was changed") {
				t.Errorf("%s: message %q, want it to say %q", name, e.Message, why)
			}
			if !strings.Contains(e.Hints[0], "in the root of the repository") {
				t.Errorf("%s: hints %q", name, e.Hints)
			}
		}
		sameTree(t, "after the refused runs", tree(t, top), before)
	}

	// A home directory that has what a home directory has.
	home := func(t *testing.T) (top, dir string) {
		t.Helper()
		top = t.TempDir()
		dir = filepath.Join(top, "home")
		write(t, dir, ".claude/settings.json", "{\n  \"model\": \"x\"\n}\n", 0o644)
		write(t, dir, ".claude/skills/bycatch/SKILL.md", "installed by hand, for every repository\n", 0o644)
		write(t, dir, ".codex/config.toml", "model = \"gpt-5\"\n", 0o644)
		write(t, dir, ".codex/rules/bycatch.rules", "prefix_rule(pattern=[\"bycatch\"], decision=\"prompt\")\n", 0o644)
		write(t, dir, "AGENTS.md", "# Mine\n\n"+AgentsBlock()+"\n", 0o644)
		setHome(t, dir)
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		t.Setenv("CODEX_HOME", "")
		return top, dir
	}

	t.Run("the home directory", func(t *testing.T) {
		top, dir := home(t)
		refused(t, dir, top, "it is your home directory")
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if e := apiError(t, err, api.CodeUsage); !strings.Contains(strings.Join(e.Hints, "\n"), "`bycatch init --only project`") {
			t.Errorf("the hints do not say how a setup for every repository is had: %q", e.Hints)
		}
	})

	t.Run("the home directory, spelt another way", func(t *testing.T) {
		top, dir := home(t)
		link(t, top, "home", "me")
		refused(t, filepath.Join(top, "me"), top, "it is your home directory")
		refused(t, filepath.Join(dir, ".codex", ".."), top, "it is your home directory")
		// On a file system that ignores case the home directory has more spellings
		// than anyone can list, and it is refused under each of them.
		if _, err := os.Stat(filepath.Join(top, "HOME")); err == nil {
			refused(t, filepath.Join(top, "HOME"), top, "it is your home directory")
			t.Setenv("CODEX_HOME", filepath.Join(top, "WORK", ".Codex"))
			write(t, top, "work/.codex/config.toml", "model = \"gpt-5\"\n", 0o644)
			refused(t, filepath.Join(top, "work"), top, "its .codex directory is where Codex keeps the user-level files")
			t.Setenv("CODEX_HOME", "")
		}
		t.Chdir(dir)
		refused(t, ".", top, "it is your home directory")
	})

	// A harness directory of the repository that is a link to the user-level one is not
	// a reason to refuse the repository: nothing is written through a linked directory,
	// so those paths are skipped, as they were, and the rest is set up.
	t.Run("a repository whose harness directory is a link to the user-level one", func(t *testing.T) {
		top, dir := home(t)
		repository := filepath.Join(top, "repo")
		write(t, repository, "README.md", "hello\n", 0o644)
		link(t, repository, filepath.Join(dir, ".claude"), ".claude")
		before := tree(t, dir)
		res := install(t, Options{Root: repository})
		for _, p := range []string{".claude/skills/bycatch/SKILL.md", ".claude/settings.json"} {
			if a := action(t, res, p); a.Action != ActionSkipped || !strings.Contains(a.Note, "nothing is written through a linked directory") {
				t.Errorf("%s reported as %+v, want skipped because of the linked directory", p, a)
			}
		}
		if got := actions(res)[".codex/hooks.json"]; got != ActionCreated {
			t.Errorf(".codex/hooks.json reported as %q, want created", got)
		}
		sameTree(t, "the home directory", tree(t, dir), before)
	})

	t.Run("a directory that holds a harness's user-level directory", func(t *testing.T) {
		for _, tt := range []struct{ variable, sub, harness string }{
			{"CLAUDE_CONFIG_DIR", ".claude", "Claude Code"},
			{"CODEX_HOME", ".codex", "Codex"},
		} {
			top, _ := home(t)
			work := filepath.Join(top, "work")
			write(t, work, tt.sub+"/keep", "", 0o644)
			t.Setenv(tt.variable, filepath.Join(work, tt.sub))
			refused(t, work, top, "its "+tt.sub+" directory is where "+tt.harness+" keeps the user-level files")
		}

		// The user-level directory itself: an AGENTS.md in it is, for Codex, the user's
		// instructions for every session, and no repository's.
		top, dir := home(t)
		refused(t, filepath.Join(dir, ".codex"), top, "it is where Codex keeps the user-level files")
		refused(t, filepath.Join(dir, ".claude"), top, "it is where Claude Code keeps the user-level files")
		elsewhere := filepath.Join(top, "codex-home")
		write(t, elsewhere, "config.toml", "model = \"gpt-5\"\n", 0o644)
		t.Setenv("CODEX_HOME", elsewhere)
		refused(t, elsewhere, top, "it is where Codex keeps the user-level files")
		// With the variable naming another place, the default one is a directory like any other.
		if why := userLevel(filepath.Join(dir, ".codex")); why != "" {
			t.Errorf("a directory that Codex was told not to use is refused: %s", why)
		}

		// A dotfiles repository whose directory the home directory links to.
		top, dir = home(t)
		dotfiles := filepath.Join(top, "dotfiles")
		write(t, dotfiles, ".agents/skills/keep", "", 0o644)
		link(t, dir, filepath.Join(dotfiles, ".agents"), ".agents")
		refused(t, dotfiles, top, "its .agents directory is where Codex keeps the user-level files")
	})

	t.Run("a repository in the home directory", func(t *testing.T) {
		_, dir := home(t)
		before := tree(t, dir)
		repository := filepath.Join(dir, "src", "repo")
		write(t, repository, "README.md", "hello\n", 0o644)
		res := install(t, Options{Root: repository})
		if res.Project != "repo-3fa9" {
			t.Errorf("project %q", res.Project)
		}
		remove(t, Options{Root: repository})
		after := tree(t, dir)
		for _, name := range []string{"src/", "src/repo/", "src/repo/README.md"} {
			delete(after, name)
		}
		sameTree(t, "the home directory around the repository", after, before)
	})

	// Where the home directory is not known there is nothing to compare with.
	t.Run("no home directory", func(t *testing.T) {
		setHome(t, "")
		dir := repo(t, nil)
		install(t, Options{Root: dir})
		remove(t, Options{Root: dir})
		sameTree(t, "after install and remove", tree(t, dir), map[string]string{})
	})

	if why := userLevel(string(filepath.Separator)); !strings.Contains(why, "the top of the file system") {
		t.Errorf("the top of the file system is not refused: %q", why)
	}
}

// A file is read into memory whole, so one of many gigabytes, as an unpacked archive can
// bring, would end the process. A file larger than any file init works on is not read:
// at one of init's paths it stops the run, like anything else that stands where a file
// belongs and cannot be worked on, and behind a link it is not followed.
func TestFilesTooLargeToRead(t *testing.T) {
	// huge makes a file of one byte more than init reads, without writing that much.
	huge := func(t *testing.T, dir, name string) {
		t.Helper()
		write(t, dir, name, "x\n", 0o644)
		if err := os.Truncate(filepath.Join(dir, filepath.FromSlash(name)), maxFileSize+1); err != nil {
			t.Fatal(err)
		}
	}
	// sizes lists a tree by names and sizes, which is enough to see that nothing changed.
	sizes := func(t *testing.T, dir string) string {
		t.Helper()
		var b strings.Builder
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			size := info.Size()
			if d.IsDir() && runtime.GOOS == "windows" {
				// Windows gives a directory the size of its index, which grows when files
				// are made in it and does not shrink when they go, so it tells nothing.
				size = 0
			}
			rel, _ := filepath.Rel(dir, p)
			fmt.Fprintf(&b, "%s %s %d\n", d.Type(), filepath.ToSlash(rel), size)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return b.String()
	}

	// The two files that ended the process, four megabytes each, with two million arrays,
	// each inside the one before. As a project file such a file stops the run. As a Codex
	// config file, which init only looks into, it is passed over, and the report says so.
	deep := "x = " + strings.Repeat("[", 2000000) + strings.Repeat("]", 2000000) + "\n"
	t.Run("two million nested arrays in the project file", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "project = \"p\"\n" + deep})
		before := sizes(t, dir)
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatal("install: no error")
		}
		if e := apiError(t, err, api.CodeConflict); !strings.Contains(e.Message, "cannot read .bycatch.toml: is larger than 1 MiB") {
			t.Errorf("install: %s", e.Message)
		}
		// A removal goes on without the file and says that it left it.
		res := remove(t, Options{Root: dir})
		if a := action(t, res, ".bycatch.toml"); a.Action != ActionSkipped || !strings.Contains(a.Note, "larger than 1 MiB and was not read") || res.Project != "" {
			t.Errorf("remove reports .bycatch.toml as %+v and project %q", a, res.Project)
		}
		if after := sizes(t, dir); after != before {
			t.Errorf("after the runs the tree is\n%s\nbefore it was\n%s", after, before)
		}
	})
	t.Run("two million nested arrays in the Codex config file", func(t *testing.T) {
		dir := repo(t, map[string]string{".codex/config.toml": inlineHooksSnippet(harnessHooks(Codex)) + deep})
		before := sizes(t, dir)
		res := install(t, Options{Root: dir})
		a := action(t, res, ".codex/hooks.json")
		if a.Action != ActionCreated || !strings.Contains(a.Note, ".codex/config.toml was not read (it is larger than 1 MiB), so it could not be checked for hooks of its own") {
			t.Errorf(".codex/hooks.json reported as %+v, want created with a note that the config file was not read", a)
		}
		if again := action(t, install(t, Options{Root: dir}), ".codex/hooks.json"); again.Action != ActionUnchanged || again.Note != a.Note {
			t.Errorf("second install reports %+v", again)
		}
		res = remove(t, Options{Root: dir})
		if a := action(t, res, ".codex/config.toml"); a.Action != ActionSkipped || !strings.Contains(a.Note, "larger than 1 MiB and was not read") || !strings.Contains(a.Note, "`bycatch hook`") {
			t.Errorf("remove reports .codex/config.toml as %+v, want skipped: it could not be looked into for hooks", a)
		}
		if after := sizes(t, dir); after != before {
			t.Errorf("after install and remove the tree is\n%s\nbefore it was\n%s", after, before)
		}
	})

	// At a path init writes, a file too large to read stops an install, since there is no
	// setting up around it. A removal leaves it, says so, and takes out the rest.
	for _, p := range []string{".bycatch.toml", ".claude/skills/bycatch/SKILL.md", ".claude/settings.json", ".codex/hooks.json", ".codex/rules/bycatch.rules", "AGENTS.md"} {
		t.Run("at "+p, func(t *testing.T) {
			dir := repo(t, map[string]string{"README.md": "hello\n"})
			huge(t, dir, p)
			before := sizes(t, dir)
			_, err := Install(Options{Root: dir, Rand: suffix()})
			if err == nil {
				t.Fatal("install: no error")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(e.Message, "cannot read "+p+": is larger than 1 MiB") || !strings.Contains(e.Message, "nothing was changed") || !strings.Contains(e.Hints[0], "out of the way") {
				t.Errorf("install: %s / %q", e.Message, e.Hints)
			}
			res := remove(t, Options{Root: dir})
			if a := action(t, res, p); a.Action != ActionSkipped || !strings.Contains(a.Note, "larger than 1 MiB and was not read") || !strings.Contains(a.Note, "by hand") {
				t.Errorf("remove reports %s as %+v, want skipped with the reason and what to do", p, a)
			}
			for _, a := range res.Actions {
				if a.Path != p && a.Action != ActionUnchanged {
					t.Errorf("remove reports %s as %s", a.Path, a.Action)
				}
			}
			if after := sizes(t, dir); after != before {
				t.Errorf("after the runs the tree is\n%s\nbefore it was\n%s", after, before)
			}
		})
	}

	// A setup around such a file is taken out all the same, and a project file that a
	// harness with such a file may still use is kept for it.
	t.Run("removal around it", func(t *testing.T) {
		dir := repo(t, nil)
		install(t, Options{Root: dir})
		huge(t, dir, ".codex/hooks.json")
		res := remove(t, Options{Root: dir})
		wantActions(t, res,
			".bycatch.toml=removed",
			".claude/skills/bycatch/SKILL.md=removed",
			".claude/settings.json=removed",
			".agents/skills/bycatch/SKILL.md=removed",
			".codex/hooks.json=skipped",
			".codex/rules/bycatch.rules=removed",
			"AGENTS.md=removed",
		)

		// Nothing of the Codex setup is left but a hooks file that cannot be read. It
		// may hold the hooks, so the project file stays when only Claude Code is removed.
		dir = repo(t, nil)
		install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		huge(t, dir, ".codex/hooks.json")
		res = remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		if a := action(t, res, ".bycatch.toml"); a.Action != ActionUnchanged || !strings.Contains(a.Note, "kept: .codex/hooks.json could not be looked into") || !strings.Contains(a.Note, "`bycatch init --remove --only project`") {
			t.Errorf("the project file reported as %+v, want kept for what may be a Codex setup", a)
		}
	})

	t.Run("behind a link", func(t *testing.T) {
		dir := repo(t, nil)
		huge(t, dir, "docs/notes.md")
		link(t, dir, "docs/notes.md", "AGENTS.md")
		before := sizes(t, dir)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		a := action(t, res, "AGENTS.md")
		if a.Action != ActionSkipped || !strings.Contains(a.Note, "it leads to docs/notes.md, which is larger than 1 MiB") {
			t.Errorf("AGENTS.md reported as %+v, want skipped: the link is not followed", a)
		}
		res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionSkipped {
			t.Errorf("remove reports AGENTS.md as %+v, want skipped", a)
		}
		if after := sizes(t, dir); after != before {
			t.Errorf("after install and remove the tree is\n%s\nbefore it was\n%s", after, before)
		}
	})

	// A file of a size init still reads is worked on like any other, as long as there is
	// room in it for what init adds: init does not write a file that it would then refuse
	// to read, since the next run and the removal would stop at it.
	t.Run("as large as init reads", func(t *testing.T) {
		line := "A line of project guidance that somebody wrote.\n"
		text := func(size int) string {
			return strings.Repeat(line, size/len(line)) + strings.Repeat("\n", size%len(line))
		}
		room := text(maxFileSize - len(AgentsBlock()) - 2)
		dir := repo(t, map[string]string{"AGENTS.md": room})
		opts := Options{Root: dir, Harnesses: []Harness{Codex}}
		if a := action(t, install(t, opts), "AGENTS.md"); a.Action != ActionUpdated {
			t.Errorf("AGENTS.md reported as %+v, want updated", a)
		}
		if info, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil || info.Size() != maxFileSize {
			t.Fatalf("AGENTS.md after install: %v, %v; want it as large as init reads", info, err)
		}
		if a := action(t, install(t, opts), "AGENTS.md"); a.Action != ActionUnchanged {
			t.Errorf("second install reports AGENTS.md as %+v", a)
		}
		remove(t, opts)
		if got := readFile(t, dir, "AGENTS.md"); got != room {
			t.Errorf("after remove AGENTS.md has %d bytes, want the %d it had", len(got), len(room))
		}

		full := text(maxFileSize)
		dir = repo(t, map[string]string{"AGENTS.md": full})
		_, err := Install(Options{Root: dir, Harnesses: []Harness{Codex}, Rand: suffix()})
		if err == nil {
			t.Fatal("install into a file with no room: no error")
		}
		e := apiError(t, err, api.CodeConflict)
		if !strings.Contains(e.Message, "cannot write AGENTS.md: would grow beyond 1 MiB") || !strings.Contains(e.Message, "nothing was changed") {
			t.Errorf("message: %s", e.Message)
		}
		sameTree(t, "after the refused install", tree(t, dir), map[string]string{"AGENTS.md": full})
		// Removal finds nothing of init's in it and leaves it.
		if a := action(t, remove(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md"); a.Action != ActionUnchanged {
			t.Errorf("remove reports AGENTS.md as %+v, want unchanged", a)
		}
	})
}

// fallingReader is a source of random bytes that panics when it is asked for any.
type fallingReader struct{}

func (fallingReader) Read([]byte) (int, error) { panic("the reader fell over\n\x1b[2J") }

// Every failure is an *api.Error and leaves the repository as it was. That holds as well
// for a mistake in init itself that something in a repository brings out while the run is
// being planned: planning only reads, so nothing has changed, and the run ends with an
// error that says where it stopped, not with the end of the process.
func TestAFailureNobodyForesawIsAnErrorToo(t *testing.T) {
	dir := repo(t, map[string]string{"README.md": "hello\n", ".claude/settings.json": claudeSettingsBefore})
	before := tree(t, dir)
	data := filepath.Join(t.TempDir(), "data")
	_, err := Install(Options{Root: dir, DataDir: data, Rand: fallingReader{}})
	if err == nil {
		t.Fatal("no error")
	}
	e := apiError(t, err, api.CodeInternal)
	for _, want := range []string{"`bycatch init` stopped", `the reader fell over\n\x1b[2J`, "at setup_test.go:", "nothing was changed"} {
		if !strings.Contains(e.Message, want) {
			t.Errorf("message does not say %q: %s", want, e.Message)
		}
	}
	if strings.ContainsAny(e.Message, "\n\x1b") {
		t.Errorf("the message carries what the panic carried: %q", e.Message)
	}
	if !strings.Contains(e.Hints[0], "a mistake in Bycatch") {
		t.Errorf("hints: %q", e.Hints)
	}
	sameTree(t, "after the failed run", tree(t, dir), before)
	if _, err := os.Stat(data); err == nil {
		t.Error("the data directory was created")
	}

	// The same guard stands around the planning of a removal.
	r, err := start(Options{Root: dir}, true)
	if err != nil {
		t.Fatal(err)
	}
	defer r.root.Close()
	r.plan(func() {
		var blocks []span
		_ = blocks[len(dir)]
	})
	if e := apiError(t, r.apply(), api.CodeInternal); !strings.Contains(e.Message, "`bycatch init --remove` stopped") || !strings.Contains(e.Message, "index out of range") {
		t.Errorf("message: %s", e.Message)
	}
	sameTree(t, "after the failed removal", tree(t, dir), before)
}

// The two promises of DESIGN section 9 on repositories nobody wrote a test for: a second
// run writes nothing, for install and for remove, and no failure is an unforeseen one.
// The repositories are put together at random from files that are ordinary, odd or
// hostile, each of init's paths getting one of them or none.
func TestInstallAndRemoveOnRandomRepositories(t *testing.T) {
	rnd := rand.New(rand.NewSource(20261211))
	block := AgentsBlock()
	earlier := "<!-- bycatch:begin -->\nan earlier text\n<!-- bycatch:end -->"
	doubled := `{"hooks": {}, "hooks": ` + strings.TrimSuffix(formatJSON(entries{hooks: harnessHooks(Claude)}.events()), "\n") + "}\n"
	pool := []struct {
		path     string
		contents []string
	}{
		{".bycatch.toml", []string{"project = \"p\"\n", "project = \"team.x\"\nserver = \"https://x\"\n"}},
		{".claude/settings.json", []string{"{}\n", claudeSettingsBefore, claudeSettingsForeignGrants, claudeSettingsNew, claudeSettingsAfter, doubled,
			`{"permissions": {"allow": ["Bash(bycatch prime *)"], "allow": []}}` + "\n", `{"env": {"PATH": "x", "BYCATCH_SERVER": "y"}, "enabledPlugins": {"bycatch@bycatch": true}}`,
			settingsWithComment, `{"hooks": []}`, "[]", "\xef\xbb\xbf{}", `{"permissions": {"allow": []}, "sandbox": {"filesystem": {"allowWrite": []}}}` + "\n"}},
		{".codex/hooks.json", []string{"{}\n", codexHooksBefore, codexHooksNew, doubled, `{"hooks": {"SessionStart": [], "SessionStart": []}}`, "{", `{"description": "x"}`}},
		{".codex/config.toml", []string{codexInlineHooksConfig, inlineHooksSnippet(harnessHooks(Codex)), "model = \n", "[shell_environment_policy]\nset = { PATH = \"x\" }\n",
			"x = " + strings.Repeat("[", 20000) + strings.Repeat("]", 20000) + "\n"}},
		{".codex/rules/bycatch.rules", []string{rulesText(), "an older rule file\n"}},
		{"AGENTS.md", []string{"# Notes\n", "# Notes", block + "\n", "A\n\n" + earlier + "\n\nB\n", earlier + "\n" + earlier, earlier + "\n\n" + block + "\n",
			"```\n" + earlier + "\n```\n", "<!-- bycatch:begin -->\nx\n", "\xef\xbb\xbf" + block + "\n", "    <!-- bycatch:begin -->\n    x\n    <!-- bycatch:end -->\n",
			"T\r\n\r\n" + strings.ReplaceAll(earlier, "\n", "\r\n") + "\r\n"}},
		{"AGENTS.override.md", []string{"local notes\n"}},
		{".claude/skills/bycatch/SKILL.md", []string{"an older skill text\n", SkillText()}},
		{".agents/skills/bycatch/SKILL.md", []string{SkillText()}},
		{"CLAUDE.md", []string{"# Project\n"}},
	}
	harnesses := [][]Harness{nil, nil, {Claude}, {Codex}, {ProjectOnly}}
	top := t.TempDir()
	for i := range 150 {
		dir := filepath.Join(top, strconv.Itoa(i), "repo")
		for _, p := range pool {
			if rnd.Intn(2) == 0 {
				write(t, dir, p.path, p.contents[rnd.Intn(len(p.contents))], 0o644)
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		// AGENTS.md as a second name of CLAUDE.md, by a symbolic link or by a hard one.
		if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err == nil && rnd.Intn(3) == 0 {
			os.Remove(filepath.Join(dir, "AGENTS.md"))
			if rnd.Intn(2) == 0 {
				link(t, dir, "CLAUDE.md", "AGENTS.md")
			} else if err := os.Link(filepath.Join(dir, "CLAUDE.md"), filepath.Join(dir, "AGENTS.md")); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
		}
		opts := Options{Root: dir, Harnesses: harnesses[rnd.Intn(len(harnesses))], NoAllow: rnd.Intn(4) == 0}
		before := tree(t, dir)
		fail := func(format string, args ...any) {
			t.Helper()
			t.Fatalf("repository %d (%+v), which held %q: %s", i, opts, before, fmt.Sprintf(format, args...))
		}
		// foreseen fails on an error that is not one init makes on purpose.
		foreseen := func(what string, err error) {
			t.Helper()
			var e *api.Error
			if !errors.As(err, &e) || e.Code == api.CodeInternal || len(e.Hints) == 0 {
				fail("%s fails with %v", what, err)
			}
		}

		opts.Rand = suffix()
		if _, err := Install(opts); err != nil {
			foreseen("install", err)
			sameTree(t, "after an install that was refused", tree(t, dir), before)
		} else {
			installed := tree(t, dir)
			opts.Rand = suffix()
			second, err := Install(opts)
			if err != nil {
				fail("the second install fails: %v", err)
			}
			for _, a := range second.Actions {
				if a.Action != ActionUnchanged && a.Action != ActionSkipped {
					fail("the second install reports %s as %s (%s)", a.Path, a.Action, a.Note)
				}
			}
			sameTree(t, "after the second install", tree(t, dir), installed)
		}
		if _, err := Remove(opts); err != nil {
			foreseen("remove", err)
			continue
		}
		removed := tree(t, dir)
		again, err := Remove(opts)
		if err != nil {
			fail("the second remove fails: %v", err)
		}
		for _, a := range again.Actions {
			if a.Action != ActionUnchanged && a.Action != ActionSkipped {
				fail("the second remove reports %s as %s (%s)", a.Path, a.Action, a.Note)
			}
		}
		sameTree(t, "after the second remove", tree(t, dir), removed)
		if t.Failed() {
			fail("see above")
		}
	}
}

// A removal goes wherever the matching install went. It reads paths the install never
// looked at: `init --only claude` does not look at AGENTS.md or the Codex hooks file, and
// the removal asks them whether Codex still uses the project file; `init --no-allow`
// only looks at the rule file's path, and the removal would delete a file there. A
// directory or a pipe on such a path holds nothing of init's, so the removal says what
// stands there and takes out the rest. (It once stopped, and what the install had
// written, the allow rules among it, could not be taken out with the tool.)
func TestRemoveGoesWhereInstallWent(t *testing.T) {
	const inTheWay = "a directory stands at this path, which is not what init writes there, so it was left as it is"

	t.Run("only one harness, and a directory at a path of the other", func(t *testing.T) {
		for _, p := range []string{"AGENTS.md", ".codex/hooks.json", ".codex/rules/bycatch.rules", ".agents/skills/bycatch/SKILL.md"} {
			dir := repo(t, map[string]string{p + "/README": "a directory of notes\n"})
			before := tree(t, dir)
			if _, err := Install(Options{Root: dir, Harnesses: []Harness{Claude}, Rand: suffix()}); err != nil {
				t.Fatalf("%s: install --only claude: %v", p, err)
			}
			res, err := Remove(Options{Root: dir, Harnesses: []Harness{Claude}})
			if err != nil {
				t.Fatalf("%s: remove --only claude: %v", p, err)
			}
			// Nothing of a Codex setup is there, so the project file goes too.
			wantActions(t, res, ".bycatch.toml=removed", ".claude/skills/bycatch/SKILL.md=removed", ".claude/settings.json=removed")
			before[brand.RulesFile()] = RulesFileText() // it stays
			sameTree(t, "after install and remove", tree(t, dir), before)
		}
	})

	t.Run("--no-allow, and a directory where the rule file would be", func(t *testing.T) {
		dir := repo(t, map[string]string{".codex/rules/bycatch.rules/keep": ""})
		before := tree(t, dir)
		if _, err := Install(Options{Root: dir, NoAllow: true, Rand: suffix()}); err != nil {
			t.Fatalf("install --no-allow: %v", err)
		}
		res, err := Remove(Options{Root: dir})
		if err != nil {
			t.Fatalf("remove: %v", err)
		}
		if a := action(t, res, ".codex/rules/bycatch.rules"); a.Action != ActionUnchanged || a.Note != inTheWay {
			t.Errorf("the rule file's path reported as %+v", a)
		}
		before[brand.RulesFile()] = RulesFileText() // it stays
		sameTree(t, "after install and remove", tree(t, dir), before)
	})

	// The same at every path of a full removal: what the install would have stopped at
	// does not stop the removal.
	t.Run("a directory at each path", func(t *testing.T) {
		for _, p := range ownPaths() {
			dir := repo(t, map[string]string{p + "/keep": ""})
			before := tree(t, dir)
			if _, err := Install(Options{Root: dir, Rand: suffix()}); err == nil {
				t.Fatalf("%s: the install went through a directory", p)
			}
			res, err := Remove(Options{Root: dir})
			if err != nil {
				t.Fatalf("%s: remove: %v", p, err)
			}
			if a := action(t, res, p); a.Action != ActionUnchanged || a.Note != inTheWay {
				t.Errorf("%s reported as %+v", p, a)
			}
			sameTree(t, "after the removal", tree(t, dir), before)
		}
		// A directory where the Codex config file would be is nothing to look into, for
		// an install as for a removal.
		dir := repo(t, map[string]string{".codex/config.toml/keep": ""})
		install(t, Options{Root: dir})
		if _, ok := actions(remove(t, Options{Root: dir}))[".codex/config.toml"]; ok {
			t.Error("remove reports the directory at the config file's path")
		}
	})

	// A file where a directory of the path belongs: nothing can be at the path itself.
	t.Run("a file where a directory belongs", func(t *testing.T) {
		dir := repo(t, map[string]string{".codex": "not a directory\n", ".claude": "nor this\n", ".agents": "x\n"})
		before := tree(t, dir)
		res := remove(t, Options{Root: dir})
		for _, a := range res.Actions {
			if a.Action != ActionUnchanged || a.Note != "" {
				t.Errorf("%s reported as %+v", a.Path, a)
			}
		}
		sameTree(t, "after the removal", tree(t, dir), before)
	})

	// What a person can change still stops a removal of the harness in question, and
	// does not stop one that only asks whether the harness is set up.
	t.Run("a file that cannot be read", func(t *testing.T) {
		if os.Getuid() == 0 || runtime.GOOS == "windows" {
			t.Skip("every file can be read here")
		}
		dir := repo(t, map[string]string{"AGENTS.md": "# Agents\n"})
		install(t, Options{Root: dir})
		if err := os.Chmod(filepath.Join(dir, "AGENTS.md"), 0); err != nil {
			t.Fatal(err)
		}
		_, err := Remove(Options{Root: dir})
		if err == nil {
			t.Fatal("remove: no error")
		}
		if e := apiError(t, err, api.CodeConflict); !strings.Contains(e.Message, "cannot read AGENTS.md: permission denied; nothing was changed") {
			t.Errorf("remove: %s", e.Message)
		}
		res, err := Remove(Options{Root: dir, Harnesses: []Harness{Claude}})
		if err != nil {
			t.Fatalf("remove --only claude: %v", err)
		}
		// The Codex skill is there, so the project file is known to be in use.
		if a := action(t, res, ".bycatch.toml"); a.Action != ActionUnchanged || !strings.Contains(a.Note, "kept: the Codex setup") {
			t.Errorf("the project file reported as %+v", a)
		}
		// With nothing else of Codex left, the file that cannot be read is all there is
		// to go by, and the project file is kept for it.
		dir = repo(t, map[string]string{"AGENTS.md": "# Agents\n"})
		install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		if err := os.Chmod(filepath.Join(dir, "AGENTS.md"), 0); err != nil {
			t.Fatal(err)
		}
		res, err = Remove(Options{Root: dir, Harnesses: []Harness{Claude}})
		if err != nil {
			t.Fatalf("remove --only claude: %v", err)
		}
		if a := action(t, res, ".bycatch.toml"); a.Action != ActionUnchanged || !strings.Contains(a.Note, "kept: AGENTS.md could not be looked into") {
			t.Errorf("the project file reported as %+v", a)
		}
	})
}

// Words from the repository are escaped, and they are also cut: a key, a name or a list
// of them that fills a megabyte would otherwise be one line of a megabyte in the report,
// and bury every other note of the run, the ones about allow entries and the environment
// included.
func TestNotesStayShort(t *testing.T) {
	const most = 4000 // more than any note or error is long, hints and text to add by hand apart
	long := strings.Repeat("A", 900_000)

	t.Run("a project name", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "project = \"" + long + "\"\n"})
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatal("no error")
		}
		e := apiError(t, err, api.CodeConflict)
		if len(e.Message) > most || !strings.Contains(e.Message, `names the project "AAAA`) || !strings.Contains(e.Message, `… (900000 bytes in all)", which cannot be a project name`) {
			t.Errorf("the error is %d bytes long: %.300s", len(e.Message), e.Message)
		}
		_, err = Install(Options{Root: repo(t, nil), Project: long, Rand: suffix()})
		if err == nil || len(err.Error()) > most {
			t.Errorf("--project: the error is %d bytes long", len(err.Error()))
		}
	})

	t.Run("what the reader says about a project file", func(t *testing.T) {
		for _, file := range []string{
			"project = " + long + "\n",
			"\"" + long + "\" = 1\n\"" + long + "\" = 2\n",
			long + "\n",
			"project = \"" + long + "\n",
		} {
			dir := repo(t, map[string]string{".bycatch.toml": file})
			_, err := Install(Options{Root: dir, Rand: suffix()})
			if err == nil || len(err.Error()) > most {
				t.Errorf("the error is %d bytes long", len(err.Error()))
			}
		}
	})

	t.Run("a key that stands twice", func(t *testing.T) {
		key := strings.Repeat("K", 400_000)
		settings := `{"hooks": {"` + key + `": [], "` + key + `": [{"hooks": [{"type": "command", "command": "` + hookCommand(hookStart, Claude) + `"}]}]}}`
		dir := repo(t, map[string]string{".claude/settings.json": settings, ".claude/keep": ""})
		a := action(t, remove(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json")
		if a.Action != ActionSkipped || len(a.Note) > most || !strings.Contains(a.Note, `the key "KKKK`) || !strings.Contains(a.Note, `… (400000 bytes in all)" appears twice in one object`) {
			t.Errorf("reported as %s, with a note of %d bytes: %.300s", a.Action, len(a.Note), a.Note)
		}
	})

	t.Run("the variables of the environment", func(t *testing.T) {
		var env, set []string
		for i := range 4000 {
			env = append(env, fmt.Sprintf(`"BYCATCH_%s%d": "x"`, strings.Repeat("Z", 200), i))
			set = append(set, fmt.Sprintf(`BYCATCH_%s%d = "x"`, strings.Repeat("Z", 200), i))
		}
		dir := repo(t, map[string]string{
			".claude/settings.json": `{"env": {` + strings.Join(env, ",") + `}}`,
			".codex/config.toml":    "[shell_environment_policy.set]\n" + strings.Join(set, "\n") + "\n",
		})
		res := install(t, Options{Root: dir})
		for _, p := range []string{".claude/settings.json", ".codex/hooks.json"} {
			note := action(t, res, p).Note
			if len(note) > most || !strings.Contains(note, `sets "BYCATCH_ZZZ`) || !strings.Contains(note, "and 3992 more in the environment") || strings.Count(note, "bytes in all") != listLimit {
				t.Errorf("the note on %s is %d bytes long: %.400s", p, len(note), note)
			}
		}
	})

	t.Run("the grants that reach further", func(t *testing.T) {
		var grants []string
		for i := range 4000 {
			grants = append(grants, fmt.Sprintf(`"~/.local/share/bycatch/%s%d/../*"`, strings.Repeat("d", 200), i))
		}
		dir := repo(t, map[string]string{".claude/settings.json": `{"sandbox": {"filesystem": {"allowWrite": [` + strings.Join(grants, ",") + `]}}}`})
		note := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Claude}}), ".claude/settings.json").Note
		if len(note) > most || !strings.Contains(note, "this file also grants more than") || !strings.Contains(note, ", 3992 more. That was left as it is") {
			t.Errorf("the note is %d bytes long: %.400s", len(note), note)
		}
	})

	// A word of ordinary length is not cut, and neither is a path of ordinary depth.
	for _, word := range []string{"BYCATCH_SERVER", strings.Repeat("k", wordLimit), "ключ"} {
		if got := quoted(word); got != `"`+word+`"` {
			t.Errorf("quoted(%q) = %s", word, got)
		}
	}
	if got := quoted(strings.Repeat("é", wordLimit+1)); got != `"`+strings.Repeat("é", wordLimit)+`… (242 bytes in all)"` {
		t.Errorf("a word of %d characters is spelt %s", wordLimit+1, got)
	}
	deep := strings.Repeat("directory/", 30) + "file.md"
	if shown(deep) != deep || plain(deep) != deep {
		t.Errorf("a path of %d bytes is cut: %s", len(deep), shown(deep))
	}
}
