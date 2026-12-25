// Package homes is the one list of the homes that Bycatch knows. Every other package learns of a
// home from here: the rules file which keys it can have, init how to recognise and advise it,
// sort how to send to it, and the import test what it may start. How to add one is in DESIGN
// section 11, "How to add a home".
//
// The list holds the adapters themselves, and still nothing that reads it can start a process
// or reach the network: an adapter that works through a program is handed the means to run it
// (home.Runner), which only the command line has.
package homes

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/github"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
)

// Home is one entry: a tool or a place where items go.
type Home struct {
	Name  string // as people call it
	Offer Offer  // what it offers: a class, or answers of its own
	Item  string // what an item becomes there: "an issue"; empty where Adapter or Place says it

	// How it is recognised: Words in the words of a person who names it, Connectors in the
	// name of a connector of the project, Hosts and HostWord in an address.
	Words      []string
	With       []string // for a part of a tool: words of which one has to be there as well
	Connectors []string
	Hosts      []string
	HostWord   string // a word in the name of a host that a company runs itself

	// Files are the usual names of files, or of folders with a slash at the end, in which a
	// project keeps items of a kind here. Place says where an item goes in one that was
	// found, when the agent puts it there: {path} and {kind} are filled in.
	Files map[string][]string
	Place string

	// Tried says that real notes reached it in a test of ours, and were read back there. The advice of
	// `homes` offers no other.
	Tried bool

	// Always says that every project has it: it is advised where nothing better is found.
	Always bool

	// Adapter is set when Bycatch sends there by itself. Every other home is reached by the agent,
	// with its own tools.
	Adapter *home.Adapter
}

// Example is an answer that names a tool in words, for help texts and messages.
const Example = "Linear, team Web"

// list is the list, in the order in which two homes that suit equally well are preferred.
var list = []Home{
	{Name: "GitHub Issues", Offer: Tracker, Words: []string{"github"}, Hosts: []string{github.Host}, Tried: true, Adapter: github.Adapter},
	{Name: "a folder in the repository", Offer: Folder, Tried: true, Place: "{path}, one file for each {kind}",
		Files: map[string][]string{"decision": {"docs/adr/", "docs/adrs/", "docs/decisions/", "docs/architecture/decisions/", "doc/adr/", "adr/"}}},
	{Name: "files in the repository", Offer: Folder, Tried: true, Always: true, Adapter: markdown.Adapter,
		Files: map[string][]string{
			"task":     {"docs/tasks.md", "TASKS.md", "TODO.md"},
			"idea":     {"docs/ideas.md", "IDEAS.md"},
			"decision": {"docs/decisions.md", "DECISIONS.md"},
		}},

	tried(tool("Linear", Tracker, "an issue", "linear", "linear.app")),
	{Name: "Jira", Offer: Tracker, Item: "an issue", Tried: true, Words: []string{"jira"}, Connectors: []string{"jira", "atlassian"}, Hosts: []string{"atlassian.net", "atlassian.com"}},
	{Name: "GitLab", Offer: Tracker, Item: "an issue", Words: []string{"gitlab"}, Connectors: []string{"gitlab"}, Hosts: []string{"gitlab.com"}, HostWord: "gitlab"},
	tool("Asana", Tracker, "a task", "asana", "asana.com"),
	tool("Trello", Tracker, "a card", "trello", "trello.com"),
	tool("ClickUp", Tracker, "a task", "clickup", "clickup.com"),
	tool("Shortcut", Tracker, "a story", "shortcut", "shortcut.com"),
	tool("YouTrack", Tracker, "an issue", "youtrack", "youtrack.cloud"),
	tool("Azure DevOps", Tracker, "a work item", "azure-devops", "dev.azure.com"),
	{Name: "Notion database", Offer: Database, Item: "an entry with a status", Tried: true, Words: []string{"notion"}, With: []string{"database", "databases", "db", "board"},
		Connectors: []string{"notion"}, Hosts: []string{"notion.com", "notion.so"}},
	tried(tool("Notion", Wiki, "a page", "notion", "notion.com", "notion.so")),
	{Name: "Confluence", Offer: Wiki, Item: "a page", Words: []string{"confluence"}, Connectors: []string{"confluence", "atlassian"}, Hosts: []string{"atlassian.net", "atlassian.com"}},
}

