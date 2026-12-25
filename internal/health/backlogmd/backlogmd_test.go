package backlogmd

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/health"
)

// tree writes files under a new directory; a name ending in "/" is a directory.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func load(t *testing.T, dir string) *health.Backlog {
	t.Helper()
	b, err := Adapter{}.Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func item(t *testing.T, b *health.Backlog, id string) health.Item {
	t.Helper()
	for _, it := range b.Items {
		if it.ID == id {
			return it
		}
	}
	t.Fatalf("no item %s among %d", id, len(b.Items))
	return health.Item{}
}

const current = `---
id: TASK-12
title: Export job writes an empty file
status: In Progress
assignee:
  - '@someone'
created_date: '2026-10-11 20:46'
updated_date: '2026-12-13T21:42:15Z'
labels:
  - export
  - nightly
dependencies:
  - TASK-7
  - task-003
references:
  - 'https://example.com/issue/1'
parent_task_id: TASK-10
priority: medium
ordinal: 379000
---

## Description

<!-- SECTION:DESCRIPTION:BEGIN -->
The nightly export writes an empty file when the source table has no new rows.
<!-- SECTION:DESCRIPTION:END -->

## Acceptance Criteria
<!-- AC:BEGIN -->
- [ ] #1 An export with no new rows writes a header line
- [x] #2 The job exits 0
<!-- AC:END -->

## Definition of Done
<!-- DOD:BEGIN -->
- [ ] #1 the type check passes
- [ ] #2 the linter passes
<!-- DOD:END -->

## Implementation Plan

<!-- SECTION:PLAN:BEGIN -->
1. Write the header first.
<!-- SECTION:PLAN:END -->
`

const legacy = `---
id: task-7
title: "CLI: set up the project (runtime, linters)"
status: Done
assignee: @someone
reporter: @someone
created_date: 2025-06-03
labels: ["cli", "setup, more"]
milestone: m-1
dependencies: ["task-0"]
---

## Description

Initialise the project and configure the linters.

## Acceptance Criteria

- [x] Project initialised.
- [x] Linters configured.
`

