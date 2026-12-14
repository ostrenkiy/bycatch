// Package backlogmd reads a Backlog.md backlog for the health check: task files in
// Markdown with frontmatter, in a folder of the repository. It reads files and nothing
// else: it runs no command and needs neither the Backlog.md tool nor any setup.
package backlogmd

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/ostrenkiy/tq/internal/health"
)

// Adapter is the health.Adapter for Backlog.md.
type Adapter struct{}

// Name is the word the store is chosen by.
func (Adapter) Name() string { return "backlog.md" }

// folders are the names the backlog folder goes by, in the order they are looked for.
var folders = []string{"backlog", ".backlog"}

// What a hostile or broken repository may cost: files beyond these are skipped.
const (
	maxFileSize = 1 << 20 // one task file
	maxFiles    = 50_000  // task files in one backlog
)

// rootConfig is the configuration file a repository may keep at its top instead of in
// the backlog folder. Only there can it name a folder of its own choosing.
const rootConfig = "backlog.config.yml"

// root returns the backlog folder in dir and its configuration file ("" when it has
// none), the way the tool looks for them: a configuration at the top of the repository
// first, which may name the folder; then a folder of a known name with a configuration
// in it; then such a folder with a tasks folder and no configuration.
func root(dir string) (folder, cfg string, ok bool) {
	if top := filepath.Join(dir, rootConfig); isFile(top) {
		if src, why := readFile(top); why == "" {
			f := parseFront(strings.ReplaceAll(src, "\r\n", "\n"))
			_, named := f["project_name"]
			_, many := f["projects"]
			if named || many {
				names := folders
				// A folder of the repository's own choosing, inside the repository.
				if own := filepath.Clean(f.text("backlog_directory")); own != "." && filepath.IsLocal(own) {
					names = append([]string{own}, folders...)
				}
				for _, name := range names {
					if at := filepath.Join(dir, name); isDir(at) {
						return at, top, true
					}
				}
			}
		}
	}
	for _, name := range folders {
		for _, c := range []string{"config.yml", "config.yaml"} {
			if at := filepath.Join(dir, name); isFile(filepath.Join(at, c)) {
				return at, filepath.Join(at, c), true
			}
		}
	}
	for _, name := range folders {
		if at := filepath.Join(dir, name); isDir(filepath.Join(at, "tasks")) {
			return at, "", true
		}
	}
	return "", "", false
}

func isDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// Find reports whether dir holds a Backlog.md folder.
func (Adapter) Find(dir string) bool {
	_, _, ok := root(dir)
	return ok
}

// place is where a task file lies, which says more about its state than its status
// line: the tool moves finished tasks to completed and dropped ones to the archive.
type place int

const (
	inTasks place = iota
	inCompleted
	inArchive
	inDrafts
)

var places = []struct {
	dir string
	at  place
}{
	{"tasks", inTasks},
	{"completed", inCompleted},
	{filepath.Join("archive", "tasks"), inArchive},
	{"drafts", inDrafts},
}

