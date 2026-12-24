package advise

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/rules"
)

// What a project uses already, as far as its files say. Looking starts no program and asks
// nobody. The files are committed and can be a stranger's, and connector settings can hold
// keys: so what is found is told in this package's own words (the name of a tool it knows,
// the name of a file it looked for), and never in the words of a file. The one exception is
// the host of a Git remote, which has to look like one.

// Found is one thing the project uses.
type Found struct {
	What  string `json:"what"`  // "Linear", "a Git remote on github.com", "docs/adr"
	Where string `json:"where"` // the file that says so; empty for the Git remote
}

// Advice is the home advised for one kind.
type Advice struct {
	Kind string `json:"kind"`
	Home string `json:"home"` // as an answer to init: "github", "docs/decisions.md", "Linear, as an issue"
	Fit  string `json:"fit"`  // good, fair or poor
	Why  string `json:"why"`  // in one line

	Choice rules.Choice `json:"-"`
}

// Report is what looking came to.
type Report struct {
	Found  []Found  `json:"found"`
	Advice []Advice `json:"advice"`
}

// Seen is what the caller found out where this package cannot look.
type Seen struct {
	Remotes []string // the addresses of the Git remotes (project.GitRemotes)
	GitHub  bool     // the GitHub command-line program is on PATH
}

// tool is a tracker or a wiki that can be recognised.
type tool struct {
	name  string // as people call it
	word  string // in the name of a connector, or in the words of an answer
	hosts []string
	class *Offer
	item  string // what an item becomes there
}

var tools = []tool{
	{"Linear", "linear", []string{"linear.app"}, &Tracker, "an issue"},
	{"Jira", "jira", nil, &Tracker, "an issue"},
	{"Jira", "atlassian", []string{"atlassian.net", "atlassian.com"}, &Tracker, "an issue"},
	{"GitLab", "gitlab", []string{"gitlab.com"}, &Tracker, "an issue"},
	{"Asana", "asana", []string{"asana.com"}, &Tracker, "a task"},
	{"Trello", "trello", []string{"trello.com"}, &Tracker, "a card"},
	{"ClickUp", "clickup", []string{"clickup.com"}, &Tracker, "a task"},
	{"Shortcut", "shortcut", []string{"shortcut.com"}, &Tracker, "a story"},
	{"YouTrack", "youtrack", []string{"youtrack.cloud"}, &Tracker, "an issue"},
	{"Azure DevOps", "azure-devops", []string{"dev.azure.com"}, &Tracker, "a work item"},
	{"Notion", "notion", []string{"notion.com", "notion.so"}, &Wiki, "a page"},
	{"Confluence", "confluence", nil, &Wiki, "a page"},
}

// Class returns the class of the home that was chosen, when it is known: a tool named in
// words is known by its name.
func Class(c rules.Choice) (Offer, bool) {
	switch c.Home {
	case rules.HomeGitHub:
		return Tracker, true
	case rules.HomeMarkdown:
		return File, true
	case rules.HomeAgent:
		words := words(c.Place)
		if strings.Contains(words, "-github-") {
			return Tracker, true
		}
		for _, t := range tools {
			if t.word != "atlassian" && strings.Contains(words, "-"+t.word+"-") {
				return *t.class, true
			}
		}
	}
	return Offer{}, false
}

// words lists the words of a text between hyphens: "-linear-team-web-".
func words(s string) string {
	return "-" + strings.Trim(notWord.ReplaceAllString(strings.ToLower(s), "-"), "-") + "-"
}

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

// candidate is a home that is there, with what it offers.
type candidate struct {
	choice rules.Choice // without its kind
	offer  Offer
}

