package setup

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/brand"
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

// Hook timeouts, in seconds. A session waits for its start hook, so that one is short,
// and for the stop hook of the loop, which runs at the end of every turn.
// The hook on a file runs after every one that a session reads or changes, and gives up after 2 s
// by itself.
// The end hooks get what each harness allows: Claude Code gives all end hooks 1.5 s
// between them unless a settings file asks for more; Codex accepts at most 3 s.
const (
	startTimeout = 10
	stopTimeout  = 10
	fileTimeout  = 5
)

func (h Harness) endTimeout() int {
	if h == Codex {
		return 3
	}
	return 5
}

// hookEntry is one hook handler.
type hookEntry struct {
	event   string
	matcher string // which tools the event is about; empty for an event that is about none
	command string
	timeout int

	// windows, when set, is the line that takes command's place on Windows. Only Codex
	// has such a field, and needs it: it runs hooks in PowerShell there, where command,
	// a line for sh, does nothing and says nothing. Claude Code uses Git Bash.
	windows string

	// args, when set, makes the handler start command as a program with these
	// arguments and no shell in between. The plugin's hooks are written this way; the
	// entries init merges into settings files are command lines, which is the form its
	// own entries are found again by.
	args []string
}

// group is the entry as the harnesses store it: a matcher group with one handler. Without a
// matcher it runs for every way a session can start or end.
func (h hookEntry) group() jsonFields {
	handler := jsonFields{{"type", "command"}, {"command", h.command}}
	if h.windows != "" {
		handler = append(handler, jsonField{"commandWindows", h.windows})
	}
	if h.args != nil {
		list := make([]any, len(h.args))
		for i, a := range h.args {
			list[i] = a
		}
		handler = append(handler, jsonField{"args", list})
	}
	handler = append(handler, jsonField{"timeout", h.timeout})
	group := jsonFields{{"hooks", []any{handler}}}
	if h.matcher != "" {
		group = append(jsonFields{{"matcher", h.matcher}}, group...)
	}
	return group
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
		{event: eventStart, command: hookCommand(hookStart, h), timeout: startTimeout},
		{event: eventEnd, command: hookCommand(hookEnd, h), timeout: h.endTimeout()},
	}
}

// fileTools are the tools after which a session can hear of the note that fits a file. Codex reads
// files and runs tests with one and the same tool, and starts PowerShell for each hook on Windows, so
// there the hook waits for a patch.
func (h Harness) fileTools() string {
	if h == Codex {
		return "apply_patch"
	}
	return "Read|Edit|Write|NotebookEdit|Bash|PowerShell"
}

// loopHooks is harnessHooks for a repository on the loop: the same two, and between
// them the hook on a file and the stop hook. For Codex each also has its line for Windows. An entry that an
// earlier run wrote is found by its command and stays as it is: Codex ties its trust in a
// hook to the whole of it.
func loopHooks(h Harness) []hookEntry {
	hooks := harnessHooks(h)
	hooks = []hookEntry{
		hooks[0],
		{event: eventFile, matcher: h.fileTools(), command: hookCommand(hookFile, h), timeout: fileTimeout},
		{event: eventStop, command: hookCommand(hookStop, h), timeout: stopTimeout},
		hooks[1],
	}
	if h == Codex {
		for i, sub := range []string{hookStart, hookFile, hookStop, hookEnd} {
			hooks[i].windows = windowsHookCommand(sub, h)
		}
	}
	return hooks
}

// pluginHooks are the hooks of the Claude Code plugin: the four events of the loop,
// each started as the program itself with its arguments, so that no shell is needed and
// nothing depends on which shell a machine has. program is the command name, or the path
// of the program that the plugin brings.
func pluginHooks(program string) []hookEntry {
	direct := func(event, sub string, timeout int) hookEntry {
		return hookEntry{event: event, command: program, args: []string{"hook", sub, "--harness", Claude.hookName()}, timeout: timeout}
	}
	file := direct(eventFile, hookFile, fileTimeout)
	file.matcher = Claude.fileTools()
	return []hookEntry{
		direct(eventStart, hookStart, startTimeout),
		file,
		direct(eventStop, hookStop, stopTimeout),
		direct(eventEnd, hookEnd, Claude.endTimeout()),
	}
}

