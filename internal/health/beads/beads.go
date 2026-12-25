// Package beads reads a Beads backlog for the health check: the issues a repository
// commits in .beads/issues.jsonl, one JSON object per line. That file is the data itself
// for the Rust port (br) and for Beads before its Dolt database (up to 0.49), and an
// export of the database for Beads today. It reads the file and nothing else: it runs
// neither bd nor br and opens no database, because a clone has no database and the
// command that makes one writes into the clone and may go to the network.
package beads

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/health"
)

// Adapter is the health.Adapter for Beads.
type Adapter struct{}

// Name is the word the store is chosen by.
func (Adapter) Name() string { return "beads" }

// File is where the issues are, relative to the repository. Both bd and br write this
// name by default; a project that set another export path is not found.
const File = ".beads/issues.jsonl"

// What a hostile or broken repository may cost: a line beyond maxLine is skipped, and
// the file is read no further than maxFile.
const (
	maxLine = 1 << 20  // one issue
	maxFile = 64 << 20 // the whole file
)

func isFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// Find reports whether dir holds a committed Beads file. A link is not a file here: it
// is not followed, in a repository someone else wrote.
func (Adapter) Find(dir string) bool {
	return isFile(filepath.Join(dir, filepath.FromSlash(File)))
}

// edge is a dependency as the file records it: from depends on to.
type edge struct {
	from, to, kind string
}

// Load reads every issue of the file in dir.
func (Adapter) Load(ctx context.Context, dir string) (*health.Backlog, error) {
	path := filepath.Join(dir, filepath.FromSlash(File))
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	b := &health.Backlog{Store: Adapter{}.Name(), Path: File}
	var (
		items []health.Item
		edges []edge
	)
	err = lines(ctx, f, func(n int, line []byte, why string) {
		at := "line " + strconv.Itoa(n)
		if why != "" {
			b.Skipped = append(b.Skipped, health.Skipped{What: at, Why: why})
			return
		}
		it, es, keep, why := parse(line)
		switch {
		case why != "":
			b.Skipped = append(b.Skipped, health.Skipped{What: at, Why: why})
		case keep:
			items = append(items, it)
			edges = append(edges, es...)
		}
	})
	if err != nil {
		return nil, err
	}
	link(items, edges)
	sort.SliceStable(items, func(i, j int) bool { return health.LessID(items[i].ID, items[j].ID) })
	b.Items = items
	return b, nil
}

// open opens the file only when it is a regular file and still the one that was looked
// at: a link or a pipe put in its place is not read.
func open(path string) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}

