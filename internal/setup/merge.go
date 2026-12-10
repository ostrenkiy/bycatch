package setup

import (
	"bytes"
	"errors"
	"sort"
	"strings"

	"github.com/ostrenkiy/tq/internal/brand"
)

// What init puts into the settings files it shares with other writers, and how it finds
// its own entries again. Nothing in those files marks an entry as ours except its text:
// a hook is ours when its command is one of the commands below, an allow rule when it is
// one of the rules below, a sandbox path when it has the form of the paths below. Codex
// rejects a hooks file that has any top-level key it does not know, so a marker key was
// never an option.
//
// The allow entries exist so that a session can use the backlog without a prompt on
// every call, and they are as narrow as that purpose (DESIGN section 9, "What is
// pre-allowed, and what is not"): the everyday commands, each by name, and write access
// to this one project's store.

// Hook timeouts, in seconds. A session waits for its start hook, so that one is short.
// The end hooks get what each harness allows: Claude Code gives all end hooks 1.5 s
// between them unless a settings file asks for more; Codex accepts at most 3 s.
const startTimeout = 10

func (h Harness) endTimeout() int {
	if h == Codex {
		return 3
	}
	return 5
}

// hookEntry is one hook handler.
type hookEntry struct {
	event   string
	command string
	timeout int
}

// group is the entry as the harnesses store it: a matcher group with one handler and no
// matcher, so it runs for every way a session can start or end.
func (h hookEntry) group() jsonFields {
	return jsonFields{{"hooks", []any{jsonFields{
		{"type", "command"},
		{"command", h.command},
		{"timeout", h.timeout},
	}}}}
}

// listEntry is one string in a list of strings, such as a permission rule.
type listEntry struct {
	path  []string
	value string
}

// entries is everything one settings file gets.
type entries struct {
	hooks []hookEntry
	lists []listEntry
}

// known is how init finds its own entries again in a settings file: the hook commands it
// writes for any harness, and for each list it adds to, the test that tells its strings
// from other people's.
type known struct {
	commands []string
	lists    []knownList
}

type knownList struct {
	path  []string
	ours  func(string) bool
	spell []string // what the raw text of a file holds when it names such a string
}

func harnessHooks(h Harness) []hookEntry {
	return []hookEntry{
		{eventStart, hookCommand(hookStart, h), startTimeout},
		{eventEnd, hookCommand(hookEnd, h), h.endTimeout()},
	}
}

// everydayCommands are the commands a session uses routinely, in the order DESIGN
// section 9 lists them. Only these run without a prompt. The others stay a person's
// decision: init rewrites project configuration, serve opens a port, digest and export
// can send the backlog off the machine; hook is run by the harness, not by a session, and
// version changes nothing.
var everydayCommands = []string{
	"prime", "add", "claim", "show", "note", "update", "done",
	"reopen", "cancel", "ask", "answer", "ready", "groom", "query",
}

// allowRule lets Claude Code run one command without asking each time. The space before
// the star keeps the rule to that command: without it, a longer word would match too.
func allowRule(command string) string { return "Bash(" + brand.Cmd(command) + " *)" }

// allowRules is one rule per everyday command.
func allowRules() []string {
	rules := make([]string, len(everydayCommands))
	for i, command := range everydayCommands {
		rules[i] = allowRule(command)
	}
	return rules
}

func isAllowRule(s string) bool {
	for _, command := range everydayCommands {
		if s == allowRule(command) {
			return true
		}
	}
	return false
}

// dataDirParents are the directories that hold the data directory by default, under the
// home directory: on macOS and on Linux.
var dataDirParents = [][]string{{"Library", "Application Support"}, {".local", "share"}}

// storeRoots are the default data directories as the settings file spells them. The file
// is committed and read by everyone who clones the repository, so it names both and
// writes ~ instead of one person's home.
func storeRoots() []string {
	roots := make([]string, len(dataDirParents))
	for i, parts := range dataDirParents {
		roots[i] = "~/" + strings.Join(parts, "/") + "/" + brand.DataDirName()
	}
	return roots
}

// storeDirs are the directories of one project's store under the default data
// directories. The sandbox is given these and never a data directory as a whole, so a
// sandboxed command in one repository cannot touch another repository's backlog.
func storeDirs(project string) []string {
	dirs := storeRoots()
	for i := range dirs {
		dirs[i] += "/" + project
	}
	return dirs
}

// isStoreDir reports whether s is the store directory of some project under a default
// data directory: what init writes into the sandbox list, for whichever project. A
// project name is one path segment by its form, so nothing deeper or shallower matches.
func isStoreDir(s string) bool {
	for _, root := range storeRoots() {
		if name, ok := strings.CutPrefix(s, root+"/"); ok && projectName.MatchString(name) {
			return true
		}
	}
	return false
}