// Load reads every task file of the backlog in dir.
func (Adapter) Load(ctx context.Context, dir string) (*health.Backlog, error) {
	at, cfgPath, ok := root(dir)
	if !ok {
		return nil, fs.ErrNotExist
	}
	shown, err := filepath.Rel(dir, at)
	if err != nil {
		shown = filepath.Base(at)
	}
	b := &health.Backlog{Store: Adapter{}.Name(), Path: filepath.ToSlash(shown)}
	cfg := readConfig(cfgPath)

	type loaded struct {
		item health.Item
		refs []string // parent first when it has one, then the dependencies
		par  bool
	}
	var all []loaded
	files := 0
	for _, p := range places {
		base := filepath.Join(at, p.dir)
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if path == base {
					return fs.SkipAll // the folder is not there: nothing in this place
				}
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Only regular files: a link or a pipe in a repository someone else wrote
			// is not followed and not opened.
			if d.IsDir() || !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") {
				return nil
			}
			name, _ := filepath.Rel(at, path)
			name = filepath.ToSlash(name)
			if strings.EqualFold(d.Name(), "readme.md") {
				return nil
			}
			if files++; files > maxFiles {
				b.Skipped = append(b.Skipped, health.Skipped{What: name, Why: "more task files than are read"})
				return fs.SkipAll
			}
			src, why := readFile(path)
			if why != "" {
				b.Skipped = append(b.Skipped, health.Skipped{What: name, Why: why})
				return nil
			}
			it, parent, deps, why := parseTask(src, d.Name(), p.at, cfg)
			if why != "" {
				b.Skipped = append(b.Skipped, health.Skipped{What: name, Why: why})
				return nil
			}
			l := loaded{item: it, refs: deps}
			if parent != "" {
				l.refs, l.par = append([]string{parent}, deps...), true
			}
			all = append(all, l)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	// References are spelled many ways (task-12, TASK-12, back-12 after a change of
	// prefix, 12): each is given the spelling of the item it names.
	byKey, byNumber := map[string]string{}, map[string][]string{}
	for _, l := range all {
		k := key(l.item.ID)
		if _, taken := byKey[k]; !taken {
			byKey[k] = l.item.ID
		}
		if n := number(l.item.ID); n != "" {
			byNumber[n] = append(byNumber[n], l.item.ID)
		}
	}
	resolve := func(ref string) string {
		if id, ok := byKey[key(ref)]; ok {
			return id
		}
		if ids := byNumber[number(ref)]; len(ids) == 1 {
			return ids[0]
		}
		return ref
	}
	for _, l := range all {
		it := l.item
		refs := l.refs
		if l.par {
			it.Parent, refs = resolve(refs[0]), refs[1:]
		}
		for _, r := range refs {
			if id := resolve(r); id != it.ID {
				it.DependsOn = append(it.DependsOn, id)
			}
		}
		b.Items = append(b.Items, it)
	}
	sort.SliceStable(b.Items, func(i, j int) bool { return health.LessID(b.Items[i].ID, b.Items[j].ID) })
	sort.SliceStable(b.Skipped, func(i, j int) bool { return b.Skipped[i].What < b.Skipped[j].What })
	return b, nil
}

// readFile reads a task file of at most maxFileSize bytes.
func readFile(path string) (src, why string) {
	f, err := os.Open(path)
	if err != nil {
		return "", "cannot be opened"
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return "", "cannot be read"
	}
	if len(data) > maxFileSize {
		return "", "larger than a task file is read"
	}
	return string(data), ""
}

// key is an id as it is compared: without regard to case or to zeros before a number.
func key(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	var b strings.Builder
	for i := 0; i < len(id); {
		j := i
		for j < len(id) && id[j] >= '0' && id[j] <= '9' {
			j++
		}
		if j > i {
			n := strings.TrimLeft(id[i:j], "0")
			if n == "" {
				n = "0"
			}
			b.WriteString(n)
			i = j
			continue
		}
		b.WriteByte(id[i])
		i++
	}
	return b.String()
}

// number is the numeric part of an id, "12.1" of task-12.1, by which a reference with
// another prefix or none still finds its item.
func number(id string) string {
	k := key(id)
	i := strings.IndexAny(k, "0123456789")
	if i < 0 {
		return ""
	}
	return k[i:]
}

// config is what the backlog's configuration says about reading tasks.
type config struct {
	statuses []string // the board's columns, in order
}

func readConfig(path string) config {
	if path == "" || !isFile(path) {
		return config{}
	}
	src, why := readFile(path)
	if why != "" {
		return config{}
	}
	f := parseFront(strings.ReplaceAll(src, "\r\n", "\n"))
	return config{statuses: f["statuses"]}
}

