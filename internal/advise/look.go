package advise

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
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

	// Untried are tools of the project that no real note of ours has reached, with Seen.Tried.
	Untried []string `json:"untried,omitempty"`
}

// Seen is what the caller found out where this package cannot look.
type Seen struct {
	Remotes []string                  // the addresses of the Git remotes (project.GitRemotes)
	Has     func(program string) bool // whether a program is on PATH
	Tools   []string                  // what an agent reaches with connectors of its own account, by name
	Tried   bool                      // advise only homes that real notes have reached
}

// Class returns what the home that was chosen offers, when it is known: a tool named in words
// is known by its name.
func Class(home, words string) (homes.Offer, bool) {
	h, ok := homes.ByKey(home)
	if home == rules.HomeAgent {
		h, ok = homes.Named(words)
	}
	return h.Offer, ok
}

// candidate is a home that is there. at is the folder or file that was found.
type candidate struct {
	homes.Home
	at string
}

// choice is what choosing the home comes to for a kind.
func (c candidate) choice(kind string) rules.Choice {
	if c.Adapter == nil {
		return rules.Choice{Kind: kind, Home: rules.HomeAgent, Value: c.At(kind, c.at)}
	}
	out := rules.Choice{Kind: kind, Home: c.Adapter.Key, Value: c.at}
	if c.at == "" && c.Adapter.Default != nil {
		out.Value = c.Adapter.Default(kind)
	}
	return out
}

// Look finds what the project in dir uses, and advises a home for each of the kinds.
func Look(dir string, seen Seen, kinds []string) Report {
	r := Report{Found: []Found{}, Advice: []Advice{}}
	var there []candidate // in the order they are preferred

	// A connector was set up for this project by hand, so it comes before the host of the
	// repository, which says where the code is and not where the work is tracked.
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer root.Close()
		known := map[string]bool{}
		for _, file := range connectorFiles {
			for _, h := range file.homes(root) {
				if known[h.Name] {
					continue
				}
				known[h.Name] = true
				if h.With == nil { // a connector leads to a tool, and does not say which parts it has
					r.Found = append(r.Found, Found{What: "a connector for " + h.Name, Where: file.path})
				}
				there = append(there, candidate{Home: h})
			}
		}
	}

	var programs []Found
	for _, tool := range seen.Tools {
		r.Found = append(r.Found, Found{What: tool, Where: "your agent's own connectors"})
		for _, h := range homes.All() {
			if h.Connects(tool, "") {
				there = append(there, candidate{Home: h})
			}
		}
	}
	for _, host := range homes.Hosts(seen.Remotes) {
		r.Found = append(r.Found, Found{What: "a Git remote on " + host})
		for _, h := range homes.All() {
			if h.On(host) {
				there = append(there, candidate{Home: h})
				if h.Adapter != nil && h.Adapter.Program != nil && seen.Has(h.Adapter.Program.Name) {
					programs = append(programs, Found{What: h.Adapter.Program.Called})
				}
				break
			}
		}
	}
	r.Found = append(r.Found, programs...)
	// Where the work can close an item comes first: what is there for that is a tracker. Whether
	// a wiki has a database with a status is not known, so a tracker goes before it.
	slices.SortStableFunc(there, func(a, b candidate) int {
		if a.Offer.Ends == b.Offer.Ends && a.Offer.Field != b.Offer.Field {
			if a.Offer.Field {
				return 1
			}
			return -1
		}
		return int(b.Offer.Ends) - int(a.Offer.Ends)
	})

	if seen.Tried {
		there = slices.DeleteFunc(there, func(c candidate) bool {
			if !c.Tried && !slices.Contains(r.Untried, c.Name) {
				r.Untried = append(r.Untried, c.Name)
			}
			return !c.Tried
		})
	}

	files := map[string]candidate{}
	if root != nil {
		for _, kind := range []string{"task", "idea", "decision"} {
			if c, ok := ownFile(root, kind); ok {
				files[kind] = c
				r.Found = append(r.Found, Found{What: c.at})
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
			g, why, _ := Match(kind, c.Offer)
			if g <= bestGrade {
				return // of two that are as good, the first
			}
			if a := c.Adapter; a != nil && a.Program != nil && !seen.Has(a.Program.Name) {
				why += "; it takes " + a.Program.Called + ", which is not on PATH"
			}
			choice := c.choice(kind)
			if a := c.Adapter; a != nil && a.Open != nil && choice.Value == "" {
				if open := a.Open(nil); open != "" {
					why = open + ": " + why
				}
			}
			best, bestGrade = Advice{Kind: kind, Home: choice.Answer(), Fit: g.String(), Why: why, Choice: choice}, g
		}
		// What the project has made for the kind is preferred to what Bycatch would make.
		if c, ok := files[kind]; ok {
			consider(c)
		}
		for _, c := range there {
			// A tool that suits the kind badly is no better than what every project has.
			if g, _, _ := Match(kind, c.Offer); g > Poor {
				consider(c)
			}
		}
		for _, h := range homes.All() {
			if h.Always {
				consider(candidate{Home: h})
			}
		}
		r.Advice = append(r.Advice, best)
	}
	return r
}

// ownFile finds the file or the folder in which the project keeps items of a kind.
func ownFile(root *os.Root, kind string) (candidate, bool) {
	for _, h := range homes.All() {
		for _, name := range h.Files[kind] {
			clean, folder := strings.CutSuffix(name, "/")
			// The name is taken from the directory: a file system that ignores case would
			// answer to either spelling.
			if real, isDir := entry(root, clean); real != "" && isDir == folder {
				return candidate{Home: h, at: real}, true
			}
		}
	}
	return candidate{}, false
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

// homes returns the known homes that the file has a connector for. Of a connector only its
// name and the host of its address are looked at; the rest, which can hold keys, is not kept.
func (f connectorFile) homes(root *os.Root) []homes.Home {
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
	var out []homes.Home
	seen := map[string]bool{}
	add := func(h homes.Home) {
		if !seen[h.Name] {
			seen[h.Name] = true
			out = append(out, h)
		}
	}
	for _, h := range homes.All() { // in the order of the list, whatever that of the file
		for name, c := range servers {
			host := ""
			if u, err := url.Parse(c.URL); err == nil {
				host = strings.ToLower(u.Hostname())
			}
			if h.Connects(name, host) {
				add(h)
				for _, other := range homes.All() { // one connector can lead to two homes
					if other.Connects(name, host) {
						add(other)
					}
				}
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