var (
	allowPath      = []string{"permissions", "allow"}
	allowWritePath = []string{"sandbox", "filesystem", "allowWrite"}
)

// claudeEntries is what .claude/settings.json gets: the hooks and, unless they are left
// out, the allow rules and the sandbox paths of the project's store. With no project
// known there are no paths to name.
func claudeEntries(allow bool, project string) entries {
	e := entries{hooks: harnessHooks(Claude)}
	if !allow {
		return e
	}
	for _, rule := range allowRules() {
		e.lists = append(e.lists, listEntry{allowPath, rule})
	}
	if project != "" {
		for _, dir := range storeDirs(project) {
			e.lists = append(e.lists, listEntry{allowWritePath, dir})
		}
	}
	return e
}

// codexEntries is what .codex/hooks.json gets. Only hooks: that file takes nothing else.
func codexEntries() entries { return entries{hooks: harnessHooks(Codex)} }

// everything is all that init may ever have put into a settings file, for any harness
// and any project. Removal looks for all of it in every file: Codex can import a Claude
// Code setup, which copies the Claude Code hooks into the Codex file, and those copies
// are ours too. An allow rule is ours when it is exactly one of the rules above, a
// sandbox path when it is a default data directory followed by a project name; the
// project file may be gone or renamed by the time something is removed, so the name is
// not compared.
func everything() known {
	var commands, stores []string
	for _, h := range allHarnesses {
		for _, hook := range harnessHooks(h) {
			commands = append(commands, hook.command)
		}
	}
	for _, root := range storeRoots() {
		stores = append(stores, root+"/")
	}
	return known{commands: commands, lists: []knownList{
		{path: allowPath, ours: isAllowRule, spell: allowRules()},
		{path: allowWritePath, ours: isStoreDir, spell: stores},
	}}
}

// widerGrants lists the strings in a Claude Code settings file that let the command do
// more than the entries for this project do: the rule for the command as a whole and a
// data directory as a whole, which the first version of init wrote, and the store of a
// project other than this one. With no project given, none is this one's.
func widerGrants(settings []byte, project string) []string {
	d, err := openJSON(settings)
	if err != nil {
		return nil
	}
	strs := func(path []string) (out []string) {
		lists, _ := d.reach(path...)
		for _, list := range lists {
			if list.kind != jsonArray {
				continue
			}
			for _, item := range list.kids {
				if item.kind == jsonString {
					out = append(out, item.text)
				}
			}
		}
		return out
	}
	var wider []string
	for _, rule := range strs(allowPath) {
		if rule == "Bash("+brand.Name+" *)" {
			wider = append(wider, rule)
		}
	}
	mine := map[string]bool{}
	if project != "" {
		for _, dir := range storeDirs(project) {
			mine[dir] = true
		}
	}
	for _, dir := range strs(allowWritePath) {
		whole := false
		for _, root := range storeRoots() {
			whole = whole || strings.TrimSuffix(dir, "/") == root
		}
		if whole || (project != "" && isStoreDir(dir) && !mine[dir]) {
			wider = append(wider, dir)
		}
	}
	return wider
}

// events is the hooks as the object both harnesses keep under "hooks": one list of
// matcher groups per event.
func (e entries) events() jsonFields {
	var events jsonFields
	for _, h := range e.hooks {
		events = append(events, jsonField{h.event, []any{h.group()}})
	}
	return events
}

// value is the entries as one object: the content of a new file, and what a person is
// shown when a file could not be edited.
func (e entries) value() jsonFields {
	var root jsonFields
	if len(e.hooks) > 0 {
		root = append(root, jsonField{"hooks", e.events()})
	}
	for _, l := range e.lists {
		root = withListEntry(root, l.path, l.value)
	}
	return root
}

func withListEntry(obj jsonFields, path []string, value string) jsonFields {
	for i, f := range obj {
		if f.key != path[0] {
			continue
		}
		if len(path) == 1 {
			obj[i].value = append(f.value.([]any), value)
		} else {
			obj[i].value = withListEntry(f.value.(jsonFields), path[1:], value)
		}
		return obj
	}
	if len(path) == 1 {
		return append(obj, jsonField{path[0], []any{value}})
	}
	return append(obj, jsonField{path[0], withListEntry(nil, path[1:], value)})
}

// emptyJSON stands in for a settings file that does not exist yet.
var emptyJSON = []byte("{}\n")