// Words that say what a status means, whatever the board calls its columns.
var (
	doneWords     = []string{"done", "complete", "completed", "closed", "finished", "resolved", "shipped", "merged", "released", "deployed", "verified"}
	canceledWords = []string{"won't do", "wont do", "wontdo", "will not do", "canceled", "cancelled", "rejected", "abandoned", "dropped", "obsolete", "duplicate", "invalid", "archived"}
	openWords     = []string{"to do", "todo", "to-do", "backlog", "open", "new", "planned", "ready", "next", "icebox", "later", "someday", "triage", "pending", "not started", "draft", "proposed", "idea", "deferred", "queued", "parked", "blocked", "on hold", "paused"}
	activeWords   = []string{"in progress", "in-progress", "inprogress", "doing", "wip", "started", "active", "in review", "review", "testing", "in testing", "working", "verify", "verifying"}
)

// status reads a status line. The last column of the board is done, whatever it is
// called; then the known words decide (a task that is blocked, deferred or on hold is
// open: nobody is working on it); a column the board names its own way is read by its
// position: open before the first column that names work in flight, under way after it.
func status(raw string, cfg config) health.Status {
	s := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	s = strings.ReplaceAll(s, "’", "'")
	in := func(words []string) bool {
		for _, w := range words {
			if s == w {
				return true
			}
		}
		return false
	}
	same := func(col string) bool { return strings.ToLower(strings.Join(strings.Fields(col), " ")) == s }
	switch {
	case s != "" && len(cfg.statuses) > 1 && same(cfg.statuses[len(cfg.statuses)-1]):
		// The tool's own rule: the last column of the board is the finished one.
		return health.Done
	case s == "" || in(openWords):
		return health.Open
	case in(doneWords):
		return health.Done
	case in(canceledWords):
		return health.Canceled
	case in(activeWords):
		return health.Active
	}
	// A status of a board's own that ends in a word for finished ("Epic: Done") is
	// finished, unless it says otherwise ("Not Done").
	if words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' }); len(words) > 1 {
		last := words[len(words)-1]
		if slices.Contains(doneWords, last) && !slices.Contains(words, "not") && !slices.Contains(words, "to") {
			return health.Done
		}
	}
	// started is the first column that names work in flight; a column of the board's
	// own naming before it is still waiting, one after it is under way.
	started := 0
	for i, col := range cfg.statuses {
		c := strings.ToLower(strings.Join(strings.Fields(col), " "))
		if slices.Contains(activeWords, c) {
			started = i
			break
		}
	}
	for i, col := range cfg.statuses {
		if !same(col) {
			continue
		}
		switch {
		case i == 0 || i < started:
			return health.Open
		case i == len(cfg.statuses)-1:
			return health.Done
		}
		return health.Active
	}
	return health.Open
}

// parseTask reads one task file. why says what is wrong with a file that is not a task.
func parseTask(src, file string, at place, cfg config) (it health.Item, parent string, deps []string, why string) {
	head, body, ok := splitFront(src)
	if !ok {
		return it, "", nil, "no frontmatter"
	}
	f := parseFront(head)

	// The file name is "<id> - <title>.md"; the frontmatter says both again and wins.
	stem := strings.TrimSuffix(file, filepath.Ext(file))
	nameID, nameTitle, _ := strings.Cut(stem, " - ")
	it.ID = strings.TrimSpace(f.text("id"))
	if it.ID == "" {
		it.ID = strings.TrimSpace(nameID)
	}
	if it.ID == "" || number(it.ID) == "" {
		return it, "", nil, "no id"
	}
	it.Title = strings.TrimSpace(f.text("title"))
	if it.Title == "" {
		it.Title = strings.TrimSpace(strings.ReplaceAll(nameTitle, "-", " "))
	}

	switch at {
	case inCompleted:
		it.Status = health.Done
	case inArchive:
		// Archived before it was finished, unless its status line says it was done:
		// older versions of the tool archived finished tasks here too.
		if it.Status = status(f.text("status"), cfg); it.Status != health.Done {
			it.Status = health.Canceled
		}
	case inDrafts:
		it.Status, it.Shelved = health.Open, true
	default:
		it.Status = status(f.text("status"), cfg)
	}

	switch strings.ToLower(f.text("priority")) {
	case "high", "critical", "urgent":
		it.Priority = 1
	case "medium", "normal":
		it.Priority = 2
	case "low":
		it.Priority = 3
	}
	it.Created = date(f.text("created_date"))
	it.Updated = date(f.text("updated_date"))
	it.Labels = f["labels"]
	parent = strings.TrimSpace(f.text("parent_task_id"))
	for _, d := range f["dependencies"] {
		if d = strings.TrimSpace(d); d != "" {
			deps = append(deps, d)
		}
	}
	it.Body, it.Criteria = sections(body)
	return it, parent, deps, ""
}