// Look finds what the project in dir uses, and advises a home for each of the kinds.
func Look(dir string, seen Seen, kinds []string) Report {
	r := Report{Found: []Found{}, Advice: []Advice{}}
	var trackers, wikis []candidate // in the order they are preferred
	byAgent := func(t tool) candidate {
		return candidate{rules.Choice{Home: rules.HomeAgent, Place: t.name + ", as " + t.item}, *t.class}
	}

	// A connector was set up for this project by hand, so it comes before the host of the
	// repository, which says where the code is and not where the work is tracked.
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer root.Close()
		known := map[string]bool{}
		for _, file := range connectorFiles {
			for _, t := range file.tools(root) {
				if known[t.name] {
					continue
				}
				known[t.name] = true
				r.Found = append(r.Found, Found{What: "a connector for " + t.name, Where: file.path})
				if t.class == &Wiki {
					wikis = append(wikis, byAgent(t))
				} else {
					trackers = append(trackers, byAgent(t))
				}
			}
		}
	}

	github := false
	for _, host := range hosts(seen.Remotes) {
		r.Found = append(r.Found, Found{What: "a Git remote on " + host})
		if host == "github.com" {
			github = true
			trackers = append(trackers, candidate{rules.Choice{Home: rules.HomeGitHub}, Tracker})
			continue
		}
		for _, t := range tools {
			if t.name == "GitLab" && strings.Contains(words(host), "-gitlab-") || t.hasHost(host) {
				trackers = append(trackers, byAgent(t))
				break
			}
		}
	}
	if github && seen.GitHub {
		r.Found = append(r.Found, Found{What: "the GitHub command-line program (gh)"})
	}

	files := map[string]candidate{}
	if root != nil {
		for _, kind := range []string{"task", "idea", "decision"} {
			c, at, ok := ownFile(root, kind)
			if ok {
				files[kind] = c
				r.Found = append(r.Found, Found{What: at})
			}
		}
	}

	for _, kind := range kinds {
		if _, ok := needs[kind]; !ok {
			continue // what it needs is the repository's to know
		}
		var best Advice
		bestGrade := Poor - 1
		consider := func(c candidate) {
			g, why, _ := Match(kind, c.offer)
			if g <= bestGrade {
				return // of two that are as good, the first
			}
			if c.choice.Home == rules.HomeGitHub && !seen.GitHub {
				why += "; it takes the GitHub command-line program (gh), which is not on PATH"
			}
			c.choice.Kind = kind
			best, bestGrade = Advice{Kind: kind, Home: c.choice.Answer(), Fit: g.String(), Why: why, Choice: c.choice}, g
		}
		// What the project has made for the kind is preferred to what tq would make.
		if c, ok := files[kind]; ok {
			consider(c)
		}
		for _, c := range append(append([]candidate{}, trackers...), wikis...) {
			// A tool that suits the kind badly is no better than a file, which tq writes itself.
			if g, _, _ := Match(kind, c.offer); g > Poor {
				consider(c)
			}
		}
		fallback, _ := rules.ParseChoice("", kind, "files")
		consider(candidate{fallback, File})
		if kind == "fact" && best.Choice.Home == rules.HomeMarkdown {
			best.Why = "in the doc on its subject, named when it is sorted: " + best.Why
		}
		r.Advice = append(r.Advice, best)
	}
	return r
}

func (t tool) hasHost(host string) bool {
	for _, h := range t.hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// ownFiles are the names under which projects keep items of a kind, as they are looked for.
// A name with a slash at its end is a folder with one file for each.
var ownFiles = map[string][]string{
	"task":     {"docs/tasks.md", "TASKS.md", "TODO.md"},
	"idea":     {"docs/ideas.md", "IDEAS.md"},
	"decision": {"docs/adr/", "docs/adrs/", "docs/decisions/", "docs/architecture/decisions/", "doc/adr/", "adr/", "docs/decisions.md", "DECISIONS.md"},
}

// ownFile finds the file or the folder in which the project keeps items of a kind.
func ownFile(root *os.Root, kind string) (candidate, string, bool) {
	for _, name := range ownFiles[kind] {
		clean, folder := strings.CutSuffix(name, "/")
		// The name is taken from the directory: a file system that ignores case would
		// answer to either spelling.
		real, isDir := entry(root, clean)
		switch {
		case real == "" || isDir != folder:
		case folder:
			return candidate{rules.Choice{Home: rules.HomeAgent, Place: real + ", one file for each " + kind}, Folder}, real, true
		default:
			return candidate{rules.Choice{Home: rules.HomeMarkdown, Path: real}, File}, real, true
		}
	}
	return candidate{}, "", false
}

// entry finds a name below the root whatever its case, and returns it as looked for, with
// its last part as it is spelt there. Links are not followed.
func entry(root *os.Root, name string) (real string, isDir bool) {
	dir, base := path.Split(name)
	at := strings.TrimSuffix(dir, "/")
	if at == "" {
		at = "."
	}
	if info, err := root.Lstat(at); err != nil || !info.IsDir() {
		return "", false
	}
	d, err := root.Open(at)
	if err != nil {
		return "", false
	}
	defer d.Close()
	entries, err := d.ReadDir(maxEntries)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", false
	}
	for _, e := range entries {
		// EqualFold also takes letters outside ASCII for each other; the length tells.
		if len(e.Name()) == len(base) && strings.EqualFold(e.Name(), base) && (e.IsDir() || e.Type().IsRegular()) {
			return dir + e.Name(), e.IsDir()
		}
	}
	return "", false
}

