package setup

import (
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

func TestCommittedCodexPluginIsUpToDate(t *testing.T) {
	root := moduleRoot(t)
	want := map[string]bool{}
	for _, f := range CodexPluginFiles() {
		want[f.Path] = true
		if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path))); err != nil || string(got) != f.Content {
			t.Errorf("%s is not what the templates produce (%v); run `make plugin`", f.Path, err)
		}
	}
	// Codex copies the whole directory, and trusts the hooks together with every file in it.
	err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(CodexPluginDir)), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, _ := filepath.Rel(root, p); !want[filepath.ToSlash(rel)] {
				t.Errorf("%s is not generated; run `make plugin`", filepath.ToSlash(rel))
			}
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
}

func codexPlugin(t *testing.T) (dir string, files map[string]string) {
	t.Helper()
	dir, files = t.TempDir(), map[string]string{}
	for _, f := range CodexPluginFiles() {
		files[f.Path] = f.Content
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.Content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, filepath.FromSlash(CodexPluginDir)), files
}

func TestCodexPluginFiles(t *testing.T) {
	_, files := codexPlugin(t)
	market := decode(t, files[CodexMarketplaceFile])
	if market["name"] != brand.Name || dig(t, market, "plugins", 0, "source", "path") != "./"+CodexPluginDir {
		t.Errorf("the marketplace: %v", market)
	}
	hooks := decode(t, files[CodexPluginDir+"/hooks/hooks.json"])
	for event, sub := range map[string]string{"SessionStart": "session-start", "PostToolUse": "file", "Stop": "stop", "SessionEnd": "session-end"} {
		if says, _ := dig(t, hooks, "hooks", event, 0, "hooks", 0, "statusMessage").(string); !strings.HasPrefix(says, brand.Title+": ") || len(says) < 20 {
			t.Errorf("a person who reviews %s reads %q", event, says)
		}
		for _, key := range []string{"command", "commandWindows"} {
			line, _ := dig(t, hooks, "hooks", event, 0, "hooks", 0, key).(string)
			if !strings.Contains(line, " "+sub) || !strings.Contains(line, "PLUGIN_ROOT") {
				t.Errorf("%s of %s: %s", key, event, line)
			}
			// Codex hands the line to PowerShell as one argument, where a double quote can get lost.
			if key == "commandWindows" && strings.Contains(line, `"`) {
				t.Errorf("a double quote for Windows: %s", line)
			}
		}
	}
	setup := files[CodexPluginDir+"/skills/setup/SKILL.md"]
	for _, want := range []string{InstallAt + "/install.sh", InstallAt + "/install.ps1", "outside the sandbox"} {
		if !strings.Contains(setup, want) {
			t.Errorf("the setup skill does not say %q", want)
		}
	}
	if strings.Contains(setup, "allowed-tools") || strings.Contains(SetupSkillText(), InstallAt) {
		t.Error("the setup skills of the two plugins are mixed up")
	}
}

// standIn is a program that says what it was started with, and fails.
const standIn = `package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

func main() {
	fmt.Println(strings.Join(os.Args[1:], " "))
	io.Copy(os.Stdout, os.Stdin)
	os.Exit(3)
}
`

// The hooks as Codex runs them: with a program in the home folder that no PATH names, and without
// one, where only the start of a session says something, once a day.
func TestCodexPluginHooksRun(t *testing.T) {
	plugin, files := codexPlugin(t)
	hooks := decode(t, files[CodexPluginDir+"/hooks/hooks.json"])
	home, data := t.TempDir(), filepath.Join(t.TempDir(), "a folder")
	run := func(event string) string {
		t.Helper()
		key, shell := "command", []string{"/bin/sh", "-c"}
		env := []string{"PATH=/usr/bin:/bin", "HOME=" + home}
		if runtime.GOOS == "windows" {
			key, shell = "commandWindows", []string{"powershell.exe", "-NoProfile", "-Command"}
			env = []string{"USERPROFILE=" + home, "HOMEDRIVE=" + filepath.VolumeName(home), "HOMEPATH=" + home[len(filepath.VolumeName(home)):], "PATH=" + os.Getenv("SystemRoot") + `\System32`, "SystemRoot=" + os.Getenv("SystemRoot"), "PATHEXT=" + os.Getenv("PATHEXT")}
		}
		line, _ := dig(t, hooks, "hooks", event, 0, "hooks", 0, key).(string)
		cmd := exec.Command(shell[0], append(shell[1:], line)...)
		cmd.Env = append(env, "PLUGIN_ROOT="+plugin, "PLUGIN_DATA="+data)
		cmd.Stdin = strings.NewReader("the input é")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", event, err, out)
		}
		return string(out)
	}
	for _, where := range []string{"/opt/homebrew/bin/", "/usr/local/bin/", "/usr/bin/"} {
		if _, err := os.Stat(where + brand.Name); err == nil {
			t.Skip("this computer has the program")
		}
	}
	for _, event := range []string{"PostToolUse", "Stop"} {
		if out := run(event); out != "" {
			t.Errorf("%s without the program: %q", event, out)
		}
	}
	if out := run("SessionStart"); !strings.Contains(out, "not on this computer yet") || !strings.Contains(out, brand.Name+":setup") {
		t.Errorf("the start without the program: %q", out)
	}
	if out := run("SessionStart"); out != "" {
		t.Errorf("the start says it twice in a day: %q", out)
	}
	program := filepath.Join(home, ".local", "bin", brand.Name)
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		source := filepath.Join(t.TempDir(), "main.go")
		if err := os.WriteFile(source, []byte(standIn), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("go", "build", "-o", program+".exe", source).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	} else if err := os.WriteFile(program, []byte("#!/bin/sh\necho \"$*\"; cat\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// PowerShell may end the text with a line of its own.
	if out := strings.TrimSpace(strings.ReplaceAll(run("Stop"), "\r\n", "\n")); out != "hook stop --harness codex\nthe input é" {
		t.Errorf("the hook hands on: %q", out)
	}
}

// With the plugin in Codex, the setup leaves hooks and skill to it. Codex would ask the person to
// review both, and show the skill twice.
func TestAComputerWithTheCodexPlugin(t *testing.T) {
	config := "[plugins.\"" + brand.Name + "@" + brand.Name + "\"]\nenabled = "
	c := newComputer(t, map[string]string{".codex/config.toml": config + "false\n"})
	if res := installAll(t, c); res.CodexPlugin {
		t.Error("a plugin that is off counts")
	}
	hooks, skill := ".codex/hooks.json", path.Join(".agents", "skills", brand.SkillName(), "SKILL.md")
	if got := homeTree(t, c.Home); got[hooks] == "" || got[skill] == "" {
		t.Error("Codex has no hooks or no skill")
	}
	if err := os.WriteFile(filepath.Join(c.Codex, "config.toml"), []byte(config+"true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := installAll(t, c); !res.CodexPlugin {
		t.Error("the plugin was not seen")
	}
	got := homeTree(t, c.Home)
	if got[hooks] != "" || got[skill] != "" {
		t.Errorf("both are there: %q %q", got[hooks], got[skill])
	}
	if got[path.Join(".codex", "rules", brand.Name+".rules")] == "" || got[path.Join(".codex", "AGENTS.md")] == "" {
		t.Error("the permissions or the instructions are gone; the plugin brings neither")
	}
}
