package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func TestExport(t *testing.T) {
	created := time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)
	dump := api.ExportResult{
		Project:       "demo",
		SchemaVersion: 1,
		ExportedAt:    testNow,
		Tasks: []api.ExportTask{{
			TaskDetail: api.TaskDetail{
				TaskSummary: api.TaskSummary{ID: "T-1", Title: "Export <CSV> & more", Status: "open", State: "ready", Priority: 2, EffectivePriority: 2, CreatedAt: created},
				DoneWhen:    []api.Criterion{{N: 1, Text: "export | head works"}},
				Origin:      api.Origin{Kind: "person", Actor: "ana"},
				UpdatedAt:   created,
			},
			Notes: []api.Note{{ID: 1, Task: "T-1", Kind: "progress", Body: "started", Actor: "ana", ActorKind: "person", CreatedAt: created}},
		}},
		Questions: []api.Question{},
		Lessons:   []api.Lesson{},
		Events:    []api.Event{{ID: 1, At: created, Actor: "ana", ActorKind: "person", Op: "add", Task: "T-1", Summary: "filed by ana"}},
	}

	x := newTestCLI(t)
	x.Fake.reply(api.OpExport, dump)

	text := x.run("export")
	if text.Code != api.ExitOK || text.Stderr != "" {
		t.Fatalf("export: exit %d, stderr %q", text.Code, text.Stderr)
	}
	if call := x.Fake.only(t); call.Op != api.OpExport || call.Args != "{}" {
		t.Errorf("call = %+v", call)
	}
	// Text mode is the same document, indented for a reader.
	if !strings.HasPrefix(text.Stdout, "{\n  \"project\": \"demo\",\n") || !strings.HasSuffix(text.Stdout, "\n}\n") {
		t.Errorf("export should print indented JSON, got:\n%s", text.Stdout)
	}
	if !strings.Contains(text.Stdout, `"title": "Export <CSV> & more"`) {
		t.Errorf("HTML characters are escaped in the dump:\n%s", text.Stdout)
	}

	compact := x.run("export", "--json")
	var fromText, fromJSON api.ExportResult
	oneJSON(t, compact.Stdout, &fromJSON)
	if err := json.Unmarshal([]byte(text.Stdout), &fromText); err != nil {
		t.Fatalf("the text form is not JSON: %v", err)
	}
	if !reflect.DeepEqual(fromText, fromJSON) || !reflect.DeepEqual(fromJSON, dump) {
		t.Errorf("the two forms differ, or differ from the result:\n text %+v\n json %+v", fromText, fromJSON)
	}

	if x.Fake.Closed != 2 {
		t.Errorf("the client was closed %d times over two runs, want 2", x.Fake.Closed)
	}
}

func TestExportTakesNoArguments(t *testing.T) {
	x := newTestCLI(t)
	r := x.run("export", "backlog.json")
	if r.Code != api.ExitUsage || !strings.Contains(r.Stderr, `unexpected argument "backlog.json"`) {
		t.Errorf("exit %d, stderr %q", r.Code, r.Stderr)
	}
	if len(x.Fake.Calls) != 0 {
		t.Errorf("the operation ran")
	}
}

func TestExportPassesAnErrorOn(t *testing.T) {
	x := newTestCLI(t)
	x.Fake.fail(api.OpExport, api.Errorf(api.CodeUnavailable, "the store is busy").Hint("try again in a moment"))
	r := x.run("export")
	if r.Code != api.ExitFailure || r.Stdout != "" || r.Stderr != "error: the store is busy\n  try: try again in a moment\n" {
		t.Errorf("exit %d, stdout %q, stderr %q", r.Code, r.Stdout, r.Stderr)
	}
}