// addEntries returns src with every entry it lacks. Entries already present are left as
// they are, whatever else their group holds.
func addEntries(src []byte, e entries) (out []byte, added bool, err error) {
	d, err := openJSON(src)
	if err != nil {
		return nil, false, err
	}
	for _, h := range e.hooks {
		has := func(group *jsonNode) (bool, error) {
			handler, doubled := handlerIn(group, h.command)
			if handler != nil && doubled != "" {
				// Whether the hook is there depends on who reads the file.
				return false, doubledKey(doubled)
			}
			return handler != nil, nil
		}
		ok, err := d.ensure([]string{"hooks", h.event}, has, h.group())
		if err != nil {
			return nil, false, err
		}
		added = added || ok
	}
	for _, l := range e.lists {
		has := func(n *jsonNode) (bool, error) { return n.kind == jsonString && n.text == l.value, nil }
		ok, err := d.ensure(l.path, has, l.value)
		if err != nil {
			return nil, false, err
		}
		added = added || ok
	}
	return d.src, added, nil
}

// handlerIn returns the handler of a matcher group that runs command, or nil. doubled
// names a key that stands twice on the way from the group to that command: "hooks" in
// the group, or "command" in the handler. Such a handler is found, so that it is not
// overlooked, but whether it runs depends on which of the two members a harness reads.
func handlerIn(group *jsonNode, command string) (handler *jsonNode, doubled string) {
	if group.kind != jsonObject {
		return nil, ""
	}
	lists := group.all("hooks")
	for _, handlers := range lists {
		if handlers.kind != jsonArray {
			continue
		}
		for _, h := range handlers.kids {
			if h.kind != jsonObject {
				continue
			}
			commands := h.all("command")
			for _, c := range commands {
				if c.kind != jsonString || c.text != command {
					continue
				}
				switch {
				case len(lists) > 1:
					return h, "hooks"
				case len(commands) > 1:
					return h, "command"
				}
				return h, ""
			}
		}
	}
	return nil, ""
}

// ours returns the first value in the document that is one of init's entries, or nil. For
// a handler that is alone in its matcher group it returns the group: a group with no
// handlers left does nothing, whatever matcher someone gave it.
//
// The search looks behind every member of a key that an object holds twice, so that
// nothing of init's is missed there. What it finds behind such a key it reports as an
// error instead of returning it: taking the entry out could empty the member and so
// change which of the two a harness reads, and that is a person's edit to make.
func (d *jsonDoc) ours(k known) (*jsonNode, error) {
	objects, twice := d.reach("hooks")
	for _, events := range objects {
		if events.kind != jsonObject {
			continue
		}
		for i, groups := range events.kids {
			if groups.kind != jsonArray {
				continue
			}
			for _, group := range groups.kids {
				for _, command := range k.commands {
					handler, inGroup := handlerIn(group, command)
					if handler == nil {
						continue
					}
					event := events.keys[i].name
					if len(events.all(event)) < 2 {
						event = ""
					}
					for _, key := range []string{twice, event, inGroup} {
						if key != "" {
							return nil, doubledKey(key)
						}
					}
					if len(handler.parent.kids) == 1 {
						return group, nil
					}
					return handler, nil
				}
			}
		}
	}
	for _, l := range k.lists {
		lists, twice := d.reach(l.path...)
		for _, list := range lists {
			if list.kind != jsonArray {
				continue
			}
			for _, item := range list.kids {
				if item.kind != jsonString || !l.ours(item.text) {
					continue
				}
				if twice != "" {
					return nil, doubledKey(twice)
				}
				return item, nil
			}
		}
	}
	return nil, nil
}

// leftError is why entries of init's stay in a file that could be read: they are in it
// for certain, so the file is reported whatever its raw text happens to spell.
type leftError struct{ err error }

func (e *leftError) Error() string { return e.err.Error() }
func (e *leftError) Unwrap() error { return e.err }

// removeWork bounds what taking entries out of one file may cost, in bytes read. Every
// entry that goes means reading the file again, which is the guard against ever writing
// one that is not JSON. A file as init leaves it holds its entries once and costs a few
// thousand bytes; one that holds them tens of thousands of times would keep a removal
// busy for an hour. Such a file is left as it is, and reported, within a second or so.
// It is a variable so that a test can reach the bound without that second.
var removeWork = 1 << 28

// errTooMany is a file that holds more of init's entries than removeWork allows for.
var errTooMany = errors.New("it holds entries of init's so many thousand times that taking them out would take too long")

// removeEntries returns src without init's entries. emptied reports that they were all
// the file held: out is then the file with an empty top level, and a caller that owns
// the file deletes it instead of writing that.
//
// A file that cannot be read fails with the reader's error, and whether anything of
// init's is in it is then anyone's guess. Once the file is read, a failure is a
// *leftError: entries were found and could not be taken out.
func removeEntries(src []byte, k known) (out []byte, removed, emptied bool, err error) {
	d, err := openJSON(src)
	if err != nil {
		return nil, false, false, err
	}
	for work := 0; ; work += len(d.src) {
		n, err := d.ours(k)
		if err != nil {
			return nil, false, false, &leftError{err}
		}
		if n == nil {
			return d.src, removed, false, nil
		}
		if work > removeWork {
			return nil, false, false, &leftError{errTooMany}
		}
		gone, err := d.drop(n)
		if err != nil {
			return nil, false, false, &leftError{err}
		}
		if gone {
			if err := d.splice(d.root.start+1, d.root.end-1, ""); err != nil {
				return nil, false, false, &leftError{err}
			}
			return d.src, true, true, nil
		}
		removed = true
	}
}