// tool is a tool that the agent reaches, with one word for it.
func tool(name string, offer Offer, item, word string, hosts ...string) Home {
	return Home{Name: name, Offer: offer, Item: item, Words: []string{word}, Connectors: []string{word}, Hosts: hosts}
}

func tried(h Home) Home {
	h.Tried = true
	return h
}

// All returns the list.
func All() []Home { return slices.Clone(list) }

// Extend adds a home at the end and returns what takes it out again. It is for tests, which
// show with it that an entry is all it takes; what ships is in the list above.
func Extend(h Home) (undo func()) {
	before := list
	list = append(slices.Clone(list), h)
	return func() { list = before }
}

// Adapters returns the adapters, in the order of the list.
func Adapters() []*home.Adapter {
	var out []*home.Adapter
	for _, h := range list {
		if h.Adapter != nil {
			out = append(out, h.Adapter)
		}
	}
	return out
}

// ByKey returns the home that the rules file calls key, when Bycatch sends there by itself.
func ByKey(key string) (Home, bool) {
	for _, h := range list {
		if h.Adapter != nil && h.Adapter.Key == key {
			return h, true
		}
	}
	return Home{}, false
}

// Named returns the first home that a text in words names, whatever else it says. A part of a
// tool stands before the tool in the list.
func Named(text string) (Home, bool) {
	words := words(text)
	for _, h := range list {
		if has(words, h.Words) && (h.With == nil || has(words, h.With)) {
			return h, true
		}
	}
	return Home{}, false
}

// Connects reports whether a connector of the project leads to the home, by its name or by the
// host of its address.
func (h Home) Connects(name, host string) bool {
	return h.Connectors != nil && (has(words(name), h.Connectors) || h.onHost(host))
}

// On reports whether a host is the home's.
func (h Home) On(host string) bool {
	return h.HostWord != "" && has(words(host), []string{h.HostWord}) || h.onHost(host)
}

func (h Home) onHost(host string) bool {
	for _, own := range h.Hosts {
		if host == own || strings.HasSuffix(host, "."+own) {
			return true
		}
	}
	return false
}

// At is where an item of a kind goes in a home that the agent reaches, in words. found is the
// folder that was found, for an entry with a Place.
func (h Home) At(kind, found string) string {
	if h.Place != "" {
		return strings.NewReplacer("{path}", found, "{kind}", kind).Replace(h.Place)
	}
	return h.Name + ", as " + h.Item
}

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

// words lists the words of a text between hyphens: "-linear-team-web-".
func words(s string) string {
	return "-" + strings.Trim(notWord.ReplaceAllString(strings.ToLower(s), "-"), "-") + "-"
}

func has(words string, any []string) bool {
	return slices.ContainsFunc(any, func(w string) bool { return strings.Contains(words, "-"+w+"-") })
}

var hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Hosts returns the hosts of Git addresses, each once. An address can hold a password, so
// nothing else of it is used. A name without a dot is an alias of somebody's own ssh
// settings and says nothing.
func Hosts(remotes []string) []string {
	var out []string
	for _, r := range remotes {
		host := ""
		if strings.Contains(r, "://") {
			if u, err := url.Parse(r); err == nil && u.Scheme != "file" {
				host = u.Hostname()
			}
		} else if at, _, ok := strings.Cut(r, ":"); ok && !strings.ContainsAny(at, `/\`) {
			host = at[strings.LastIndex(at, "@")+1:] // git@host:owner/name
		}
		host = strings.ToLower(host)
		// The two other names under which a well-known host answers.
		if bare, ok := strings.CutPrefix(host, "www."); ok || strings.HasPrefix(host, "ssh.") {
			if !ok {
				bare = strings.TrimPrefix(host, "ssh.")
			}
			if slices.ContainsFunc(list, func(h Home) bool { return h.Adapter != nil && slices.Contains(h.Hosts, bare) }) {
				host = bare
			}
		}
		if len(host) <= 100 && hostName.MatchString(host) && !slices.Contains(out, host) {
			out = append(out, host)
		}
	}
	return out
}