const (
	maxEntries = 5000     // of a directory that is looked through
	maxFile    = 1 << 20  // of a settings file
	maxTOML    = 32 << 10 // of one in TOML: what the parser spends grows faster than the text
)

// connectorFile is a file in which a project keeps the connectors of its agents.
type connectorFile struct {
	path string
	keys []string // the tables that hold the connectors, by name
	toml bool
}

var connectorFiles = []connectorFile{
	{path: ".mcp.json", keys: []string{"mcpServers"}},
	{path: ".cursor/mcp.json", keys: []string{"mcpServers"}},
	{path: ".vscode/mcp.json", keys: []string{"servers"}},
	{path: ".codex/config.toml", keys: []string{"mcp_servers"}, toml: true},
}

// tools returns the known tools that the file has a connector for. Of a connector only its
// name and the host of its address are looked at; the rest, which can hold keys, is not kept.
func (f connectorFile) tools(root *os.Root) []tool {
	data, ok := read(root, f.path)
	if !ok || f.toml && len(data) > maxTOML {
		return nil
	}
	type connector struct {
		URL string `json:"url" toml:"url"`
	}
	servers := map[string]connector{}
	if f.toml {
		var doc struct {
			Servers map[string]connector `toml:"mcp_servers"`
		}
		if _, err := toml.Decode(string(data), &doc); err != nil {
			return nil
		}
		servers = doc.Servers
	} else {
		var doc map[string]json.RawMessage
		if json.Unmarshal(data, &doc) != nil {
			return nil
		}
		for _, key := range f.keys {
			var some map[string]json.RawMessage
			if json.Unmarshal(doc[key], &some) != nil {
				continue
			}
			for name, raw := range some {
				var c connector
				json.Unmarshal(raw, &c) // one that is no object still has its name
				servers[name] = c
			}
		}
	}
	var out []tool
	for _, t := range tools { // in the order of the table, whatever that of the file
		for name, c := range servers {
			host := ""
			if u, err := url.Parse(c.URL); err == nil {
				host = strings.ToLower(u.Hostname())
			}
			if strings.Contains(words(name), "-"+t.word+"-") || t.hasHost(host) {
				out = append(out, t)
				if t.word == "atlassian" { // one connector for both of its tools
					out = append(out, tool{name: "Confluence", class: &Wiki, item: "a page"})
				}
				break
			}
		}
	}
	return out
}

// read returns a regular file below the root that is not too large.
func read(root *os.Root, name string) ([]byte, bool) {
	info, err := root.Stat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, false
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	if info, err = f.Stat(); err != nil || info.Mode()&fs.ModeType != 0 {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	return data, err == nil && len(data) <= maxFile
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// hosts returns the hosts of Git addresses, each once. An address can hold a password, so
// nothing else of it is used. A name without a dot is an alias of somebody's own ssh
// settings and says nothing.
func hosts(remotes []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range remotes {
		host := ""
		if strings.Contains(r, "://") {
			if u, err := url.Parse(r); err == nil && u.Scheme != "file" {
				host = u.Hostname()
			}
		} else if at, _, ok := strings.Cut(r, ":"); ok && !strings.ContainsAny(at, `/\`) {
			host = at[strings.LastIndex(at, "@")+1:] // git@host:owner/name
		}
		switch host = strings.ToLower(host); host {
		case "ssh.github.com", "www.github.com":
			host = "github.com"
		}
		if len(host) <= 100 && hostName.MatchString(host) && !seen[host] {
			seen[host] = true
			out = append(out, host)
		}
	}
	return out
}

// OnGitHub says whether one of the remotes is on github.com, and names the host of the first
// one that is known.
func OnGitHub(remotes []string) (on bool, host string) {
	for _, h := range hosts(remotes) {
		if h == "github.com" {
			return true, h
		}
		if host == "" {
			host = h
		}
	}
	return false, host
}
