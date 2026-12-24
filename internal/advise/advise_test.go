package advise

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/rules"
)

// The table of DESIGN section 11, "What makes a home fit".
func TestMatch(t *testing.T) {
	for kind, want := range map[string][4]Grade{ // tracker, wiki, file, folder
		"task":     {Good, Poor, Poor, Poor},
		"idea":     {Good, Good, Poor, Poor},
		"decision": {Poor, Fair, Good, Good},
		"fact":     {Poor, Fair, Good, Good},
	} {
		for i, o := range []Offer{Tracker, Wiki, File, Folder} {
			g, why, ok := Match(kind, o)
			if !ok || g != want[i] || why == "" || strings.Contains(why, "\n") {
				t.Errorf("%s in %s: %s (%s), want %s", kind, o.Name, g, why, want[i])
			}
		}
	}
	if _, _, ok := Match("experiment", Tracker); ok {
		t.Error("a kind of the repository's own is judged")
	}
}

func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var four = []string{"task", "idea", "decision", "fact"}

func TestLook(t *testing.T) {
	const secret = "sk-very-secret"
	linear := `{"mcpServers":{"tracker":{"url":"https://mcp.linear.app/sse?key=` + secret + `","headers":{"Authorization":"` + secret + `"}}}}`
	for name, tc := range map[string]struct {
		files  map[string]string
		remote []string
		gh     bool
		found  string
		homes  []string // for task, idea, decision and fact
	}{
		"nothing at all": {homes: []string{"docs/tasks.md", "docs/ideas.md", "docs/decisions.md", "files"}},
		"a remote on GitHub": {remote: []string{"git@github.com:ana/shop.git"}, gh: true, found: "a Git remote on github.com",
			homes: []string{"github", "github", "docs/decisions.md", "files"}},
		"a remote on GitLab": {remote: []string{"https://ana:" + secret + "@gitlab.example.test/shop.git"}, gh: true, found: "a Git remote on gitlab.example.test",
			homes: []string{"GitLab, as an issue", "GitLab, as an issue", "docs/decisions.md", "files"}},
		"a remote on a host that says nothing": {remote: []string{"https://git.example.test/shop"}, found: "a Git remote on git.example.test",
			homes: []string{"docs/tasks.md", "docs/ideas.md", "docs/decisions.md", "files"}},
		"a connector comes before the remote": {files: map[string]string{".mcp.json": linear}, remote: []string{"https://github.com/ana/shop"}, gh: true, found: "a connector for Linear",
			homes: []string{"Linear, as an issue", "Linear, as an issue", "docs/decisions.md", "files"}},
		"a wiki takes ideas, and no tasks": {files: map[string]string{".codex/config.toml": "[mcp_servers.notion]\ncommand = \"x\"\nenv = { KEY = \"" + secret + "\" }\n"}, found: "a connector for Notion",
			homes: []string{"docs/tasks.md", "Notion, as a page", "docs/decisions.md", "files"}},
		"one connector for Jira and Confluence": {files: map[string]string{".vscode/mcp.json": `{"servers":{"atlassian":{}}}`}, found: "a connector for Confluence",
			homes: []string{"Jira, as an issue", "Jira, as an issue", "docs/decisions.md", "files"}},
		"files of the project's own": {files: map[string]string{"Decisions.md": "# D\n", "docs/adr/": "", "TODO.md": ""}, found: "docs/adr",
			homes: []string{"TODO.md", "docs/ideas.md", "docs/adr, one file for each decision", "files"}},
		"a decisions file, as it is spelt": {files: map[string]string{"Decisions.md": "# D\n"}, found: "Decisions.md",
			homes: []string{"docs/tasks.md", "docs/ideas.md", "Decisions.md", "files"}},
		"settings that are no JSON": {files: map[string]string{".mcp.json": "{ // " + secret}, homes: []string{"docs/tasks.md", "docs/ideas.md", "docs/decisions.md", "files"}},
		"a name that only looks like a tool": {files: map[string]string{".mcp.json": `{"mcpServers":{"bilinear":{"url":"https://notlinear.app"}}}`},
			homes: []string{"docs/tasks.md", "docs/ideas.md", "docs/decisions.md", "files"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := Look(project(t, tc.files), Seen{Remotes: tc.remote, GitHub: tc.gh}, append([]string{"experiment"}, four...))
			var homes []string
			for i, a := range r.Advice {
				homes = append(homes, a.Home)
				if a.Kind != four[i] || a.Why == "" || a.Fit == "" || a.Choice.Kind != a.Kind {
					t.Errorf("advice %+v", a)
				}
				// The advice can be given back as it stands.
				if c, err := rules.ParseChoice("--home", a.Kind, a.Home); err != nil || c != a.Choice {
					t.Errorf("%q is read as %+v, %v; want %+v", a.Home, c, err, a.Choice)
				}
			}
			if !reflect.DeepEqual(homes, tc.homes) {
				t.Errorf("homes %q, want %q", homes, tc.homes)
			}
			all, _ := json.Marshal(r)
			if tc.found != "" && !strings.Contains(string(all), `"`+tc.found+`"`) || tc.found == "" && len(r.Found) != 0 {
				t.Errorf("found %+v, want %q", r.Found, tc.found)
			}
			if strings.Contains(string(all), secret) {
				t.Errorf("a secret came out: %s", all)
			}
		})
	}
	// A file is a poor home for tasks, and that is said.
	r := Look(t.TempDir(), Seen{}, four)
	if a := r.Advice[0]; a.Fit != "poor" || !strings.Contains(a.Why, "nothing there marks it as over") || !strings.Contains(a.Why, "every branch has a list of its own") {
		t.Errorf("tasks in a file: %+v", a)
	}
	r = Look(t.TempDir(), Seen{Remotes: []string{"https://github.com/a/b"}}, four)
	if !strings.Contains(r.Advice[0].Why, "gh), which is not on PATH") {
		t.Errorf("GitHub without gh: %+v", r.Advice[0])
	}
}

func TestHosts(t *testing.T) {
	got := hosts([]string{"git@github.com:a/b", "ssh://git@ssh.github.com:443/a/b", "https://u:p@GitLab.com/x", "work:a/b", "/srv/git/x", `C:\git\x`, "file:///x", "https://evil\x1b.test/", "../up"})
	if want := []string{"github.com", "gitlab.com"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hosts %q, want %q", got, want)
	}
}

func TestClass(t *testing.T) {
	for place, want := range map[string]string{"Linear, team Web": Tracker.Name, "Notion": Wiki.Name, "GitHub through the connector": Tracker.Name, "our own thing": ""} {
		if o, ok := Class(rules.Choice{Home: rules.HomeAgent, Place: place}); o.Name != want || ok != (want != "") {
			t.Errorf("%q is taken for %q", place, o.Name)
		}
	}
}