// everydayCommands are the commands a session uses routinely, in the order DESIGN
// section 9 lists them. Only these run without a prompt. The others stay a person's
// decision: init rewrites project configuration, serve opens a port, digest and export
// can send the backlog off the machine; hook is run by the harness, not by a session, and
// version changes nothing.
//
// sort is not among them either, although a session on the loop uses it at the end of
// every turn: `sort --send` can put an item on GitHub as an issue, which is text leaving
// the machine, and what leaves the machine unasked is for the person to say. A person
// who wants sessions to sort without a prompt allows it in settings of their own, and
// init tells them how (nextAfterInstall); it writes no such rule for everybody who
// opens the repository.
var everydayCommands = []string{
	"prime", "add", "claim", "show", "note", "update", "done",
	"reopen", "cancel", "ask", "answer", "ready", "groom", "query", "check",
}

// allowRule lets Claude Code run one command without asking each time. The space before
// the star keeps the rule to that command: without it, a longer word would match too.
func allowRule(command string) string { return "Bash(" + brand.Cmd(command) + " *)" }

// powerShellRules are rules for the PowerShell tool of Claude Code, which it prefers on Windows. A
// rule for Bash says nothing there. The shape is the same, and so are the commands.
func powerShellRules(rules []string) []string {
	out := make([]string, len(rules))
	for i, rule := range rules {
		out[i] = "PowerShell" + strings.TrimPrefix(rule, "Bash")
	}
	return out
}

// loopRules is what runs without a prompt where the loop is: the everyday commands and the forms of
// sort that send nothing, in both shells. The settings of a repository are for everybody who opens
// it, so they name both on every system.
func loopRules() []string {
	rules := append(allowRules(), sortRules()...)
	return append(rules, powerShellRules(rules)...)
}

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

