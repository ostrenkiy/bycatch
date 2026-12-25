package beads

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

// repo writes text as .beads/issues.jsonl of a new directory. Every record in these
// tests is invented.
func repo(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".beads", "issues.jsonl"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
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

func ids(b *health.Backlog) []string {
	var out []string
	for _, it := range b.Items {
		out = append(out, it.ID)
	}
	return out
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t.UTC()
}

// A record as bd writes it today: a header line, _type, edges embedded in the issue,
// and fields the check does not use.
const current = `{"_schema":"beads-jsonl/1","exported_at":"2026-12-01T10:00:00Z"}
{"_type":"issue","id":"kv-7q2","title":"Compact the write-ahead log on idle","description":"The log grows without bound while the store is idle.","design":"Run compaction from the idle timer.","notes":"Seen on the staging box.","acceptance_criteria":"## Done when\n- [ ] the log is under 4 MiB after an idle hour\n* [x] compaction never blocks a write\n1. a metric reports the last compaction\n\n2) restart keeps the compacted log\nplain line without a marker","status":"in_progress","priority":1,"issue_type":"task","assignee":"someone","owner":"someone@example.invalid","created_at":"2026-11-02T08:15:00.123456789-08:00","updated_at":"2026-11-30T23:59:59+02:00","labels":["storage"," ","perf"],"dependencies":[{"issue_id":"kv-7q2","depends_on_id":"kv-1aa","type":"blocks","created_at":"2026-11-02T08:15:00Z","created_by":"someone","metadata":{}},{"issue_id":"kv-7q2","depends_on_id":"kv-epic","type":"parent-child"},{"issue_id":"kv-7q2","depends_on_id":"kv-3cc","type":"related"},{"issue_id":"kv-7q2","depends_on_id":"kv-4dd","type":"discovered-from"},{"issue_id":"kv-7q2","depends_on_id":"kv-5ee","type":"waits-for"},{"issue_id":"kv-7q2","depends_on_id":"kv-1aa","type":"blocks"}],"dependency_count":1,"dependent_count":0,"comment_count":0,"comments":[],"some_future_field":{"x":1}}
{"_type":"issue","id":"kv-1aa","title":"Measure the log size","status":"closed","priority":0,"created_at":"2026-10-01T00:00:00Z","updated_at":"2026-10-02T00:00:00Z","closed_at":"2026-10-02T00:00:00Z"}
{"_type":"issue","id":"kv-epic","title":"Storage upkeep","issue_type":"epic","status":"open","priority":4,"created_at":"2026-09-01T00:00:00Z","updated_at":"2026-09-01T00:00:00Z"}
{"_type":"memory","key":"style","value":"short commits"}
`

func TestReadsAnIssueOfTheCurrentShape(t *testing.T) {
	b := load(t, repo(t, current))
	if b.Store != "beads" || b.Path != ".beads/issues.jsonl" || b.Suggest != nil {
		t.Errorf("backlog head: %q %q", b.Store, b.Path)
	}
	if got := ids(b); !reflect.DeepEqual(got, []string{"kv-1aa", "kv-7q2", "kv-epic"}) {
		t.Fatalf("items: %v", got)
	}
	if len(b.Skipped) != 0 {
		t.Errorf("skipped: %+v", b.Skipped)
	}
	it := item(t, b, "kv-7q2")
	want := health.Item{
		ID:    "kv-7q2",
		Title: "Compact the write-ahead log on idle",
		Body:  "The log grows without bound while the store is idle.\nRun compaction from the idle timer.\nSeen on the staging box.",
		Criteria: []string{
			"the log is under 4 MiB after an idle hour",
			"compaction never blocks a write",
			"a metric reports the last compaction",
			"restart keeps the compacted log",
			"plain line without a marker",
		},
		Status:    health.Active,
		Priority:  2,
		Parent:    "kv-epic",
		DependsOn: []string{"kv-1aa"},
		Labels:    []string{"storage", "perf"},
		Created:   utc("2026-11-02T16:15:00.123456789Z"),
		Updated:   utc("2026-11-30T21:59:59Z"),
	}
	if !reflect.DeepEqual(it, want) {
		t.Errorf("got  %+v\nwant %+v", it, want)
	}
	if p := item(t, b, "kv-1aa").Priority; p != 1 {
		t.Errorf("priority 0 reads as %d, want 1", p)
	}
	if p := item(t, b, "kv-epic").Priority; p != 5 {
		t.Errorf("priority 4 reads as %d, want 5", p)
	}
}

func TestStatus(t *testing.T) {
	for _, c := range []struct {
		status  string
		want    health.Status
		shelved bool
	}{
		{"open", health.Open, false},
		{"", health.Open, false},
		{"in_progress", health.Active, false},
		{"hooked", health.Active, false},
		{"blocked", health.Open, false},
		{"deferred", health.Open, false},
		{"needs-review", health.Open, false}, // a project's own
		{"closed", health.Done, false},
		{"tombstone", health.Canceled, false},
		{"draft", health.Open, true},
	} {
		b := load(t, repo(t, `{"id":"s-1","title":"x","status":"`+c.status+`"}`))
		it := item(t, b, "s-1")
		if it.Status != c.want || it.Shelved != c.shelved {
			t.Errorf("%q: %s shelved=%v, want %s shelved=%v", c.status, it.Status, it.Shelved, c.want, c.shelved)
		}
	}
}

// Beads before its Dolt database, and br: no _type, no header, deletions kept as
// tombstone rows, br's extra fields, metadata as a string, comment ids as numbers.
const classic = `{"id":"app-1","title":"Old sequential id","status":"open","priority":2,"issue_type":"bug","created_at":"2025-06-01T09:00:00Z","updated_at":"2025-06-01T09:00:00Z","dependencies":[{"issue_id":"app-1","depends_on_id":"app-2","type":"blocks","created_at":"2025-06-01T09:00:00Z","created_by":"dev"}]}
{"id":"app-2","title":"Deleted one","status":"tombstone","priority":2,"issue_type":"task","created_at":"2025-06-01T09:00:00Z","updated_at":"2025-06-02T09:00:00Z","deleted_at":"2025-06-02T09:00:00Z","deleted_by":"dev","delete_reason":"mistake","original_type":"task"}
{"id":"rs-9k","title":"A br issue","description":"Written by the port.","status":"closed","priority":3,"issue_type":"docs","estimated_minutes":0,"created_at":"2026-03-04T05:06:07.000000001Z","updated_at":"2026-03-05T05:06:07.5Z","closed_by_agent_name":"Agent","bypassed_policy":false,"source_repo":".","compaction_level":0,"original_size":0,"labels":["docs"],"dependencies":[{"issue_id":"rs-9k","depends_on_id":"rs-root","type":"parent-child","created_at":"2026-03-04T05:06:07Z","created_by":"dev","metadata":"{}","thread_id":""}],"comments":[{"id":12,"issue_id":"rs-9k","author":"dev","text":"ok","created_at":"2026-03-04T05:06:07Z"}]}
{"id":"rs-root","title":"Docs pass","status":"invalid","created_at":"not a date"}
`

func TestReadsClassicAndPortRecords(t *testing.T) {
	b := load(t, repo(t, classic))
	if got := ids(b); !reflect.DeepEqual(got, []string{"app-1", "app-2", "rs-9k", "rs-root"}) {
		t.Fatalf("items: %v", got)
	}
	if it := item(t, b, "app-1"); !reflect.DeepEqual(it.DependsOn, []string{"app-2"}) || it.Priority != 3 {
		t.Errorf("app-1: %+v", it)
	}
	if it := item(t, b, "app-2"); it.Status != health.Canceled {
		t.Errorf("a tombstone: %+v", it)
	}
	br := item(t, b, "rs-9k")
	if br.Status != health.Done || br.Parent != "rs-root" || br.Body != "Written by the port." ||
		!br.Created.Equal(utc("2026-03-04T05:06:07.000000001Z")) || !br.Updated.Equal(utc("2026-03-05T05:06:07.5Z")) {
		t.Errorf("rs-9k: %+v", br)
	}
	root := item(t, b, "rs-root")
	if root.Status != health.Open || root.Priority != 0 || !root.Created.IsZero() {
		t.Errorf("rs-root: %+v", root)
	}
}

func TestDependencyShapes(t *testing.T) {
	// The edge record of the file, an edge with no type (blocks, by default), and the
	// shape bd show prints: the target issue with a dependency_type.
	b := load(t, repo(t, `{"id":"d-1","title":"x","dependencies":[{"issue_id":"d-1","depends_on_id":"d-2"},{"id":"d-3","title":"y","dependency_type":"blocks"},{"id":"d-4","dependency_type":"parent-child"},{"issue_id":"d-1","depends_on_id":"d-1","type":"blocks"},{"issue_id":"d-1","depends_on_id":"other:ext-1","type":"blocks"}]}
{"id":"d-2","title":"x"}
{"id":"d-9","title":"x","dependencies":[{"issue_id":"d-2","depends_on_id":"d-9","type":"blocks"},{"depends_on_id":"d-1","type":"blocks"}]}
{"id":"d-8","title":"x","dependencies":"not a list"}
`))
	if it := item(t, b, "d-1"); !reflect.DeepEqual(it.DependsOn, []string{"d-2", "d-3", "other:ext-1"}) || it.Parent != "d-4" {
		t.Errorf("d-1: %+v", it)
	}
	// An edge stored on another issue is still read in its own direction.
	if it := item(t, b, "d-2"); !reflect.DeepEqual(it.DependsOn, []string{"d-9"}) {
		t.Errorf("d-2: %+v", it)
	}
	if it := item(t, b, "d-9"); !reflect.DeepEqual(it.DependsOn, []string{"d-1"}) {
		t.Errorf("d-9: %+v", it)
	}
	if it := item(t, b, "d-8"); it.DependsOn != nil {
		t.Errorf("d-8: %+v", it)
	}
}

func TestHierarchicalIDsNameTheirParent(t *testing.T) {
	b := load(t, repo(t, `{"id":"h-a3f8","title":"epic"}
{"id":"h-a3f8.1","title":"child"}
{"id":"h-a3f8.1.2","title":"grandchild"}
{"id":"h-b7.1","title":"no such parent in the file"}
{"id":"h-c.x","title":"not a numbered child"}
{"id":"h-c","title":"x"}
{"id":"h-a3f8.3","title":"an edge wins","dependencies":[{"issue_id":"h-a3f8.3","depends_on_id":"h-c","type":"parent-child"}]}
`))
	for id, want := range map[string]string{
		"h-a3f8": "", "h-a3f8.1": "h-a3f8", "h-a3f8.1.2": "h-a3f8.1", "h-b7.1": "", "h-c.x": "", "h-a3f8.3": "h-c",
	} {
		if got := item(t, b, id).Parent; got != want {
			t.Errorf("%s: parent %q, want %q", id, got, want)
		}
	}
}

func TestRecordsThatAreNotWorkAreLeftOut(t *testing.T) {
	b := load(t, repo(t, `{"id":"w-1","title":"wisp","ephemeral":true}
{"id":"w-2","title":"template","is_template":true}
{"id":"w-3","title":"patrol","wisp_type":"patrol"}
{"id":"w-4","title":"a mail","issue_type":"message"}
{"id":"w-5","title":"an agent","issue_type":"agent"}
{"id":"w-6","title":"a role","issue_type":"role"}
{"id":"w-7","title":"a gate","issue_type":"gate"}
{"id":"w-8","title":"a molecule","issue_type":"molecule"}
{"id":"w-8b","title":"a convoy that tracks an issue","issue_type":"convoy"}
{"id":"w-9","title":"pinned context","status":"pinned"}
{"id":"w-10","title":"scratch","storage_class":"ephemeral"}
{"_type":"comment","id":"w-11","text":"not an issue"}
{"id":"w-12","title":"plain work","ephemeral":false,"is_template":false,"issue_type":"chore"}
{"id":"bd-wisp-x7k2","title":"a step of a wisp, known by its id alone","issue_type":"task","status":"open"}
`))
	if got := ids(b); !reflect.DeepEqual(got, []string{"w-12"}) || len(b.Skipped) != 0 {
		t.Errorf("items %v, skipped %+v", got, b.Skipped)
	}
}

func TestBadLinesAreSkippedAndTheRestRead(t *testing.T) {
	long := `{"id":"l-2","title":"` + strings.Repeat("a", maxLine) + `"}`
	b := load(t, repo(t, "{\"id\":\"l-1\",\"title\":\"x\"}\n\n<<<<<<< HEAD\n"+long+"\n[1,2]\n{\"title\":\"no id\"}\n{\"id\":\"l-3\",\"title\":\"x\",\"priority\":\"high\",\"labels\":\"one\"}\r\n{\"id\":\"l-4\",\"title\":\"last, no newline\"}"))
	if got := ids(b); !reflect.DeepEqual(got, []string{"l-1", "l-3", "l-4"}) {
		t.Errorf("items: %v", got)
	}
	want := []health.Skipped{
		{What: "line 3", Why: "not a JSON object"},
		{What: "line 4", Why: "longer than 1 MiB"},
		{What: "line 5", Why: "not a JSON object"},
		{What: "line 6", Why: "no id"},
	}
	if !reflect.DeepEqual(b.Skipped, want) {
		t.Errorf("skipped: %+v", b.Skipped)
	}
	if it := item(t, b, "l-3"); it.Priority != 0 || it.Labels != nil {
		t.Errorf("fields of the wrong type: %+v", it)
	}
}

func TestOnlyARegularFileIsRead(t *testing.T) {
	outside := repo(t, `{"id":"o-1","title":"outside"}`)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	if (Adapter{}).Find(dir) {
		t.Error("found a backlog in an empty .beads folder")
	}
	if err := os.Symlink(filepath.Join(outside, ".beads", "issues.jsonl"), filepath.Join(dir, ".beads", "issues.jsonl")); err != nil {
		t.Skip("no links here:", err)
	}
	if (Adapter{}).Find(dir) {
		t.Error("a link was taken for the file")
	}
	if _, err := (Adapter{}).Load(context.Background(), dir); err == nil {
		t.Error("a link was read")
	}
	if !(Adapter{}).Find(outside) {
		t.Error("the file itself was not found")
	}
}

func TestCriteria(t *testing.T) {
	for in, want := range map[string][]string{
		"":                        nil,
		"one free sentence":       {"one free sentence"},
		"- a\n-  b \n\n* [ ] c":   {"a", "b", "c"},
		"[x] done\n[ ] not yet":   {"done", "not yet"},
		"# Heading\n10. tenth":    {"tenth"},
		"1.5 GB limit holds":      {"1.5 GB limit holds"},
		"-no space is not a list": {"-no space is not a list"},
	} {
		if got := criteria(in); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// endless is a file that never ends: one short issue line after another.
type endless struct{ at int }

func (e *endless) Read(p []byte) (int, error) {
	const line = "{\"id\":\"e-1\",\"title\":\"again\"}\n"
	for i := range p {
		p[i] = line[e.at%len(line)]
		e.at++
	}
	return len(p), nil
}

func TestReadingStopsAtTheFileCap(t *testing.T) {
	var last string
	calls := 0
	err := lines(context.Background(), &endless{}, func(n int, line []byte, why string) {
		calls++
		last = why
	})
	if err != nil || !strings.HasPrefix(last, "the file is larger than 64 MiB") || calls < 1000 {
		t.Errorf("err %v, %d lines, last %q", err, calls, last)
	}
}

// Criteria written into the description under a heading count, as they do in a
// Backlog.md task; the field made for them still comes first.
func TestCriteriaInsideTheDescription(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".beads"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := `{"id":"bd-1","title":"Export job writes an empty file","status":"open","description":"The nightly export is empty.\n\n## Acceptance Criteria\n- [ ] a header line is written\n- [ ] exit code 0\n\n## Notes\nSeen twice."}
{"id":"bd-2","title":"Rotate the signing key","status":"open","acceptance_criteria":"the old key is refused","description":"Plain text.\n\n### Done when\nthe new key signs"}
{"id":"bd-3","title":"Trim the logs","status":"open","description":"Only a description here."}
`
	if err := os.WriteFile(filepath.Join(dir, ".beads", "issues.jsonl"), []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := Adapter{}.Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"bd-1": {"a header line is written", "exit code 0"},
		"bd-2": {"the old key is refused", "the new key signs"},
		"bd-3": nil,
	}
	for _, it := range b.Items {
		if !reflect.DeepEqual(it.Criteria, want[it.ID]) {
			t.Errorf("%s: criteria %q, want %q", it.ID, it.Criteria, want[it.ID])
		}
	}
	if got := b.Items[0].Body; got != "The nightly export is empty.\nSeen twice." {
		t.Errorf("body %q", got)
	}
}
