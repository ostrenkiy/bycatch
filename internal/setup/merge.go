package setup

import (
	"bytes"
	"errors"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/brand"
)

// What init puts into the settings files it shares with other writers, and how it finds
// its own entries again. Nothing in those files marks an entry as ours except its text:
// a hook is ours when its command is one of the commands below, a list entry when it is
// one of the strings below. Codex rejects a hooks file that has any top-level key it does
// not know, so a marker key was never an option.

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

func harnessHooks(h Harness) []hookEntry {
	return []hookEntry{
		{eventStart, hookCommand(hookStart, h), startTimeout},
		{eventEnd, hookCommand(hookEnd, h), h.endTimeout()},
	}
}

// allowRule lets Claude Code run the command without asking each time.
func allowRule() string { return "Bash(" + brand.Name + " *)" }

// sandboxDataDirs are the default data directory on macOS and on Linux. The settings
// file is committed and read by everyone who clones the repository, so it names both and
// spells them with ~ instead of one person's home.
func sandboxDataDirs() []string {
	return []string{
		"~/Library/Application Support/" + brand.DataDirName(),
		"~/.local/share/" + brand.DataDirName(),
	}
}

var (
	allowPath      = []string{"permissions", "allow"}
	allowWritePath = []string{"sandbox", "filesystem", "allowWrite"}
)

func allowEntries() []listEntry {
	out := []listEntry{{allowPath, allowRule()}}
	for _, dir := range sandboxDataDirs() {
		out = append(out, listEntry{allowWritePath, dir})
	}
	return out
}

// claudeEntries is what .claude/settings.json gets.
func claudeEntries(allow bool) entries {
	e := entries{hooks: harnessHooks(Claude)}
	if allow {
		e.lists = allowEntries()
	}
	return e
}

// codexEntries is what .codex/hooks.json gets. Only hooks: that file takes nothing else.
func codexEntries() entries { return entries{hooks: harnessHooks(Codex)} }

// everything is all that init may ever have put into a settings file, for any harness.
// Removal looks for all of it in every file: Codex can import a Claude Code setup, which
// copies the Claude Code hooks into the Codex file, and those copies are ours too.
func everything() entries {
	e := entries{lists: allowEntries()}
	for _, h := range allHarnesses {
		e.hooks = append(e.hooks, harnessHooks(h)...)
	}
	return e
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
		ok, err := d.ensure([]string{"hooks", h.event}, func(g *jsonNode) bool { return handlerIn(g, h.command) != nil }, h.group())
		if err != nil {
			return nil, false, err
		}
		added = added || ok
	}
	for _, l := range e.lists {
		ok, err := d.ensure(l.path, func(n *jsonNode) bool { return n.kind == jsonString && n.text == l.value }, l.value)
		if err != nil {
			return nil, false, err
		}
		added = added || ok
	}
	return d.src, added, nil
}

// handlerIn returns the handler of a matcher group that runs command, or nil.
func handlerIn(group *jsonNode, command string) *jsonNode {
	if group.kind != jsonObject {
		return nil
	}
	handlers, err := group.find("hooks")
	if err != nil || handlers == nil || handlers.kind != jsonArray {
		return nil
	}
	for _, h := range handlers.kids {
		if h.kind != jsonObject {
			continue
		}
		if c, err := h.find("command"); err == nil && c != nil && c.kind == jsonString && c.text == command {
			return h
		}
	}
	return nil
}

// ours returns the first value in the document that is one of the entries, or nil. For a
// handler that is alone in its matcher group it returns the group: a group with no
// handlers left does nothing, whatever matcher someone gave it.
func (d *jsonDoc) ours(e entries) *jsonNode {
	if events := d.at("hooks"); events != nil && events.kind == jsonObject {
		for _, groups := range events.kids {
			if groups.kind != jsonArray {
				continue
			}
			for _, group := range groups.kids {
				for _, h := range e.hooks {
					handler := handlerIn(group, h.command)
					switch {
					case handler == nil:
					case len(handler.parent.kids) == 1:
						return group
					default:
						return handler
					}
				}
			}
		}
	}
	for _, l := range e.lists {
		list := d.at(l.path...)
		if list == nil || list.kind != jsonArray {
			continue
		}
		for _, item := range list.kids {
			if item.kind == jsonString && item.text == l.value {
				return item
			}
		}
	}
	return nil
}

// removeEntries returns src without the entries. emptied reports that the entries were
// all the file held: out is then the file with an empty top level, and a caller that
// owns the file deletes it instead of writing that.
func removeEntries(src []byte, e entries) (out []byte, removed, emptied bool, err error) {
	d, err := openJSON(src)
	if err != nil {
		return nil, false, false, err
	}
	for n := d.ours(e); n != nil; n = d.ours(e) {
		gone, err := d.drop(n)
		if err != nil {
			return nil, false, false, err
		}
		if gone {
			if err := d.splice(d.root.start+1, d.root.end-1, ""); err != nil {
				return nil, false, false, err
			}
			return d.src, true, true, nil
		}
		removed = true
	}
	return d.src, removed, false, nil
}

// holdsEntries reports whether a settings file has any of the entries. A file that cannot
// be parsed is searched as text, so that a broken file still counts as set up.
func holdsEntries(src []byte, e entries) bool {
	d, err := openJSON(src)
	if err != nil {
		return namesEntries(src, e)
	}
	return d.ours(e) != nil
}

// namesEntries reports whether the raw text of a file spells any of the entries. Hooks
// are looked for by the part of the command that survives a writer who escapes the shell
// operators around it.
func namesEntries(src []byte, e entries) bool {
	if len(e.hooks) > 0 && bytes.Contains(src, []byte(brand.Cmd("hook", "session-"))) {
		return true
	}
	for _, l := range e.lists {
		if bytes.Contains(src, []byte(l.value)) {
			return true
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

// codexConfig is what init needs to know about a project's .codex/config.toml.
type codexConfig struct {
	inline  bool  // it defines hooks of its own
	hasOurs bool  // both of our hooks are among them
	anyOurs bool  // at least one of our hooks, for any harness, is among them
	err     error // it is not valid TOML
}

// readCodexConfig looks for hooks written in the config file itself. Codex loads those as
// well as hooks.json and warns when a project uses both forms, so init does not create
// the second form next to the first.
func readCodexConfig(data []byte) codexConfig {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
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
	for _, h := range everything().hooks {
		cfg.anyOurs = cfg.anyOurs || commands[h.command]
	}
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