func TestReadsATaskOfTheCurrentShape(t *testing.T) {
	dir := tree(t, map[string]string{
		"backlog/config.yml":                         "project_name: \"Fixture\"\nstatuses: [\"To Do\", \"In Progress\", \"Done\"]\n",
		"backlog/tasks/task-12 - Export-job.md":      current,
		"backlog/tasks/task-7 - CLI-set-up.md":       legacy,
		"backlog/tasks/task-3 - Third.md":            "---\nid: TASK-3\ntitle: Third\nstatus: To Do\n---\n",
		"backlog/tasks/task-10 - Parent.md":          "---\nid: TASK-10\ntitle: Parent\nstatus: To Do\n---\n",
		"backlog/tasks/readme.md":                    "About this folder.",
		"backlog/tasks/notes.md":                     "No frontmatter here.",
		"backlog/docs/doc-1 - Not-a-task.md":         "---\nid: doc-1\ntitle: A document\n---\n",
		"backlog/decisions/decision-1 - Not-one.md":  "---\nid: decision-1\ntitle: A decision\n---\n",
		"backlog/archive/drafts/draft-9 - Gone.md":   "---\nid: DRAFT-9\ntitle: Gone\n---\n",
		"backlog/milestones/m-1 - first.md":          "---\nid: m-1\ntitle: first\n---\n",
		"backlog/archive/tasks/task-0 - Dropped.md":  "---\nid: task-0\ntitle: Dropped\nstatus: To Do\n---\n",
		"backlog/archive/tasks/task-2 - Old-done.md": "---\nid: task-2\ntitle: Archived when done\nstatus: Done\n---\n",
		"backlog/completed/task-1 - Finished.md":     "---\nid: task-1\ntitle: Finished\nstatus: Done\n---\n",
		"backlog/drafts/draft-1 - Idea.md":           "---\nid: DRAFT-1\ntitle: An idea\nstatus: To Do\n---\n",
		"backlog/tasks/task-20 - Folded.md":          "---\nid: TASK-20\ntitle: >-\n  A title long enough that the writer folded it\n  over two lines\nstatus: To Do\n---\n",
		"backlog/tasks/task-21 - Named-by-file.md":   "---\nstatus: To Do\n---\n",
		"backlog/tasks/untitled.md":                  "---\ntitle: No id anywhere\n---\n",
		"backlog/tasks/task-22 - Quoted-status.md":   "---\nid: TASK-22\ntitle: 'It''s quoted'\nstatus: \"Done\"\n---\n",
		"backlog/tasks/task-23 - Windows.md":         "\xef\xbb\xbf---\r\nid: TASK-23\r\ntitle: Line ends of another system\r\nstatus: To Do\r\n---\r\n\r\n## Description\r\n\r\nText.\r\n",
	})
	if !(Adapter{}).Find(dir) {
		t.Fatal("the backlog folder is not found")
	}
	b := load(t, dir)
	if b.Store != "backlog.md" || b.Path != "backlog" {
		t.Fatalf("store %q at %q", b.Store, b.Path)
	}

	it := item(t, b, "TASK-12")
	want := health.Item{
		ID: "TASK-12", Title: "Export job writes an empty file", Status: health.Active, Priority: 2,
		Body:      "The nightly export writes an empty file when the source table has no new rows.\n1. Write the header first.",
		Criteria:  []string{"An export with no new rows writes a header line", "The job exits 0"},
		Parent:    "TASK-10",
		DependsOn: []string{"task-7", "TASK-3"},
		Labels:    []string{"export", "nightly"},
		Created:   time.Date(2026, 10, 11, 20, 46, 0, 0, time.UTC),
		Updated:   time.Date(2026, 12, 13, 21, 42, 15, 0, time.UTC),
	}
	if !reflect.DeepEqual(it, want) {
		t.Fatalf("got  %+v\nwant %+v", it, want)
	}

	old := item(t, b, "task-7")
	if old.Title != "CLI: set up the project (runtime, linters)" || old.Status != health.Done {
		t.Fatalf("legacy task: %+v", old)
	}
	if !reflect.DeepEqual(old.Labels, []string{"cli", "setup, more"}) || !reflect.DeepEqual(old.Criteria, []string{"Project initialised.", "Linters configured."}) {
		t.Fatalf("legacy task: labels %q, criteria %q", old.Labels, old.Criteria)
	}
	if !old.Created.Equal(time.Date(2025, 6, 3, 0, 0, 0, 0, time.UTC)) || !reflect.DeepEqual(old.DependsOn, []string{"task-0"}) {
		t.Fatalf("legacy task: created %v, depends on %v", old.Created, old.DependsOn)
	}

	for id, st := range map[string]health.Status{"task-0": health.Canceled, "task-2": health.Done, "task-1": health.Done, "TASK-22": health.Done, "TASK-3": health.Open} {
		if got := item(t, b, id).Status; got != st {
			t.Errorf("%s is %s, want %s", id, got, st)
		}
	}
	if d := item(t, b, "DRAFT-1"); !d.Shelved {
		t.Error("a draft is not set apart")
	}
	if got := item(t, b, "TASK-20").Title; got != "A title long enough that the writer folded it over two lines" {
		t.Errorf("folded title: %q", got)
	}
	if got := item(t, b, "task-21").Title; got != "Named by file" {
		t.Errorf("title from the file name: %q", got)
	}
	if got := item(t, b, "TASK-22").Title; got != "It's quoted" {
		t.Errorf("quoted title: %q", got)
	}
	if got := item(t, b, "TASK-23"); got.Title != "Line ends of another system" || got.Body != "Text." {
		t.Errorf("file with a byte order mark and CRLF: %+v", got)
	}
	if len(b.Items) != 12 {
		t.Errorf("%d items: documents, decisions, milestones, archived drafts and readme files are not tasks", len(b.Items))
	}
	var skipped []string
	for _, s := range b.Skipped {
		skipped = append(skipped, s.What+": "+s.Why)
	}
	if want := []string{"tasks/notes.md: no frontmatter", "tasks/untitled.md: no id"}; !reflect.DeepEqual(skipped, want) {
		t.Errorf("skipped %q, want %q", skipped, want)
	}
}