// dateLayouts are the ways the tool has written a date; all are read as UTC.
var dateLayouts = []string{
	"2006-01-02 15:04", "2006-01-02", "2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04",
}

func date(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// criteriaHeading reports whether a heading opens a section that says when the task is
// done: the tool's own "Acceptance Criteria" and what people write in its place.
func criteriaHeading(h string) bool {
	for _, lead := range []string{"acceptance", "dod", "done when", "done criteria", "success criteria", "exit criteria", "completion criteria"} {
		if h == lead || strings.HasPrefix(h, lead+" ") || strings.HasPrefix(h, lead+":") {
			return true
		}
	}
	return false
}

// sections splits a task's body into what is written about it and its completion
// criteria. Headings, the tool's comment markers and the definition of done are left
// out: the definition of done is the project's standing checklist, copied into every
// task, and says nothing about this one. In a criteria section each list item is a
// criterion; a section written as prose is read line by line.
func sections(body string) (text string, criteria []string) {
	const (
		prose = iota
		acceptance
		doneDef
	)
	in := prose
	fenced := false
	var b strings.Builder
	var listed, lines []string // of the criteria section being read
	closeSection := func() {
		if len(listed) > 0 {
			criteria = append(criteria, listed...)
		} else {
			criteria = append(criteria, lines...)
		}
		listed, lines = nil, nil
	}
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.HasPrefix(t, "#") {
			closeSection()
			h := strings.ToLower(strings.TrimSpace(strings.TrimLeft(t, "#")))
			switch {
			case strings.HasPrefix(h, "definition of done"):
				in = doneDef
			case criteriaHeading(h):
				in = acceptance
			default:
				in = prose
			}
			continue
		}
		if strings.HasPrefix(t, "<!--") && strings.HasSuffix(t, "-->") {
			continue
		}
		switch in {
		case acceptance:
			if c := bullet(t); c != "" {
				listed = append(listed, c)
			} else if t != "" {
				lines = append(lines, t)
			}
		case prose:
			if t != "" {
				b.WriteString(t)
				b.WriteByte('\n')
			}
		}
	}
	closeSection()
	return strings.TrimSpace(b.String()), criteria
}

// bullet reads one criterion: "- [ ] #1 text", "- [x] text", "- text", "1. text". A
// line that is not a list item is not a criterion.
func bullet(t string) string {
	rest := ""
	switch {
	case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "+ "):
		rest = t[2:]
	default:
		i := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		if i == 0 || i+1 >= len(t) || (t[i] != '.' && t[i] != ')') || t[i+1] != ' ' {
			return ""
		}
		rest = t[i+2:]
	}
	rest = strings.TrimSpace(rest)
	for _, box := range []string{"[ ]", "[x]", "[X]", "[]"} {
		if r, ok := strings.CutPrefix(rest, box); ok {
			rest = strings.TrimSpace(r)
			break
		}
	}
	// The tool numbers its criteria: "#1 text".
	if strings.HasPrefix(rest, "#") {
		i := 1
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 1 && (i == len(rest) || rest[i] == ' ') {
			rest = strings.TrimSpace(rest[i:])
		}
	}
	return rest
}
