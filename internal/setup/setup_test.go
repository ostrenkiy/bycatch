package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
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
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-start --harness claude-code || true",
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
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-end --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ]
  },
  "permissions": {
    "allow": ["Bash(npm run test:*)", "Read(~/.zshrc)", "Bash(tq *)"],
    "deny": ["Bash(curl *)"]
  },
  "env": { "FOO": "bar" },
  "sandbox": {
    "filesystem": {
      "allowWrite": [
        "~/Library/Application Support/tq",
        "~/.local/share/tq"
      ]
    }
  }
}
`

// A new .claude/settings.json: the hooks exactly as DESIGN section 9 gives them.
const claudeSettingsNew = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-start --harness claude-code || true",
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
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-end --harness claude-code || true",
            "timeout": 5
          }
        ]
      }
    ]
  },
  "permissions": {
    "allow": [
      "Bash(tq *)"
    ]
  },
  "sandbox": {
    "filesystem": {
      "allowWrite": [
        "~/Library/Application Support/tq",
        "~/.local/share/tq"
      ]
    }
  }
}
`

// A new .codex/hooks.json: the same two hooks, the session-end timeout Codex allows, and
// no top-level key besides "hooks".
const codexHooksNew = `{
  "hooks": {
    "SessionStart": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-start --harness codex || true",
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
            "command": "command -v tq >/dev/null 2>&1 && tq hook session-end --harness codex || true",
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
				".tq.toml=created",
				".claude/skills/tq/SKILL.md=created",
				".claude/settings.json=created",
				".agents/skills/tq/SKILL.md=created",
				".codex/hooks.json=created",
				".codex/rules/tq.rules=created",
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
			if got := readFile(t, dir, ".codex/rules/tq.rules"); got != rulesText() {
				t.Errorf(".codex/rules/tq.rules:\n%s", got)
			}
			// The one file that widens what a harness runs unasked is reported as such.
			if note := action(t, res, ".codex/rules/tq.rules").Note; !strings.Contains(note, "outside its sandbox") || !strings.Contains(note, "`tq init --no-allow`") {
				t.Errorf("the rule file's note does not say what it allows: %q", note)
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
			if !strings.HasSuffix(a.Note, ":\n"+strings.TrimSuffix(inlineHooksSnippet(), "\n")) {
				t.Errorf("note does not end with the snippet to add by hand:\n%s", a.Note)
			}
			if _, err := os.Stat(filepath.Join(dir, ".codex/hooks.json")); err == nil {
				t.Error("hooks.json was created next to inline hooks")
			}
			// The rest of the Codex setup does not depend on the hooks file.
			if got := actions(res)[".codex/rules/tq.rules"]; got != ActionCreated {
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
			if got := actions(res)[".claude/skills/tq/SKILL.md"]; got != ActionCreated {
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
	for _, want := range []string{"Commit", "Claude Code", "trust the folder", "Codex", "trust the project", "/hooks", "`tq prime`", "PATH"} {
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

// DESIGN section 9: --only claude or --only codex limits it.
func TestOnly(t *testing.T) {
	tests := []struct {
		only  Harness
		files []string
		next  string
		not   string
	}{
		{Claude, []string{".tq.toml", ".claude/skills/tq/SKILL.md", ".claude/settings.json"}, "Claude Code", "Codex"},
		{Codex, []string{".tq.toml", ".agents/skills/tq/SKILL.md", ".codex/hooks.json", ".codex/rules/tq.rules", "AGENTS.md"}, "Codex", "Claude Code"},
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
		".tq.toml=unchanged",
		".claude/skills/tq/SKILL.md=removed",
		".claude/settings.json=removed",
	)
	if note := action(t, res, ".tq.toml").Note; !strings.Contains(note, "Codex") {
		t.Errorf("the note does not say why the project file stays: %q", note)
	}
	left := tree(t, dir)
	for _, name := range []string{".tq.toml", ".agents/skills/tq/SKILL.md", ".codex/hooks.json", ".codex/rules/tq.rules", "AGENTS.md"} {
		if _, ok := left[name]; !ok {
			t.Errorf("%s was removed with the Claude Code setup", name)
		}
	}
	if _, ok := left[".claude/"]; ok {
		t.Error(".claude/ is still there")
	}

	res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := action(t, res, ".tq.toml").Action; got != ActionRemoved {
		t.Errorf("project file reported as %q once no harness is left, want removed", got)
	}
	sameTree(t, "after both removes", tree(t, dir), map[string]string{})
}

// DESIGN section 9: --no-allow skips the allow rule, the sandbox paths and the Codex rule.
func TestNoAllow(t *testing.T) {
	dir := repo(t, nil)
	res := install(t, Options{Root: dir, NoAllow: true})
	if _, ok := actions(res)[".codex/rules/tq.rules"]; ok {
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
		".tq.toml=unchanged",
		".claude/skills/tq/SKILL.md=unchanged",
		".claude/settings.json=updated",
		".agents/skills/tq/SKILL.md=unchanged",
		".codex/hooks.json=unchanged",
		".codex/rules/tq.rules=created",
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
			var file struct {
				Project  string `toml:"project"`
				Server   string `toml:"server"`
				ClaimTTL string `toml:"claim_ttl"`
			}
			if _, err := toml.Decode(readFile(t, dir, ".tq.toml"), &file); err != nil {
				t.Fatalf(".tq.toml is not valid TOML: %v", err)
			}
			if file.Project != tt.want || file.Server != "" || file.ClaimTTL != "" {
				t.Errorf(".tq.toml decodes to %+v, want only project = %q", file, tt.want)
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

func TestServer(t *testing.T) {
	dir := repo(t, nil)
	install(t, Options{Root: dir, Server: "https://backlog.example.com:7878", Harnesses: []Harness{Codex}})
	var file struct {
		Project string `toml:"project"`
		Server  string `toml:"server"`
	}
	if _, err := toml.Decode(readFile(t, dir, ".tq.toml"), &file); err != nil {
		t.Fatal(err)
	}
	if file.Server != "https://backlog.example.com:7878" {
		t.Errorf("server %q in .tq.toml", file.Server)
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
		{"upper case project", Options{Project: "MyRepo"}, api.CodeUsage, "tq init --project myrepo"},
		{"project with a slash", Options{Project: "a/b"}, api.CodeUsage, "tq init --project"},
		{"project too long", Options{Project: strings.Repeat("a", 65)}, api.CodeUsage, "64"},
		{"server without a scheme", Options{Server: "backlog.example.com"}, api.CodeUsage, "tq init --server https://"},
		{"server with a quote", Options{Server: "https://x.example.com/\"x"}, api.CodeUsage, "tq init --server"},
		{"unknown harness", Options{Harnesses: []Harness{"cursor"}}, api.CodeUsage, "--only takes claude or codex"},
		{"no root", Options{Root: "-"}, api.CodeUsage, "tq init"},
		{"missing root", Options{Root: missing}, api.CodeNotFound, "tq init"},
		{"root is a file", Options{Root: file}, api.CodeUsage, "tq init"},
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
	for _, name := range []string{"claude", "codex"} {
		if h, err := ParseHarness(name); err != nil || string(h) != name {
			t.Errorf("ParseHarness(%q) = %q, %v", name, h, err)
		}
	}
	for _, name := range []string{"", "Claude", "claude-code", "both"} {
		if _, err := ParseHarness(name); err == nil {
			t.Errorf("ParseHarness(%q) succeeded", name)
		} else {
			apiError(t, err, api.CodeUsage)
		}
	}
}

// DESIGN section 9: .tq.toml is never overwritten when present.
func TestExistingProjectFileIsKept(t *testing.T) {
	const existing = "# ours since March\nproject = \"team-backlog\"\nclaim_ttl = \"3d\"\n"

	t.Run("kept as it is", func(t *testing.T) {
		dir := repo(t, map[string]string{".tq.toml": existing})
		res := install(t, Options{Root: dir})
		if res.Project != "team-backlog" {
			t.Errorf("project %q, want the one the file names", res.Project)
		}
		if got := actions(res)[".tq.toml"]; got != ActionUnchanged {
			t.Errorf("reported as %q, want unchanged", got)
		}
		if got := readFile(t, dir, ".tq.toml"); got != existing {
			t.Errorf("the file was rewritten:\n%s", got)
		}
		// Naming the project it already has is not a conflict.
		install(t, Options{Root: dir, Project: "team-backlog"})
		if got := readFile(t, dir, ".tq.toml"); got != existing {
			t.Errorf("the file was rewritten:\n%s", got)
		}
	})

	t.Run("the server it already names is not a conflict", func(t *testing.T) {
		const withServer = "project = \"team-backlog\"\nserver = \"https://backlog.example.com\"\n"
		dir := repo(t, map[string]string{".tq.toml": withServer})
		install(t, Options{Root: dir, Server: "https://backlog.example.com"})
		if got := readFile(t, dir, ".tq.toml"); got != withServer {
			t.Errorf("the file was rewritten:\n%s", got)
		}
	})

	conflicts := []struct {
		name string
		file string
		opts Options
		hint string
	}{
		{"another project asked for", existing, Options{Project: "other"}, "tq init` without --project"},
		{"a server asked for", existing, Options{Server: "https://backlog.example.com"}, `server = "https://backlog.example.com"`},
		{"no project in it", "claim_ttl = \"3d\"\n", Options{}, `project = "NAME"`},
		{"not TOML", "project = \n", Options{}, "fix .tq.toml"},
	}
	for _, tt := range conflicts {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, map[string]string{".tq.toml": tt.file})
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
	if err := os.WriteFile(filepath.Join(data, "team-backlog.db"), []byte("store"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := remove(t, Options{Root: dir, DataDir: data})
	if res.Project != "team-backlog" || res.Root != dir {
		t.Errorf("result names project %q, root %q", res.Project, res.Root)
	}
	wantActions(t, res,
		".tq.toml=removed",
		".claude/skills/tq/SKILL.md=removed",
		".claude/settings.json=removed",
		".agents/skills/tq/SKILL.md=removed",
		".codex/hooks.json=removed",
		".codex/rules/tq.rules=removed",
		"AGENTS.md=removed",
	)
	next := strings.Join(res.Next, "\n")
	for _, want := range []string{"Commit", "not deleted", "`tq init --project team-backlog`"} {
		if !strings.Contains(next, want) {
			t.Errorf("next steps do not mention %q:\n%s", want, next)
		}
	}
	if got := readFile(t, data, "team-backlog.db"); got != "store" {
		t.Errorf("the store was touched: %q", got)
	}

	if res := remove(t, Options{Root: dir}); len(res.Next) != 0 || res.Project != "" {
		t.Errorf("a remove with nothing to do reports %+v", res)
	}
}

// DESIGN section 9: init creates the data directory. It is the one thing outside the
// repository that init touches, and Remove leaves it.
func TestDataDirectory(t *testing.T) {
	t.Run("created and reported", func(t *testing.T) {
		dir := repo(t, nil)
		data := filepath.Join(t.TempDir(), "share", brand.DataDirName())
		res := install(t, Options{Root: dir, DataDir: data})
		if got := action(t, res, data).Action; got != ActionCreated {
			t.Errorf("data directory reported as %q, want created", got)
		}
		info, err := os.Stat(data)
		if err != nil || !info.IsDir() {
			t.Fatalf("data directory not created: %v", err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("data directory mode %o lets other users in", perm)
		}
		res = install(t, Options{Root: dir, DataDir: data})
		if got := action(t, res, data).Action; got != ActionUnchanged {
			t.Errorf("data directory reported as %q on the second run, want unchanged", got)
		}
		remove(t, Options{Root: dir, DataDir: data})
		if _, err := os.Stat(data); err != nil {
			t.Errorf("remove took the data directory away: %v", err)
		}
	})

	t.Run("a file is in the way", func(t *testing.T) {
		dir := repo(t, nil)
		data := filepath.Join(t.TempDir(), "data")
		if err := os.WriteFile(data, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := Install(Options{Root: dir, DataDir: data, Rand: suffix()})
		if err == nil {
			t.Fatal("no error")
		}
		e := apiError(t, err, api.CodeConflict)
		if !strings.Contains(e.Hints[0], "TQ_DATA_DIR") {
			t.Errorf("hint does not name the variable that moves the data directory: %q", e.Hints)
		}
		sameTree(t, "after the failed run", tree(t, dir), map[string]string{})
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

// A file that is ours as a whole is brought back to the current text, and reported.
func TestOwnedFilesAreRewritten(t *testing.T) {
	dir := repo(t, map[string]string{
		".claude/skills/tq/SKILL.md": "an older skill text\n",
		".codex/rules/tq.rules":      "prefix_rule(pattern=[\"tq\"], decision=\"prompt\")\n",
	})
	res := install(t, Options{Root: dir})
	for _, name := range []string{".claude/skills/tq/SKILL.md", ".codex/rules/tq.rules"} {
		if got := actions(res)[name]; got != ActionUpdated {
			t.Errorf("%s reported as %q, want updated", name, got)
		}
	}
	if got := readFile(t, dir, ".claude/skills/tq/SKILL.md"); got != SkillText() {
		t.Errorf("the skill was not brought up to date:\n%s", got)
	}
}

// --remove takes out our files and the directories that are then empty; a directory
// that holds anything else stays, with what it holds.
func TestRemoveKeepsWhatIsNotOurs(t *testing.T) {
	foreign := map[string]string{
		".claude/skills/tq/notes.md":      "kept by the team\n",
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
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode %o after the merge, want 600", info.Mode().Perm())
	}
	remove(t, Options{Root: dir})
	if info, err = os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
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
		{`{"enabledPlugins": {"tq@tq": true}}`, true},
		{`{"enabledPlugins": {"formatter@acme": true, "tq@some-fork": true}}`, true},
		{`{"enabledPlugins": {"tq@tq": false}}`, false},
		{`{"enabledPlugins": {"tqx@tq": true, "formatter@tq": true}}`, false},
		{`{"enabledPlugins": ["tq@tq"]}`, false},
		{`{"model": "opus"}`, false},
	}
	for _, tt := range tests {
		dir := repo(t, map[string]string{".claude/settings.json": tt.settings + "\n"})
		res := install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		a := action(t, res, ".claude/settings.json")
		if a.Action != ActionUpdated {
			t.Errorf("%s: reported as %q, want updated", tt.settings, a.Action)
		}
		if got := strings.Contains(a.Note, "each hook runs twice"); got != tt.want {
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
	if _, err := os.Stat(filepath.Join(dir, ".tq.toml")); err != nil {
		t.Errorf("the project file is not in the directory: %v", err)
	}
}
