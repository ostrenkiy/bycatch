package scenario

// `health`: a linter for backlogs that coding agents write to. The brief it was built
// from says: it "runs in a repo that has a Backlog.md backlog and in one that has a
// store of this tool, with no setup step, and changes no file. A test asserts the
// working tree is untouched"; the output is "a score from 0 to 100, the five most
// important findings with ids, a reason and a suggested fix, and --json with
// everything. The same input gives the same output."

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/bintest"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/health"
)

// healthSnapshot is every entry under a directory with its kind, permissions, size,
// modification time and content: what "untouched" is held to.
func healthSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Asked of the entry itself, not taken from the listing of its directory:
		// Windows keeps a copy of a directory's times in the listing of its parent
		// and brings it up to date late, so the listing can show an older time until
		// something merely reads the directory, which would look like a change.
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		line := fmt.Sprintf("%s %d %d", info.Mode(), info.Size(), info.ModTime().UnixNano())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(" %x", sha256.Sum256(data))
		}
		out[rel] = line
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func healthUntouched(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	var names []string
	for name := range before {
		names = append(names, name)
	}
	for name := range after {
		if _, ok := before[name]; !ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		if before[name] != after[name] {
			t.Errorf("%s: %s changed:\n before %s\n after  %s", what, name, before[name], after[name])
		}
	}
}