// allStoreRoots is storeRoots and the same directories under the product's former name, where
// stores can still lie.
func allStoreRoots() []string {
	roots := storeRoots()
	for _, parts := range dataDirParents {
		roots = append(roots, "~/"+strings.Join(parts, "/")+"/"+brand.Former)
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
	for _, root := range allStoreRoots() {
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

// onLoop is the entries of a repository on the loop: the same, with its own two hooks
// among them, and in Claude Code with the rules of the loop (loopRules). Without the forms of sort
// among those the end of a turn brought up a prompt.
func (e entries) onLoop(h Harness) entries {
	e.hooks = loopHooks(h)
	if h == Claude && len(e.lists) > 0 {
		var lists []listEntry
		for _, rule := range loopRules() {
			lists = append(lists, listEntry{allowPath, rule})
		}
		for _, l := range e.lists {
			if !slices.Equal(l.path, allowPath) {
				lists = append(lists, l)
			}
		}
		e.lists = lists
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
		// The hooks of the loop are the others and two more, so this is all of them.
		for _, hook := range loopHooks(h) {
			commands = append(commands, hook.command, formerly(hook.command))
		}
	}
	for _, root := range allStoreRoots() {
		stores = append(stores, root+"/")
	}
	return known{commands: commands, lists: []knownList{
		{path: allowPath, ours: func(s string) bool { return isAllowRule(s) || isFormerAllowRule(s) || slices.Contains(loopRules(), s) },
			spell: slices.Concat(loopRules(), formerEntries(true).lists[0].spell)},
		{path: allowWritePath, ours: isStoreDir, spell: stores},
	}}
}

// widerGrants lists the strings in a Claude Code settings file that let the command do
// more than the entries for this project do: a rule for the command as a whole and a
// data directory as a whole, which the first version of init wrote, and the store of a
// project other than this one. With no project given, none is this one's.
//
// A grant can be spelt in more ways than one, and a repository that wants one to pass
// unnoticed would pick another spelling, so the strings are read for what they cover
// (wholeCommand, beyondStore) and not compared with the ones init once wrote. That
// reading knows the spellings below and no more: it is a help to whoever reads the
// report, not a review of the settings file.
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
		if wholeCommand(rule) || coversPersonCommand(rule) {
			wider = append(wider, rule)
		}
	}
	for _, dir := range strs(allowWritePath) {
		if beyondStore(dir, project) {
			wider = append(wider, dir)
		}
	}
	return wider
}

// wholeCommand reports whether an allow rule lets the command run with whatever follows
// its name, and so every subcommand: `Bash(bycatch *)`, the same in the older spelling
// `Bash(bycatch:*)`, without the space, and the rules that cover every command there is. A
// rule for one subcommand is not meant, whichever it is: a person wrote it for that one.
func wholeCommand(rule string) bool {
	if rule == "Bash" || rule == "PowerShell" {
		return true
	}
	pattern, ok := shellPattern(rule)
	if !ok {
		return false
	}
	star := strings.IndexByte(pattern, '*')
	if star < 0 {
		return false
	}
	// Everything up to the first star is the start of the command line, and nothing but
	// stars follows.
	return strings.HasPrefix(brand.Name+" ", pattern[:star]) && strings.Trim(pattern[star:], "* ") == ""
}

// personCommands are the commands besides `sort` that init leaves out of the allow rules
// because of what they do (everydayCommands says what that is). `sort` has a remark of its
// own (allowsSort).
var personCommands = []string{"init", "setup", "serve", "digest", "export", "hook"}

// coversPersonCommand reports whether an allow rule lets one of the personCommands run
// without spelling it out: `Bash(bycatch se*)`, or `Bash(bycatch * --json)`. Like allowsSort it
// judges a pattern by what stands before its first star.
func coversPersonCommand(rule string) bool {
	pattern, ok := shellPattern(rule)
	if !ok {
		return false
	}
	fixed, _, star := strings.Cut(pattern, "*")
	start, named := strings.CutPrefix(fixed, brand.Name+" ")
	if !star || !named {
		return false
	}
	for _, command := range personCommands {
		if command != start && strings.HasPrefix(command, start) {
			return true
		}
	}
	return false
}

// shellPattern is the command pattern of an allow rule for Bash or PowerShell, with the older spelling
// `name:*` written as `name *`.
func shellPattern(rule string) (pattern string, ok bool) {
	pattern, ok = strings.CutPrefix(rule, "Bash(")
	if !ok {
		// PowerShell takes no notice of case.
		pattern, ok = strings.CutPrefix(rule, "PowerShell(")
		pattern = strings.ToLower(pattern)
	}
	if !ok || !strings.HasSuffix(pattern, ")") {
		return "", false
	}
	pattern = strings.TrimSpace(strings.TrimSuffix(pattern, ")"))
	if head, ok := strings.CutSuffix(pattern, ":*"); ok {
		pattern = head + " *"
	}
	return pattern, true
}

// allowsSort reports whether an allow rule lets `sort` run with arguments nobody has
// seen: `Bash(bycatch sort *)`, the same in its other spellings, and a pattern that covers
// it among other commands, such as `Bash(bycatch s*)`. A rule for the command as a whole
// covers it too, and is wholeCommand's to name. A rule without a star is one command
// line that a person read before they allowed it, and is not meant.
//
// init writes no rule for `sort` as a whole, because `sort --send` can put an item on GitHub: what
// leaves the machine unasked is for each person to allow in settings of their own. A
// rule in the repository's shared settings allows it for everyone who opens the
// repository, so init names it (sortNote), as it names the grants that are wider than
// its own. Like that reading, this one is a help to whoever reads the report, not a
// review of the settings file.
func allowsSort(rule string) bool {
	if wholeCommand(rule) {
		return false
	}
	pattern, ok := shellPattern(rule)
	if !ok {
		return false
	}
	star := strings.IndexByte(pattern, '*')
	if star < 0 {
		return false
	}
	// What stands before the first star is the start of the command line: the rule
	// covers `sort` when that start leads into `<name> sort ` or goes on from it.
	fixed, sort := pattern[:star], brand.Cmd("sort")+" "
	return strings.HasPrefix(sort, fixed) || strings.HasPrefix(fixed, sort)
}

// sortGrants lists the allow rules of a Claude Code settings file that let `sort` run
// without a prompt (allowsSort), other than the rules of init itself.
func sortGrants(settings []byte) []string {
	d, err := openJSON(settings)
	if err != nil {
		return nil
	}
	var grants []string
	lists, _ := d.reach(allowPath...)
	for _, list := range lists {
		if list.kind != jsonArray {
			continue
		}
		for _, item := range list.kids {
			if item.kind == jsonString && allowsSort(item.text) && !slices.Contains(loopRules(), item.text) {
				grants = append(grants, item.text)
			}
		}
	}
	return grants
}

// beyondStore reports whether a path of the sandbox list lets a command write more of a
// default data directory than this project's store: the directory itself or one above
// it, the store of another project, or a pattern that can match either. With no project
// given, a path inside some project's store is taken for this one's.
//
// A project name is lower case by its form, but a file system that ignores case finds
// the store under any spelling, so names are compared in lower case.
func beyondStore(dir, project string) bool {
	p := sandboxPath(dir)
	// A pattern is judged by its part before the first wildcard.
	fixed, pattern := p, false
	if i := strings.IndexAny(p, "*?[{"); i >= 0 {
		fixed, pattern = p[:i], true
	}
	for _, root := range allStoreRoots() {
		rest, inside := strings.CutPrefix(fixed, root+"/")
		if !inside {
			above := fixed == root || strings.HasPrefix(root, fixed+"/")
			if above || pattern && strings.HasPrefix(root, fixed) {
				return true
			}
			continue
		}
		name, _, whole := strings.Cut(rest, "/")
		if pattern && !whole {
			return true // the wildcard stands where the project's name does
		}
		name = strings.ToLower(name)
		if project != "" && name != project && projectName.MatchString(name) {
			return true
		}
	}
	return false
}

// sandboxPath spells a path of the sandbox list the way storeRoots spells the data
// directories: without "." and "..", doubled or trailing slashes, and from ~ when it lies
// in the home directory of whoever runs init or holds that directory.
func sandboxPath(dir string) string {
	abs := path.IsAbs(dir)
	if !abs && filepath.IsAbs(dir) {
		// A Windows path starts with its drive and may be spelt with either separator;
		// with forward slashes it compares with the home directory below.
		dir, abs = filepath.ToSlash(dir), true
	}
	p := path.Clean(dir)
	home, err := os.UserHomeDir()
	if err != nil || home == "" || !abs {
		return p
	}
	home = path.Clean(filepath.ToSlash(home))
	switch rest, inside := strings.CutPrefix(p, home+"/"); {
	case inside:
		return "~/" + rest
	case p == home || p == "/" || strings.HasPrefix(home, p+"/"):
		return "~"
	}
	return p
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

// each finds init's entries in the document and hands them to yield, until yield says
// that it has seen enough. An entry is the value to take out: a string of a list, a hook
// handler, or the handler's matcher group when the group holds no other handler, since a
// group with no handlers left does nothing, whatever matcher someone gave it.
//
// The search looks behind every member of a key that an object holds twice, so that
// nothing of init's is missed there. What it finds behind such a key comes with the key's
// name: taking the entry out could empty the member and so change which of the two a
// harness reads, and that is a person's edit to make.
func (d *jsonDoc) each(k known, yield func(n *jsonNode, doubled string) (more bool)) {
	commands := map[string]bool{}
	for _, command := range k.commands {
		commands[command] = true
	}
	objects, twice := d.reach("hooks")
	for _, events := range objects {
		if events.kind != jsonObject || len(commands) == 0 {
			continue
		}
		times := map[string]int{}
		for _, key := range events.keys {
			times[key.name]++
		}
		for i, groups := range events.kids {
			if groups.kind != jsonArray {
				continue
			}
			event := ""
			if name := events.keys[i].name; times[name] > 1 {
				event = name
			}
			for _, group := range groups.kids {
				handlers, inGroup := handlersIn(group, commands)
				if len(handlers) == 0 {
					continue
				}
				doubled := twice
				if doubled == "" {
					doubled = event
				}
				if doubled == "" {
					doubled = inGroup
				}
				switch {
				case doubled != "":
					handlers = handlers[:1]
				case len(handlers) == len(handlers[0].parent.kids):
					handlers = []*jsonNode{group}
				}
				for _, n := range handlers {
					if !yield(n, doubled) {
						return
					}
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
				if item.kind == jsonString && l.ours(item.text) && !yield(item, twice) {
					return
				}
			}
		}
	}
}

// handlersIn returns the handlers of a matcher group that run one of the commands.
// doubled names a key that stands twice on the way from the group to such a command, as
// handlerIn does.
func handlersIn(group *jsonNode, commands map[string]bool) (found []*jsonNode, doubled string) {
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
			named := h.all("command")
			for _, c := range named {
				if c.kind != jsonString || !commands[c.text] {
					continue
				}
				found = append(found, h)
				if doubled == "" && len(named) > 1 {
					doubled = "command"
				}
				break
			}
		}
	}
	if len(found) > 0 && len(lists) > 1 {
		doubled = "hooks"
	}
	return found, doubled
}

// ours returns the first value in the document that is one of init's entries, or nil. An
// entry behind a key that stands twice is reported as an error instead (each).
func (d *jsonDoc) ours(k known) (found *jsonNode, err error) {
	d.each(k, func(n *jsonNode, doubled string) bool {
		if doubled != "" {
			err = doubledKey(doubled)
		} else {
			found = n
		}
		return false
	})
	return found, err
}

// leftError is why entries of init's stay in a file that could be read: they are in it
// for certain, so the file is reported whatever its raw text happens to spell.
type leftError struct{ err error }

func (e *leftError) Error() string { return e.err.Error() }
func (e *leftError) Unwrap() error { return e.err }

// removeEntries returns src without init's entries. emptied reports that they were all
// the file held: out is then the file with an empty top level, and a caller that owns
// the file deletes it instead of writing that.
//
// A file that cannot be read fails with the reader's error, and whether anything of
// init's is in it is then anyone's guess. Once the file is read, a failure is a
// *leftError: entries were found and could not be taken out.
//
// With an entry goes every container that this leaves empty. An object or array that
// holds nothing but our entry was either put there by init or will mean nothing once the
// entry is gone. Which of the two it was, the file does not say: init fills a container
// that stands empty and creates one that is missing, and both come out as the same bytes.
// A list or an object that stood empty before init came therefore goes too, and so does
// a file that held nothing else. That is the one case in which removal does not give the
// earlier bytes back; what the file means to a harness is the same with and without them.
//
// Everything is found in one pass and cut out in another, and the result is read once
// more, which is the guard against ever writing a file that is not JSON. So the work
// grows with the size of the file and not with how often it holds the entries: a file
// that holds them a hundred thousand times is cleaned like any other.
func removeEntries(src []byte, k known) (out []byte, removed, emptied bool, err error) {
	d, err := openJSON(src)
	if err != nil {
		return nil, false, false, err
	}
	// gone is every value that goes, with all that is in it; lost counts, for a container,
	// how many of its children go.
	gone := map[*jsonNode]bool{}
	lost := map[*jsonNode]int{}
	d.each(k, func(n *jsonNode, doubled string) bool {
		if doubled != "" {
			err = &leftError{doubledKey(doubled)}
			return false
		}
		for !gone[n] {
			gone[n] = true
			p := n.parent
			if p == nil {
				break
			}
			if lost[p]++; lost[p] < len(p.kids) {
				break
			}
			n = p
		}
		return true
	})
	invalid := func(err error) error {
		return &leftError{fmt.Errorf("an edit would leave the file invalid (%w)", err)}
	}
	switch {
	case err != nil:
		return nil, false, false, err
	case len(gone) == 0:
		return d.src, false, false, nil
	case gone[d.root]:
		out = append(append(out, src[:d.root.start+1]...), src[d.root.end-1:]...)
		if _, err := parseJSON(out); err != nil {
			return nil, false, false, invalid(err)
		}
		return out, true, true, nil
	}

	// The children that go are cut out of each container that stays, a run of
	// neighbours at a time: a run that ends the container together with the comma and the
	// space before it, any other together with the comma and the space after it. That is
	// exactly what appendChild puts in behind the child before, which is why --remove
	// after init gives a file back byte for byte.
	type cut struct{ from, to int }
	var cuts []cut
	for c := range lost {
		if gone[c] || d.within(c, gone) {
			continue
		}
		for i := 0; i < len(c.kids); i++ {
			if !gone[c.kids[i]] {
				continue
			}
			first := i
			for i+1 < len(c.kids) && gone[c.kids[i+1]] {
				i++
			}
			if i == len(c.kids)-1 {
				cuts = append(cuts, cut{c.kids[first-1].end, c.kids[i].end})
			} else {
				cuts = append(cuts, cut{c.childStart(first), c.childStart(i + 1)})
			}
		}
	}
	sort.Slice(cuts, func(i, j int) bool { return cuts[i].from < cuts[j].from })
	out = make([]byte, 0, len(src))
	at := 0
	for _, c := range cuts {
		out = append(out, src[at:c.from]...)
		at = c.to
	}
	out = append(out, src[at:]...)
	if _, err := parseJSON(out); err != nil {
		return nil, false, false, invalid(err)
	}
	return out, true, false, nil
}

// within reports whether a value lies inside one of the values in set.
func (d *jsonDoc) within(n *jsonNode, set map[*jsonNode]bool) bool {
	for p := n.parent; p != nil; p = p.parent {
		if set[p] {
			return true
		}
	}
	return false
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
	hook := brand.Cmd("hook", "session-")
	if len(k.commands) > 0 && (bytes.Contains(src, []byte(hook)) || bytes.Contains(src, []byte(formerly(hook)))) {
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

// sway is the way in which an environment variable steers the command.
type sway int

const (
	swayRuns   sway = iota + 1 // which program runs under its name, and what runs before or inside that
	swayKeeps                  // where the backlog is kept and which server gets it
	swayRoutes                 // how a request travels to that server, and whom it takes for it
	swayNames                  // as whom a command acts
)

// swayWords says each of them in a clause that follows "it decides".
var swayWords = map[sway]string{
	swayRuns:   "which program runs under the name, and what a shell or the loader runs before it or inside it",
	swayKeeps:  "which server and store the program uses",
	swayRoutes: "by which way a request and its token travel to a server, and which certificates vouch for that server",
	swayNames:  "as which actor and session a command claims and closes work",
}

// steers says in which way an environment variable steers the command, or 0 when it
// does not.
//
// What runs: the search path, which decides which program runs under the command's
// name; the shell a harness starts; and the variables that make a shell or the loader run
// something of the setter's choosing before or inside every command, the command of an
// allow rule included: the file bash reads before a command, the directory zsh takes its
// startup files from, the options bash starts with (SHELLOPTS) and the prompt it expands
// before each command it traces (PS4), which together run code in every command and of which
// the first alone can keep every command from running, a function exported to bash under the command's name, a library
// the loader puts into every program. (ENV is not among them: only a shell that a
// person types into reads it, and it is a name that projects use for other things.)
//
// Where the backlog is: the variables the program reads itself, and the three that the
// default data directory is derived from (USERPROFILE is the home directory on Windows).
//
// How a request travels: the proxies and the certificates the program's HTTP client
// takes from the environment, which decide who sees the token on the way to the server.
//
// As whom: the variables the program takes the actor and the session from (DESIGN
// section 2), which decide whose claims a command renews, releases and closes.
func steers(variable string) sway {
	if suffix, ok := strings.CutPrefix(variable, brand.FormerEnvPrefix()); ok {
		variable = brand.Env(suffix) // it counts as the one that replaced it
	}
	switch variable {
	case "PATH", "SHELL", "BASH_ENV", "ZDOTDIR", "SHELLOPTS", "PS4":
		return swayRuns
	case "HOME", "USERPROFILE", "XDG_DATA_HOME":
		return swayKeeps
	case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR":
		return swayRoutes
	case "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_CHILD_SESSION", "CLAUDECODE", "CODEX_SESSION_ID", "CODEX_THREAD_ID",
		brand.Env("ACTOR"), brand.Env("ACTOR_KIND"), brand.Env("SESSION"):
		return swayNames
	}
	for _, prefix := range []string{"BASH_FUNC_", "LD_", "DYLD_"} {
		if strings.HasPrefix(variable, prefix) {
			return swayRuns
		}
	}
	if strings.HasPrefix(variable, brand.EnvPrefix()) {
		return swayKeeps
	}
	return 0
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
			if steers(key.name) != 0 && !seen[key.name] {
				seen[key.name] = true
				names = append(names, key.name)
			}
		}
	}
	return names
}

// codexConfig is what init needs to know about a project's .codex/config.toml.
type codexConfig struct {
	inline  bool            // it defines hooks of its own
	hasOurs bool            // the two hooks that every repository gets are among them
	anyOurs bool            // at least one of our hooks, for any harness, is among them
	has     map[string]bool // the commands of its hooks
	env     []string        // the variables it sets for the commands of a session that steer ours, sorted
	err     error           // it could not be read as TOML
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
	events := doc.table("hooks")
	commands := map[string]bool{}
	var cfg codexConfig
	for _, event := range events.names() {
		// "state" is where Codex keeps its record of trusted hooks, not an event.
		if event == "state" {
			continue
		}
		for _, group := range events.list(event) {
			cfg.inline = true
			g, _ := group.(*tomlTable)
			for _, handler := range g.list("hooks") {
				h, _ := handler.(*tomlTable)
				if c, ok := h.text("command"); ok {
					commands[c] = true
				}
			}
		}
	}
	cfg.hasOurs = true
	for _, h := range harnessHooks(Codex) {
		cfg.hasOurs = cfg.hasOurs && commands[h.command]
	}
	cfg.has = commands
	for _, command := range everything().commands {
		cfg.anyOurs = cfg.anyOurs || commands[command]
	}
	for _, variable := range doc.table("shell_environment_policy").table("set").names() {
		if steers(variable) != 0 {
			cfg.env = append(cfg.env, variable)
		}
	}
	sort.Strings(cfg.env)
	return cfg
}
