package advise

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// The table of DESIGN section 11, "What makes a home fit".
func TestMatch(t *testing.T) {
	for kind, want := range map[string][5]Grade{ // tracker, wiki, file, folder, database in a wiki
		"task":     {Good, Poor, Poor, Poor, Good},
		"idea":     {Good, Good, Poor, Poor, Good},
		"decision": {Poor, Fair, Good, Good, Fair},
		"fact":     {Poor, Fair, Good, Good, Fair},
	} {
		for i, o := range []homes.Offer{homes.Tracker, homes.Wiki, homes.File, homes.Folder, homes.Database} {
			g, why, ok := Match(kind, o)
			if !ok || g != want[i] || why == "" || strings.Contains(why, "\n") {
				t.Errorf("%s in %s: %s (%s), want %s", kind, o.Name, g, why, want[i])
			}
		}
	}
	if _, _, ok := Match("experiment", homes.Tracker); ok {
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
		found  string
		homes  []string // for task, idea, decision and fact
	}{
		"nothing at all": {homes: []string{"docs/tasks/", "docs/ideas/", "docs/decisions/", "files"}},
		"a remote on GitHub": {remote: []string{"git@github.com:ana/shop.git"}, found: "a Git remote on github.com",
			homes: []string{"github", "github", "docs/decisions/", "files"}},
		"a remote on GitLab": {remote: []string{"https://ana:" + secret + "@gitlab.example.test/shop.git"}, found: "a Git remote on gitlab.example.test",
			homes: []string{"GitLab, as an issue", "GitLab, as an issue", "docs/decisions/", "files"}},
		"a remote on a host that says nothing": {remote: []string{"https://git.example.test/shop"}, found: "a Git remote on git.example.test",
			homes: []string{"docs/tasks/", "docs/ideas/", "docs/decisions/", "files"}},
		"a connector comes before the remote": {files: map[string]string{".mcp.json": linear}, remote: []string{"https://github.com/ana/shop"}, found: "a connector for Linear",
			homes: []string{"Linear, as an issue", "Linear, as an issue", "docs/decisions/", "files"}},
		"a wiki with databases takes tasks and ideas": {files: map[string]string{".codex/config.toml": "[mcp_servers.notion]\ncommand = \"x\"\nenv = { KEY = \"" + secret + "\" }\n"}, found: "a connector for Notion",
			homes: []string{"Notion database, as an entry with a status", "Notion database, as an entry with a status", "docs/decisions/", "files"}},
		"a tracker that is there comes before a database that may be": {files: map[string]string{".mcp.json": `{"mcpServers":{"notion":{}}}`}, remote: []string{"https://github.com/ana/shop"}, found: "a connector for Notion",
			homes: []string{"github", "github", "docs/decisions/", "files"}},
		"one connector for Jira and Confluence": {files: map[string]string{".vscode/mcp.json": `{"servers":{"atlassian":{}}}`}, found: "a connector for Confluence",
			homes: []string{"Jira, as an issue", "Jira, as an issue", "docs/decisions/", "files"}},
		"files of the project's own": {files: map[string]string{"Decisions.md": "# D\n", "docs/adr/": "", "TODO.md": ""}, found: "docs/adr",
			homes: []string{"TODO.md", "docs/ideas/", "docs/adr, one file for each decision", "files"}},
		"a decisions file, as it is spelt": {files: map[string]string{"Decisions.md": "# D\n"}, found: "Decisions.md",
			homes: []string{"docs/tasks/", "docs/ideas/", "Decisions.md", "files"}},
		"settings that are no JSON": {files: map[string]string{".mcp.json": "{ // " + secret}, homes: []string{"docs/tasks/", "docs/ideas/", "docs/decisions/", "files"}},
		"a name that only looks like a tool": {files: map[string]string{".mcp.json": `{"mcpServers":{"bilinear":{"url":"https://notlinear.app"}}}`},
			homes: []string{"docs/tasks/", "docs/ideas/", "docs/decisions/", "files"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := Look(project(t, tc.files), Seen{Remotes: tc.remote}, append([]string{"experiment"}, four...))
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
	// One connector is told once, whatever parts the tool has.
	if r := Look(project(t, map[string]string{".mcp.json": `{"mcpServers":{"notion":{}}}`}), Seen{}, four); len(r.Found) != 1 {
		t.Errorf("found %+v", r.Found)
	}
	// What an agent reaches with its own account counts like a connector of the project. Of those only
	// the homes that a real note has reached are advised, and the others are named.
	seen := Seen{Tools: []string{"Linear"}, Remotes: []string{"https://gitlab.example.test/ana/shop.git"}, Tried: true}
	if r := Look(t.TempDir(), seen, four); r.Advice[0].Home != "Linear, as an issue" || !reflect.DeepEqual(r.Untried, []string{"GitLab"}) || len(r.Found) != 2 {
		t.Errorf("with a connector of the agent: %+v", r)
	}
	seen.Tools = nil
	if r := Look(t.TempDir(), seen, four); r.Advice[0].Home != "docs/tasks/" {
		t.Errorf("a home that nobody has tried is advised: %+v", r.Advice[0])
	}
	// A file is a poor home for tasks, and that is said.
	r := Look(t.TempDir(), Seen{}, four)
	if a := r.Advice[0]; a.Fit != "poor" || !strings.Contains(a.Why, "nothing there marks it as over") || !strings.Contains(a.Why, "every branch has a list of its own") {
		t.Errorf("tasks in a file: %+v", a)
	}
}

func TestClass(t *testing.T) {
	for place, want := range map[string]string{"Linear, team Web": homes.Tracker.Name, "Notion": homes.Wiki.Name, "Notion, page Backlog": homes.Wiki.Name, "Notion, the Tasks database": homes.Database.Name, "the database of the shop": "", "GitHub through the connector": homes.Tracker.Name, "our own thing": ""} {
		if o, ok := Class(rules.HomeAgent, place); o.Name != want || ok != (want != "") {
			t.Errorf("%q is taken for %q", place, o.Name)
		}
	}
}