func TestStatus(t *testing.T) {
	board := config{statuses: []string{"Inbox", "Shaping", "Building", "Verified"}}
	for _, c := range []struct {
		raw  string
		cfg  config
		want health.Status
	}{
		{"To Do", config{}, health.Open},
		{"to do", config{}, health.Open},
		{"", config{}, health.Open},
		{"In Progress", config{}, health.Active},
		{"Done", config{}, health.Done},
		{"Won't Do", config{}, health.Canceled},
		{"Won’t  Do", config{}, health.Canceled},
		{"Something of their own", config{}, health.Open},
		{"Inbox", board, health.Open},
		{"shaping", board, health.Active},
		{"Building", board, health.Active},
		{"Verified", board, health.Done},
		{"Done", board, health.Done},
		// The last column is the finished one even when its name sounds like work.
		{"Review", config{statuses: []string{"To Do", "Doing", "Review"}}, health.Done},
		{"Review", config{statuses: []string{"To Do", "Review", "Done"}}, health.Active},
		// A board of its own: what stands before "In Progress" still waits.
		{"Shelf", config{statuses: []string{"Proposed", "To Do", "Shelf", "In Progress", "Dark", "Verify", "Done"}}, health.Open},
		{"Dark", config{statuses: []string{"Proposed", "To Do", "Shelf", "In Progress", "Dark", "Verify", "Done"}}, health.Active},
		{"Basic: Done", config{}, health.Done},
		{"Epic - Completed", config{}, health.Done},
		{"Not Done", config{}, health.Open},
		{"To Be Done", config{}, health.Open},
		{"Verified", config{}, health.Done},
		{"Deferred", config{}, health.Open},
		{"Blocked", config{}, health.Open},
		{"Queued", config{statuses: []string{"To Do", "In Progress", "Queued", "Done"}}, health.Open},
	} {
		if got := status(c.raw, c.cfg); got != c.want {
			t.Errorf("status %q on board %v is %s, want %s", c.raw, c.cfg.statuses, got, c.want)
		}
	}
}

func TestFindsTheFolderTheWayTheToolDoes(t *testing.T) {
	task := "---\nid: task-1\ntitle: One\nstatus: To Do\n---\n"
	for name, c := range map[string]struct {
		files map[string]string
		path  string // "" when no backlog is there
	}{
		"backlog with a configuration":    {map[string]string{"backlog/config.yml": "project_name: x\n"}, "backlog"},
		"backlog with tasks only":         {map[string]string{"backlog/tasks/task-1 - One.md": task}, "backlog"},
		"hidden folder":                   {map[string]string{".backlog/config.yml": "project_name: x\n", ".backlog/tasks/task-1 - One.md": task}, ".backlog"},
		"a folder of that name, no tasks": {map[string]string{"backlog/notes.txt": "a pile of ideas"}, ""},
		"nothing":                         {map[string]string{"src/main.go": "package main"}, ""},
		"a folder the top configuration names": {map[string]string{
			"backlog.config.yml": "project_name: x\nbacklog_directory: work/items\n", "work/items/tasks/task-1 - One.md": task}, "work/items"},
		"a top configuration that names a folder outside": {map[string]string{
			"backlog.config.yml": "project_name: x\nbacklog_directory: ../elsewhere\n", "backlog/tasks/task-1 - One.md": task}, "backlog"},
		"a top configuration that is not the tool's": {map[string]string{
			"backlog.config.yml": "something: else\nbacklog_directory: work\n", "work/tasks/task-1 - One.md": task}, ""},
	} {
		dir := tree(t, c.files)
		found := Adapter{}.Find(dir)
		if found != (c.path != "") {
			t.Errorf("%s: found %v", name, found)
			continue
		}
		if found {
			if b := load(t, dir); b.Path != c.path {
				t.Errorf("%s: read from %q, want %q", name, b.Path, c.path)
			}
		}
	}
}

func TestReferencesFindTheirItemHoweverSpelled(t *testing.T) {
	mk := func(id, extra string) string {
		return "---\nid: " + id + "\ntitle: Item\nstatus: To Do\n" + extra + "---\n"
	}
	dir := tree(t, map[string]string{
		"backlog/tasks/back-1 - a.md":      mk("BACK-1", ""),
		"backlog/tasks/back-366.01 - b.md": mk("BACK-366.01", "parent_task_id: back-366\n"),
		"backlog/tasks/back-366 - c.md":    mk("BACK-366", "dependencies: [task-1, BACK-366.1, 'back-0001', \"99\", BACK-366]\n"),
	})
	b := load(t, dir)
	if got := item(t, b, "BACK-366.01").Parent; got != "BACK-366" {
		t.Errorf("parent %q", got)
	}
	// An older prefix, zeros before a number and another case all name the same item; a
	// reference to nothing stays as written; an item does not depend on itself.
	if got, want := item(t, b, "BACK-366").DependsOn, []string{"BACK-1", "BACK-366.01", "BACK-1", "99"}; !reflect.DeepEqual(got, want) {
		t.Errorf("depends on %q, want %q", got, want)
	}
}

