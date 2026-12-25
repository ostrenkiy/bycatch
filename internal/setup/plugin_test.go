package setup

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
)

// DESIGN section 9: the same source also produces an installable Claude Code plugin tree
// under plugin/, listed by a marketplace file at the repo root; a test keeps the
// committed tree identical to the generated one.
func TestCommittedPluginIsUpToDate(t *testing.T) {
	root := moduleRoot(t)
	want := map[string]bool{}
	for _, f := range PluginFiles() {
		want[f.Path] = true
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		switch {
		case err != nil:
			t.Errorf("%s is not committed (%v); run `make plugin`", f.Path, err)
		case string(got) != f.Content:
			t.Errorf("%s differs from what the templates produce; run `make plugin`\n--- committed\n%s\n--- generated\n%s", f.Path, got, f.Content)
		}
	}
	// Nothing else lives in the plugin directory: Claude Code copies all of it to
	// every user who installs the plugin.
	err := filepath.WalkDir(filepath.Join(root, PluginDir), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if !want[filepath.ToSlash(rel)] {
			t.Errorf("%s is in the plugin directory but is not generated; run `make plugin`", filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Errorf("walking %s: %v; run `make plugin`", PluginDir, err)
	}
}

// The tree is the one DESIGN names: .claude-plugin/plugin.json, hooks/hooks.json and
// skills/bycatch/SKILL.md under plugin/, and .claude-plugin/marketplace.json at the root with
// the plugin's source ./plugin.
func TestPluginFiles(t *testing.T) {
	files := map[string]string{}
	var paths []string
	for _, f := range PluginFiles() {
		files[f.Path] = f.Content
		paths = append(paths, f.Path)
	}
	sort.Strings(paths)
	wantPaths := []string{
		".claude-plugin/marketplace.json",
		"plugin/.claude-plugin/plugin.json",
		"plugin/hooks/hooks.json",
		"plugin/skills/bycatch/SKILL.md",
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("plugin files %v, want %v", paths, wantPaths)
	}

	manifest := decode(t, files["plugin/.claude-plugin/plugin.json"])
	if manifest["name"] != brand.Name {
		t.Errorf("plugin name %v", manifest["name"])
	}
	// `claude plugin validate --strict` fails a manifest without these.
	for _, key := range []string{"version", "description"} {
		if s, _ := manifest[key].(string); s == "" {
			t.Errorf("plugin.json has no %s", key)
		}
	}
	if name := dig(t, manifest, "author", "name"); name == "" || name == nil {
		t.Error("plugin.json has no author name")
	}
	// The manifest names the licence of this repository.
	licence, err := os.ReadFile(filepath.Join(moduleRoot(t), "LICENSE"))
	if err != nil {
		t.Fatal(err)
	}
	if manifest["license"] != "Apache-2.0" || !strings.Contains(string(licence), "Apache License") || !strings.Contains(string(licence), "Version 2.0") {
		t.Errorf("plugin.json says license %v; the LICENSE file is the authority", manifest["license"])
	}

	market := decode(t, files[".claude-plugin/marketplace.json"])
	if market["name"] != brand.Name || dig(t, market, "owner", "name") == "" {
		t.Errorf("marketplace name %v, owner %v", market["name"], market["owner"])
	}
	plugins, _ := market["plugins"].([]any)
	if len(plugins) != 1 || dig(t, market, "plugins", 0, "name") != manifest["name"] || dig(t, market, "plugins", 0, "source") != "./plugin" {
		t.Errorf("marketplace lists %v, want the one plugin with source ./plugin", plugins)
	}

	// The plugin's hooks are the three events of the loop. Each starts the program
	// itself with its arguments, and no shell: the handoff's rule that "hooks call the
	// binary directly … so nothing depends on bash being present". (Installing the
	// plugin and the project hooks runs each hook twice, so a repository has one.)
	hooks := decode(t, files["plugin/hooks/hooks.json"])
	if keys := topKeys(t, files["plugin/hooks/hooks.json"]); !reflect.DeepEqual(keys, []string{"description", "hooks"}) {
		t.Errorf("hooks.json has top-level keys %v; a plugin hooks file needs the hooks wrapper", keys)
	}
	events, _ := hooks["hooks"].(map[string]any)
	if len(events) != 3 {
		t.Errorf("the plugin has hooks for %d events, want SessionStart, Stop and SessionEnd", len(events))
	}
	for event, want := range map[string]struct {
		sub     string
		timeout float64
	}{"SessionStart": {"session-start", 10}, "Stop": {"stop", 10}, "SessionEnd": {"session-end", 5}} {
		groups, _ := events[event].([]any)
		if len(groups) != 1 {
			t.Errorf("%s has %d matcher groups, want one", event, len(groups))
			continue
		}
		group, _ := groups[0].(map[string]any)
		handlers, _ := group["hooks"].([]any)
		if len(group) != 1 || len(handlers) != 1 {
			t.Errorf("%s: want one handler and no matcher, got %v", event, group)
			continue
		}
		handler, _ := handlers[0].(map[string]any)
		wantHandler := map[string]any{
			"type": "command", "command": brand.Name, "timeout": want.timeout,
			"args": []any{"hook", want.sub, "--harness", "claude-code"},
		}
		if !reflect.DeepEqual(handler, wantHandler) {
			t.Errorf("%s runs %v, want %v", event, handler, wantHandler)
		}
	}
	if strings.Contains(files["plugin/hooks/hooks.json"], "command -v") || strings.Contains(files["plugin/hooks/hooks.json"], "||") {
		t.Error("a hook of the plugin is a shell command line")
	}

	// The plugin carries the skill of the loop.
	if files["plugin/skills/bycatch/SKILL.md"] != LoopSkillText() || LoopSkillText() == SkillText() {
		t.Error("the plugin's skill is not the skill of the loop")
	}
	for path, content := range files {
		if !strings.HasSuffix(content, "\n") || strings.Contains(content, "\r") {
			t.Errorf("%s should end with a newline and use plain line endings", path)
		}
	}
}

// Claude Code keeps an installed plugin on its cached copy until the version changes, so
// the version follows the content: same content, same version; any change, a new one.
func TestPluginVersionFollowsContent(t *testing.T) {
	manifest := ""
	for _, f := range PluginFiles() {
		if strings.HasSuffix(f.Path, "plugin.json") {
			manifest = f.Content
		}
	}
	version, _ := decode(t, manifest)["version"].(string)
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(version) {
		t.Errorf("version %q, want twelve hexadecimal digits", version)
	}
	if a, b := pluginVersion("manifest", "hooks", "skill"), pluginVersion("manifest", "hooks", "skill"); a != b {
		t.Errorf("the same content gives %s and %s", a, b)
	}
	base := pluginVersion("manifest", "hooks", "skill")
	for _, changed := range [][]string{{"manifest2", "hooks", "skill"}, {"manifest", "hooks2", "skill"}, {"manifest", "hooks", "skill2"}, {"manifesth", "ooks", "skill"}} {
		if pluginVersion(changed...) == base {
			t.Errorf("content %v has the version of the original", changed)
		}
	}
}