// holdsEntries reports whether a settings file has any of init's entries. A file that
// cannot be parsed is searched as text, so that a broken file still counts as set up;
// entries behind a doubled key count too, although removal leaves them to a person.
func holdsEntries(src []byte, k known) bool {
	d, err := openJSON(src)
	if err != nil {
		return namesEntries(src, k)
	}
	n, err := d.ours(k)
	return n != nil || err != nil
}

// namesEntries reports whether the raw text of a file spells any of init's entries. Hooks
// are looked for by the part of the command that survives a writer who escapes the shell
// operators around it.
func namesEntries(src []byte, k known) bool {
	if len(k.commands) > 0 && bytes.Contains(src, []byte(brand.Cmd("hook", "session-"))) {
		return true
	}
	for _, l := range k.lists {
		for _, text := range l.spell {
			if bytes.Contains(src, []byte(text)) {
				return true
			}
		}
	}
	return false
}

// describe says in a few words why a settings file could not be edited.
func describe(err error) string {
	var syntax *jsonSyntaxError
	if errors.As(err, &syntax) {
		return "it is not strict JSON (" + syntax.Error() + ")"
	}
	return err.Error()
}

// steers reports whether an environment variable decides which program runs under the
// command's name, or where that program keeps the backlog and sends it: the search path,
// the variables the program reads itself, and the two that the default data directory is
// derived from.
func steers(variable string) bool {
	switch variable {
	case "PATH", "HOME", "XDG_DATA_HOME":
		return true
	}
	return strings.HasPrefix(variable, brand.EnvPrefix())
}

// claudeEnv lists the variables that steer the command among those a Claude Code
// settings file sets for every session, in the order the file has them.
func claudeEnv(settings []byte) []string {
	d, err := openJSON(settings)
	if err != nil {
		return nil
	}
	var names []string
	seen := map[string]bool{}
	blocks, _ := d.reach("env")
	for _, block := range blocks {
		if block.kind != jsonObject {
			continue
		}
		for _, key := range block.keys {
			if steers(key.name) && !seen[key.name] {
				seen[key.name] = true
				names = append(names, key.name)
			}
		}
	}
	return names
}

// codexConfig is what init needs to know about a project's .codex/config.toml.
type codexConfig struct {
	inline  bool     // it defines hooks of its own
	hasOurs bool     // both of our hooks are among them
	anyOurs bool     // at least one of our hooks, for any harness, is among them
	env     []string // the variables it sets for the commands of a session that steer ours, sorted
	err     error    // it could not be read as TOML
}

// readCodexConfig looks for hooks written in the config file itself. Codex loads those as
// well as hooks.json and warns when a project uses both forms, so init does not create
// the second form next to the first. It also notes what the file sets in the environment
// of the commands Codex runs.
func readCodexConfig(data []byte) codexConfig {
	doc, err := decodeTOML(data)
	if err != nil {
		return codexConfig{err: err}
	}
	events, _ := doc["hooks"].(map[string]any)
	commands := map[string]bool{}
	var cfg codexConfig
	for event, groups := range events {
		// "state" is where Codex keeps its record of trusted hooks, not an event.
		if event == "state" {
			continue
		}
		for _, group := range tomlList(groups) {
			cfg.inline = true
			g, _ := group.(map[string]any)
			for _, handler := range tomlList(g["hooks"]) {
				h, _ := handler.(map[string]any)
				if c, ok := h["command"].(string); ok {
					commands[c] = true
				}
			}
		}
	}
	cfg.hasOurs = true
	for _, h := range harnessHooks(Codex) {
		cfg.hasOurs = cfg.hasOurs && commands[h.command]
	}
	for _, command := range everything().commands {
		cfg.anyOurs = cfg.anyOurs || commands[command]
	}
	policy, _ := doc["shell_environment_policy"].(map[string]any)
	set, _ := policy["set"].(map[string]any)
	for variable := range set {
		if steers(variable) {
			cfg.env = append(cfg.env, variable)
		}
	}
	sort.Strings(cfg.env)
	return cfg
}

// tomlList returns the items of a decoded TOML array, which the decoder hands over in
// one of two types depending on whether it was written as an array of tables.
func tomlList(v any) []any {
	switch v := v.(type) {
	case []any:
		return v
	case []map[string]any:
		out := make([]any, len(v))
		for i, m := range v {
			out[i] = m
		}
		return out
	}
	return nil
}