func TestOnlyRegularFilesOfBoundedSizeAreRead(t *testing.T) {
	dir := tree(t, map[string]string{
		"backlog/tasks/task-1 - One.md": "---\nid: task-1\ntitle: One\nstatus: To Do\n---\n",
		"backlog/tasks/task-2 - Big.md": "---\nid: task-2\ntitle: Big\n---\n" + strings.Repeat("word ", maxFileSize/5+1),
		"outside.md":                    "---\nid: task-3\ntitle: Outside the backlog\nstatus: To Do\n---\n",
	})
	if err := os.Symlink(filepath.Join(dir, "outside.md"), filepath.Join(dir, "backlog", "tasks", "task-3 - Link.md")); err != nil {
		t.Skip("no symbolic links here")
	}
	b := load(t, dir)
	if len(b.Items) != 1 || b.Items[0].ID != "task-1" {
		t.Fatalf("items %+v", b.Items)
	}
	if len(b.Skipped) != 1 || b.Skipped[0].What != "tasks/task-2 - Big.md" {
		t.Fatalf("skipped %+v", b.Skipped)
	}
}

func TestBodyLeavesOutMarkupAndTheStandingChecklist(t *testing.T) {
	body, criteria := health.Sections(strings.Join([]string{
		"## Description", "", "<!-- SECTION:DESCRIPTION:BEGIN -->", "Words here.", "<!-- SECTION:DESCRIPTION:END -->", "",
		"## Acceptance Criteria", "<!-- AC:BEGIN -->", "- [ ] #1 First", "* [X] Second", "3. Third", "not a list item", "- [ ] #12", "<!-- AC:END -->",
		"## Definition of Done", "- [ ] #1 tests pass",
		"## Implementation Notes", "```", "# not a heading", "```", "Done in two steps.",
	}, "\n"))
	if body != "Words here.\n# not a heading\nDone in two steps." {
		t.Errorf("body %q", body)
	}
	if want := []string{"First", "Second", "Third", ""}; !reflect.DeepEqual(criteria, want[:3]) {
		t.Errorf("criteria %q", criteria)
	}
}

func TestCriteriaUnderOtherHeadingsAndAsProse(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"a heading of the project's own": {"## Acceptance Gate\n- [ ] the gate passes\n", []string{"the gate passes"}},
		"an abbreviation":                {"## DoD\n\n1. merged\n2. deployed\n", []string{"merged", "deployed"}},
		"prose instead of a list":        {"## Acceptance and evidence\n\nThe export holds a header line.\nA run with no rows exits 0.\n\n## Notes\n\nLater.", []string{"The export holds a header line.", "A run with no rows exits 0."}},
		"a list wins over prose":         {"## Acceptance Criteria\nAll of these:\n- [ ] one\n- [ ] two\n", []string{"one", "two"}},
		"done when":                      {"### Done when:\n- the flag is gone\n", []string{"the flag is gone"}},
		"the standing checklist is not":  {"## Definition of Done\n- [ ] tests pass\n", nil},
		"a heading that only sounds so":  {"## Acceptances pending\n- one\n", nil},
	} {
		if _, got := health.Sections(c.body); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: criteria %q, want %q", name, got, c.want)
		}
	}
}

func TestFrontmatter(t *testing.T) {
	f := parseFront(strings.Join([]string{
		"id: TASK-1", "title: \"A \\\"quoted\\\" title: with a colon\"", "assignee: @name", "empty:", "list: []",
		"inline: [a, 'b, c', \"d\"]", "block:", "  - one", "  - 'two'", "flush:", "- three", "nested:", "  key: value", "  other: [x]",
		"after: last", "url: https://example.com/x", "plain: value # a comment",
	}, "\n"))
	for key, want := range map[string][]string{
		"id": {"TASK-1"}, "title": {`A "quoted" title: with a colon`}, "assignee": {"@name"}, "empty": {}, "list": {},
		"inline": {"a", "b, c", "d"}, "block": {"one", "two"}, "flush": {"three"}, "nested": {}, "after": {"last"},
		"url": {"https://example.com/x"}, "plain": {"value"},
	} {
		if got := f[key]; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %q, want %q", key, got, want)
		}
	}
	for _, src := range []string{"no frontmatter", "---\nnever closed\n", "--- not a fence\nid: x\n---\n", ""} {
		if _, _, ok := splitFront(src); ok {
			t.Errorf("%q counts as having frontmatter", src)
		}
	}
	head, body, ok := splitFront("\n---\nid: x\n---\nbody\n")
	if !ok || head != "id: x\n" || body != "body\n" {
		t.Errorf("split: %q %q %v", head, body, ok)
	}
}