// lines calls each with every line of r and its number, counted from 1. A line that is
// too long is passed with the reason and no content; at maxFile reading stops with a
// last call that says so. Blank lines are not passed.
func lines(ctx context.Context, r io.Reader, each func(n int, line []byte, why string)) error {
	br := bufio.NewReaderSize(io.LimitReader(r, maxFile+1), maxLine+1)
	total := 0
	for n := 1; ; n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := br.ReadSlice('\n')
		total += len(line)
		long := false
		for errors.Is(err, bufio.ErrBufferFull) {
			long = true
			var more []byte
			more, err = br.ReadSlice('\n')
			total += len(more)
		}
		if total > maxFile {
			each(n, nil, fmt.Sprintf("the file is larger than %d MiB: this line and those after it were not read", maxFile>>20))
			return nil
		}
		switch {
		case long:
			each(n, nil, fmt.Sprintf("longer than %d MiB", maxLine>>20))
		case len(bytes.TrimSpace(line)) > 0:
			each(n, line, "")
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// fields is one line, field by field. Each field is read on its own, so one of an
// unexpected type costs that field, not the issue.
type fields map[string]json.RawMessage

func (f fields) text(name string) string {
	var s string
	if json.Unmarshal(f[name], &s) != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func (f fields) flag(name string) bool {
	var v bool
	return json.Unmarshal(f[name], &v) == nil && v
}

func (f fields) has(name string) bool {
	_, ok := f[name]
	return ok
}

// notWork are the issue types Beads keeps for its own machinery, not for work: bd's
// export leaves most of them out by default, and bd list hides them.
//
// A convoy is such a record too: it tracks other issues as they are delivered and is
// made by the orchestrator, often with the title of the one issue it tracks, so that it
// read as that issue filed twice.
var notWork = map[string]bool{
	"molecule": true, "gate": true, "message": true, "event": true, "agent": true, "role": true,
	"convoy": true,
}

// parse reads one line. keep is false for a record that is not backlog work, which is
// left out without being counted; why says what is wrong with a line that is not an issue.
func parse(line []byte) (it health.Item, es []edge, keep bool, why string) {
	var f fields
	if err := json.Unmarshal(line, &f); err != nil || f == nil {
		return it, nil, false, "not a JSON object"
	}
	// The header bd may write first ({"_schema":"beads-jsonl/1",…}), and records of
	// other kinds that bd marks with _type (memories). Older files and br write no
	// _type: every line of theirs is an issue.
	if f.has("_schema") && !f.has("id") {
		return it, nil, false, ""
	}
	if f.has("_type") && f.text("_type") != "issue" {
		return it, nil, false, ""
	}
	it.ID = f.text("id")
	if it.ID == "" {
		return it, nil, false, "no id"
	}

	// Ephemeral wisps, templates and the machinery's own records are not work; neither
	// is a pinned issue, which bd calls a "persistent context marker, not a work item".
	// A record that says none of this is kept.
	status := strings.ToLower(f.text("status"))
	switch {
	case f.flag("ephemeral"), f.flag("is_template"), f.text("wisp_type") != "",
		notWork[strings.ToLower(f.text("issue_type"))], status == "pinned":
		return it, nil, false, ""
	// A wisp is also known by its id (prefix-wisp-hash). Some exports flag only the
	// wisp itself as ephemeral and write its steps without the flag: in one public
	// backlog 2,400 such steps read as open tasks with a missing parent.
	case strings.Contains(strings.ToLower(it.ID), "-wisp-"):
		return it, nil, false, ""
	}
	switch strings.ToLower(f.text("storage_class")) {
	case "ephemeral", "unversioned":
		return it, nil, false, ""
	}

	it.Title = f.text("title")
	switch status {
	case "in_progress", "hooked":
		// hooked: put on an agent's hook to be worked on now, which is work in flight.
		it.Status = health.Active
	case "closed":
		it.Status = health.Done
	case "tombstone":
		// A deleted issue (bd up to 0.50, and br). It is no backlog item, but it is
		// read as canceled so that a link to it reads as a link to something dropped,
		// not to something missing.
		it.Status = health.Canceled
	case "draft":
		// br's drafts are kept apart from the backlog, as Backlog.md's are.
		it.Status, it.Shelved = health.Open, true
	default:
		// open, and blocked, deferred and any status of a project's own: nobody is
		// working on a blocked or deferred issue, so it waits as an open one does.
		it.Status = health.Open
	}

	// Beads counts priority from 0, the highest, to 4; the check counts from 1. A
	// record without one has none.
	var p float64
	if json.Unmarshal(f["priority"], &p) == nil && p >= 0 && p == float64(int(p)) {
		it.Priority = int(p) + 1
	}

	// The field made for them comes first; a section of the description, the design or
	// the notes that is headed as acceptance criteria counts as well, read the way it
	// is read in any store whose items are Markdown. In the sample of the first run
	// about one open issue in fourteen kept its criteria only there.
	it.Criteria = criteria(f.text("acceptance_criteria"))
	var body []string
	for _, name := range []string{"description", "design", "notes"} {
		text, more := health.Sections(f.text(name))
		if text != "" {
			body = append(body, text)
		}
		it.Criteria = append(it.Criteria, more...)
	}
	it.Body = strings.Join(body, "\n")

	var labels []string
	if json.Unmarshal(f["labels"], &labels) == nil {
		for _, l := range labels {
			if l = strings.TrimSpace(l); l != "" {
				it.Labels = append(it.Labels, l)
			}
		}
	}
	it.Created = date(f.text("created_at"))
	it.Updated = date(f.text("updated_at"))
	return it, dependencies(it.ID, f["dependencies"]), true, ""
}

// dependencies reads an issue's dependencies. The file holds edge records
// ({"issue_id","depends_on_id","type"}: issue_id depends on depends_on_id); the JSON
// that bd show prints, which some tools save, holds the target issue itself with a
// dependency_type. Both are read.
func dependencies(id string, raw json.RawMessage) []edge {
	var list []fields
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []edge
	for _, d := range list {
		e := edge{from: d.text("issue_id"), to: d.text("depends_on_id"), kind: d.text("type")}
		if e.to == "" {
			e.to = d.text("id")
		}
		if e.kind == "" {
			e.kind = d.text("dependency_type")
		}
		if e.from == "" {
			e.from = id
		}
		if e.to != "" && e.to != e.from {
			out = append(out, e)
		}
	}
	return out
}

// link gives each item its parent and dependencies. A parent is a parent-child edge,
// which the child records; without one, a hierarchical id (bd-a3f8.1) names its parent
// (bd-a3f8) when that issue is in the file. Only blocking edges are dependencies:
// "blocks", the default when the type is left out. Beads' other blocking kinds
// (conditional-blocks, waits-for) are gates of its workflows, and the rest (related,
// discovered-from, duplicates, …) do not hold work back.
func link(items []health.Item, edges []edge) {
	at := map[string]int{}
	for i, it := range items {
		if _, taken := at[it.ID]; !taken {
			at[it.ID] = i
		}
	}
	seen := map[edge]bool{}
	for _, e := range edges {
		i, ok := at[e.from]
		if !ok || seen[edge{e.from, e.to, ""}] {
			continue
		}
		switch strings.ToLower(e.kind) {
		case "parent-child":
			if items[i].Parent == "" {
				items[i].Parent = e.to
			}
		case "", "blocks":
			seen[edge{e.from, e.to, ""}] = true
			items[i].DependsOn = append(items[i].DependsOn, e.to)
		}
	}
	for i, it := range items {
		if it.Parent != "" {
			continue
		}
		dot := strings.LastIndexByte(it.ID, '.')
		if dot <= 0 || dot == len(it.ID)-1 || strings.Trim(it.ID[dot+1:], "0123456789") != "" {
			continue
		}
		if _, ok := at[it.ID[:dot]]; ok {
			items[i].Parent = it.ID[:dot]
		}
	}
}

// criteria reads acceptance criteria, which Beads keeps as one free text: one criterion
// per line, list markers and check boxes taken off. Headings are not criteria.
func criteria(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		t = unmark(t)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

// unmark takes a list marker ("- ", "* ", "+ ", "1. ", "1) ") and then a check box
// ("[ ]", "[x]") off the front of a line.
func unmark(t string) string {
	switch {
	case strings.HasPrefix(t, "- "), strings.HasPrefix(t, "* "), strings.HasPrefix(t, "+ "):
		t = strings.TrimSpace(t[2:])
	default:
		i := 0
		for i < len(t) && t[i] >= '0' && t[i] <= '9' {
			i++
		}
		if i > 0 && i+1 < len(t) && (t[i] == '.' || t[i] == ')') && t[i+1] == ' ' {
			t = strings.TrimSpace(t[i+2:])
		}
	}
	for _, box := range []string{"[ ]", "[x]", "[X]", "[]"} {
		if r, ok := strings.CutPrefix(t, box); ok {
			return strings.TrimSpace(r)
		}
	}
	return t
}

// date reads a timestamp as Beads writes it: RFC 3339, with or without fractions of a
// second, in UTC or with the writer's offset. It is returned in UTC; anything else is
// the zero time, which the check reads as "the store does not say".
func date(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t.UTC()
}