// healthRepo writes a Backlog.md backlog, invented for this test, into dir.
func healthRepo(t *testing.T, dir string) {
	t.Helper()
	task := func(id, title, status, more, body string) string {
		return "---\nid: " + id + "\ntitle: " + title + "\nstatus: " + status + "\n" + more + "---\n\n" + body
	}
	described := "## Description\n\nThe nightly export writes an empty file when the source table has no new rows since the last run.\n\n" +
		"## Acceptance Criteria\n<!-- AC:BEGIN -->\n- [ ] #1 An export with no new rows writes a header line and exits 0\n<!-- AC:END -->\n"
	files := map[string]string{
		"backlog/config.yml": "project_name: \"Fixture\"\nstatuses: [\"To Do\", \"In Progress\", \"Done\"]\n",
		"backlog/tasks/task-1 - Fix-the-flaky-login-test.md": task("task-1", "Fix the flaky login test on CI", "To Do",
			"created_date: '2026-11-20'\npriority: high\n", described),
		"backlog/tasks/task-2 - Fix-the-flaky-login-test.md": task("task-2", "Fix the flaky login test on CI", "To Do",
			"created_date: '2026-11-21'\n", described),
		"backlog/tasks/task-3 - Clean-up.md": task("task-3", "Clean up", "To Do",
			"created_date: '2026-11-22'\n", ""),
		"backlog/tasks/task-4 - Rotate-the-signing-key.md": task("task-4", "Rotate the signing key for webhooks", "To Do",
			"created_date: '2026-01-10'\n", described),
		"backlog/tasks/task-5 - Paginate-the-audit-log.md": task("task-5", "Paginate the audit log endpoint", "In Progress",
			"created_date: '2026-06-01'\nupdated_date: '2026-06-02 10:00'\n", described),
		"backlog/tasks/task-6 - Cache-avatars.md": task("task-6", "Cache avatars at the edge", "To Do",
			"created_date: '2026-11-25'\ndependencies: [task-90]\nparent_task_id: task-8\n", described),
		"backlog/tasks/task-7 - Trim-debug-logging.md": task("task-7", "Trim debug logging in the importer", "Done",
			"created_date: '2026-02-01'\n", ""),
		"backlog/archive/tasks/task-8 - Dropped.md": task("task-8", "Move the billing pages", "To Do", "", ""),
		"backlog/tasks/notes.md":                    "Loose notes, not a task.\n",
		"README.md":                                 "# A repository\n",
	}
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A repository with a Backlog.md backlog and nothing of this tool in it: no project
// file, no store, no init. The check runs, says what it found, and leaves every file as
// it was, in both modes: it never goes to a server.
func TestHealthReadsABacklogMDFolderAndChangesNothing(t *testing.T) {
	bintest.EachMode(t, func(t *testing.T, w *bintest.World) {
		a := w.Actor("claude-code", "agent", "sess-a")
		repo := filepath.Join(t.TempDir(), "repo")
		healthRepo(t, repo)
		sub := filepath.Join(repo, "src", "deep")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		before := healthSnapshot(t, repo)
		storeBefore := healthSnapshot(t, w.DataDir)

		var rep health.Report
		a.JSON(&rep, "health", repo, "--as-of", "2026-12-14").OK()
		if rep.Store != "backlog.md" || rep.Path != "backlog" || rep.Items != 8 || rep.Open != 6 || rep.AsOf != "2026-12-14" {
			t.Fatalf("report head: %+v", rep)
		}
		found := map[string][]string{}
		for _, f := range rep.Findings {
			found[f.Kind] = append(found[f.Kind], strings.Join(f.IDs, "~"))
			if f.Reason == "" || f.Fix == "" || len(f.IDs) == 0 {
				t.Errorf("a finding without ids, a reason or a fix: %+v", f)
			}
		}
		want := map[string][]string{
			health.KindDuplicates: {"task-1~task-2"},
			health.KindNoCriteria: {"task-3"},
			health.KindVague:      {"task-3"},
			health.KindUntouched:  {"task-4"},
			health.KindStalled:    {"task-5"},
			health.KindBrokenLink: {"task-6"},
		}
		for kind, ids := range want {
			if !slices.Equal(found[kind], ids) {
				t.Errorf("%s: got %v, want %v", kind, found[kind], ids)
			}
		}
		if len(found) != len(want) {
			t.Errorf("findings by kind: %v", found)
		}
		if rep.Score <= 0 || rep.Score >= 100 || len(rep.Top) != 5 {
			t.Errorf("score %d, %d top findings", rep.Score, len(rep.Top))
		}
		if len(rep.Skipped) != 1 || rep.Skipped[0].What != "tasks/notes.md" {
			t.Errorf("skipped: %+v", rep.Skipped)
		}

		// From a directory inside the repository, as text, with the other flags, and
		// again: the same input gives the same output.
		first := a.Run("health", sub, "--as-of", "2026-12-14").OK()
		for _, line := range []string{"Of 6 open items, ", "score ", " of 100", "likely duplicates", "task-1 ~ task-2", "fix: ", "top findings"} {
			if !strings.Contains(first.Stdout, line) {
				t.Errorf("the text has no %q:\n%s", line, first.Stdout)
			}
		}
		if again := a.Run("health", sub, "--as-of", "2026-12-14").OK(); again.Stdout != first.Stdout {
			t.Errorf("two runs print different text:\n%s\n%s", first.Stdout, again.Stdout)
		}
		a.Run("health", repo, "--store", "backlog.md", "--limit", "2").OK()
		a.Run("health", repo, "--explain").OK()

		healthUntouched(t, "the repository", before, healthSnapshot(t, repo))
		healthUntouched(t, "the data directory", storeBefore, healthSnapshot(t, w.DataDir))
	})
}

// The tool's own store. The check reads the store file and writes nothing: not the
// working tree, not the store, and not even the release of a claim that has run out,
// which every other command begins with.
func TestHealthReadsItsOwnStoreAndChangesNothing(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	b := w.Actor("codex", "agent", "sess-b")

	why := "the nightly export writes an empty file when the source table has no new rows since the last run"
	a.Run("add", "Fix the flaky login test on CI", "--why", why, "--done-when", "passes 50 runs in a row").OK()
	a.Run("add", "Fix the flaky login test on CI", "--why", why, "--done-when", "passes 50 runs in a row", "--new").OK()
	a.Run("add", "Clean up").OK()
	a.Run("add", "Rotate the signing key for webhooks", "--why", why, "--done-when", "the old key is refused").OK()
	b.Run("claim", "T-4").OK()
	w.Advance(40 * 24 * time.Hour) // the claim has run out, and nobody has run a command since

	tree := healthSnapshot(t, a.Dir)
	stored, err := os.ReadFile(w.StorePath())
	if err != nil {
		t.Fatal(err)
	}

	var rep health.Report
	a.JSON(&rep, "health").OK()
	if rep.Store != brand.Name || rep.Items != 4 || rep.Open != 4 {
		t.Fatalf("report head: %+v", rep)
	}
	found := map[string][]string{}
	for _, f := range rep.Findings {
		found[f.Kind] = append(found[f.Kind], strings.Join(f.IDs, "~"))
	}
	for kind, ids := range map[string][]string{
		health.KindDuplicates: {"T-1~T-2"},
		health.KindNoCriteria: {"T-3"},
		health.KindVague:      {"T-3"},
		// The claim on T-4 ran out, so it is open again, and old like the rest.
		health.KindUntouched: {"T-1", "T-2", "T-3", "T-4"},
	} {
		if !slices.Equal(found[kind], ids) {
			t.Errorf("%s: got %v, want %v", kind, found[kind], ids)
		}
	}
	if len(found[health.KindStalled]) != 0 {
		t.Errorf("a claim that ran out counts as work in progress: %v", found[health.KindStalled])
	}
	text := a.Run("health").OK()
	if !strings.Contains(text.Stdout, brand.Cmd("cancel", "T-2", "--dup-of", "T-1")) {
		t.Errorf("the fix of a likely duplicate is not the command that makes it:\n%s", text.Stdout)
	}

	healthUntouched(t, "the working tree", tree, healthSnapshot(t, a.Dir))
	after, err := os.ReadFile(w.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(stored) {
		t.Error("the store file changed")
	}
	// A write would be in the write-ahead log, beside the file.
	if info, err := os.Stat(w.StorePath() + "-wal"); err == nil && info.Size() != 0 {
		t.Errorf("the store's write-ahead log holds %d bytes: something was written", info.Size())
	}
	// The next ordinary command is the one that releases the claim: it was still held.
	var exp api.ExportResult
	a.JSON(&exp, "export").OK()
	expired := 0
	for _, ev := range exp.Events {
		if ev.Op == "expire" {
			expired++
		}
	}
	if expired != 1 {
		t.Errorf("%d expire events after the first ordinary command, want 1", expired)
	}
}

// A project file and no store yet: there is nothing to lint, and the check does not
// create the store that any other command would.
func TestHealthCreatesNoStore(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	before := healthSnapshot(t, w.DataDir)
	r := a.Run("health", "--json")
	r.Exit(api.ExitNotFound)
	if e := r.Err(); e == nil || e.Code != api.CodeNotFound || len(e.Hints) == 0 {
		t.Fatalf("want a not_found error with a hint, got %s", r.Stdout)
	}
	healthUntouched(t, "the data directory", before, healthSnapshot(t, w.DataDir))
	if _, err := os.Stat(w.StorePath()); err == nil {
		t.Error("the check created the store")
	}
}

// With a server set, the store is somewhere else: the check says so and reads nothing.
func TestHealthDoesNotGoToAServer(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Served)
	a := w.Actor("claude-code", "agent", "sess-a")
	a.Run("add", "Rotate the signing key", "--done-when", "the old key is refused").OK()
	r := a.Run("health", "--json")
	r.Exit(api.ExitUsage)
	if e := r.Err(); e == nil || e.Code != api.CodeUsage || len(e.Hints) == 0 {
		t.Fatalf("want a usage error with a hint, got %s", r.Stdout)
	}
}

// Two backlogs in one directory are the caller's to choose between; none is an error
// that says what was looked for.
func TestHealthWhichBacklog(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	a.Run("add", "Rotate the signing key", "--done-when", "the old key is refused").OK()
	healthRepo(t, a.Dir)

	r := a.Run("health", "--json")
	r.Exit(api.ExitUsage)
	if e := r.Err(); e == nil || !strings.Contains(e.Message, "backlog.md") || !strings.Contains(e.Message, brand.Name) {
		t.Fatalf("want an error that names both stores, got %s", r.Stdout)
	}
	var rep health.Report
	a.JSON(&rep, "health", "--store", "backlog.md").OK()
	if rep.Store != "backlog.md" {
		t.Errorf("--store backlog.md read %q", rep.Store)
	}
	a.JSON(&rep, "health", "--store", brand.Name).OK()
	if rep.Store != brand.Name || rep.Items != 1 {
		t.Errorf("--store %s read %+v", brand.Name, rep)
	}

	empty := t.TempDir()
	r = a.Run("health", empty, "--json")
	r.Exit(api.ExitNotFound)
	a.Run("health", "--store", "jira").Exit(api.ExitUsage)
	a.Run("health", "--as-of", "yesterday").Exit(api.ExitUsage)
	a.Run("health", filepath.Join(empty, "missing")).Exit(api.ExitNotFound)
}

// A repository that commits a Beads file, invented for this test, and nothing else of
// Beads: no database, and no bd to run. The check reads the file, tells deleted issues
// from missing ones, skips a line it cannot read, and leaves every file as it was.
func TestHealthReadsABeadsFileAndChangesNothing(t *testing.T) {
	w := bintest.NewWorld(t, bintest.Local)
	a := w.Actor("claude-code", "agent", "sess-a")
	repo := filepath.Join(t.TempDir(), "repo")
	described := `"description":"Webhook deliveries are signed with a key that has not changed since the service started.","acceptance_criteria":"- [ ] deliveries signed with the old key are refused\n- [ ] the new key is in the vault"`
	lines := []string{
		`{"_schema":"beads-jsonl/1"}`,
		`{"_type":"issue","id":"bx-1","title":"Rotate the webhook signing key",` + described + `,"status":"open","priority":1,"created_at":"2026-12-01T09:00:00Z","updated_at":"2026-12-01T09:00:00Z"}`,
		`{"_type":"issue","id":"bx-2","title":"Clean up","status":"open","priority":2,"created_at":"2026-12-02T09:00:00.5-05:00","updated_at":"2026-12-02T09:00:00.5-05:00"}`,
		`{"_type":"issue","id":"bx-3","title":"Paginate the audit log endpoint",` + described + `,"status":"in_progress","priority":2,"created_at":"2026-05-01T09:00:00Z","updated_at":"2026-06-01T09:00:00Z"}`,
		`not json at all`,
		`{"_type":"issue","id":"bx-4","title":"Cache avatars at the edge",` + described + `,"status":"blocked","priority":3,"created_at":"2026-12-03T09:00:00Z","updated_at":"2026-12-03T09:00:00Z","dependencies":[{"issue_id":"bx-4","depends_on_id":"bx-5","type":"blocks"},{"issue_id":"bx-4","depends_on_id":"bx-6","type":"blocks"}]}`,
		`{"id":"bx-5","title":"Deleted","status":"tombstone","priority":2,"created_at":"2026-11-01T09:00:00Z","updated_at":"2026-11-02T09:00:00Z"}`,
		`{"_type":"issue","id":"bx-6","title":"Trim debug logging","status":"closed","priority":2,"created_at":"2026-11-01T09:00:00Z","updated_at":"2026-11-03T09:00:00Z"}`,
		`{"_type":"issue","id":"bx-7","title":"A wisp","ephemeral":true,"status":"open"}`,
	}
	files := map[string]string{
		".beads/issues.jsonl": strings.Join(lines, "\n") + "\n",
		".beads/config.yaml":  "issue-prefix: bx\n",
		"README.md":           "# A repository\n",
	}
	for name, text := range files {
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := healthSnapshot(t, repo)

	var rep health.Report
	a.JSON(&rep, "health", repo, "--json", "--as-of", "2026-12-14").OK()
	if rep.Store != "beads" || rep.Path != ".beads/issues.jsonl" || rep.Items != 6 || rep.Open != 4 {
		t.Fatalf("report head: %+v", rep)
	}
	found := map[string][]string{}
	for _, f := range rep.Findings {
		found[f.Kind] = append(found[f.Kind], strings.Join(f.IDs, "~"))
	}
	want := map[string][]string{
		health.KindNoCriteria: {"bx-2"},
		health.KindVague:      {"bx-2"},
		health.KindStalled:    {"bx-3"},
		health.KindBrokenLink: {"bx-4"},
	}
	for kind, ids := range want {
		if !slices.Equal(found[kind], ids) {
			t.Errorf("%s: got %v, want %v", kind, found[kind], ids)
		}
	}
	if len(found) != len(want) {
		t.Errorf("findings by kind: %v", found)
	}
	for _, f := range rep.Findings {
		if f.Kind == health.KindBrokenLink && (!strings.Contains(f.Reason, "bx-5") || strings.Contains(f.Reason, "missing")) {
			t.Errorf("a deleted issue reads as missing: %+v", f)
		}
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0].What != "line 5" {
		t.Errorf("skipped: %+v", rep.Skipped)
	}
	a.Run("health", repo, "--store", "beads").OK()

	healthUntouched(t, "the repository", before, healthSnapshot(t, repo))
}
