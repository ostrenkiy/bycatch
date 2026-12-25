package core

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// export (DESIGN section 5): everything, as ExportResult.

func (a *actor) export() api.ExportResult {
	a.w.t.Helper()
	return ok[api.ExportResult](a, api.OpExport, api.ExportArgs{})
}

// asJSON renders a value for comparison.
func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// usedBacklog builds a store that several sessions have worked in: a simulation's worth
// of operations, and on top of it the things a simulation does not do.
func usedBacklog(t *testing.T, seed uint64, steps int) *world {
	t.Helper()
	s := newSimulation(t, seed)
	w := s.w
	a, maria := w.agent("s1"), w.person("maria")
	// Tags of every kind, an alias, related links, lessons with and without a task, one
	// of them superseded, a question about no task, and a pair filed with --new.
	first := a.file("Fix flaky login test", withWhy("fails 1 run in 10"), withLabels("ci", "auth"), withPaths("internal/auth"), withKeywords("flaky", "clock"))
	a.add(api.AddArgs{Title: "Login test fails randomly", Why: "seen twice today", DupOf: first, Keywords: []string{"random"}})
	second := a.file("Stabilise CI", relatedTo(first))
	w.ranker.strong("Login flakes on CI", first)
	a.file("Login flakes on CI", asNew(), blockedBy(second))
	a.claim(first)
	l1 := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "tests share a clock",
		Keywords: []string{"clock"}, Labels: []string{"ci"}, Paths: []string{"internal/auth"}}).Lesson
	ok[api.NoteResult](maria, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonHowTo, Body: "reset the clock in TestMain", Supersedes: l1})
	ok[api.AskResult](maria, api.OpAsk, api.AskArgs{Text: "Is CI ours to change?", General: true})
	a.handoff(first, "half way")
	for i := 0; i < steps; i++ {
		if i%40 == 39 {
			w.advance(9 * time.Hour)
		}
		s.step()
	}
	// One task in each of the common states, whatever the simulation left behind.
	blocker := a.file("blocker of the fixture")
	a.file("blocked in the fixture", blockedBy(blocker))
	w.agent("fixture-holder").claim(a.file("claimed in the fixture"))
	a.done(a.file("done in the fixture"))
	a.cancel(a.file("canceled in the fixture"), "not needed")
	return w
}

// Every exported record is the record the single-record operations report, and nothing
// in the store is left out.
func TestExportHoldsEverything(t *testing.T) {
	steps := 220
	if testing.Short() || raceEnabled {
		steps = 120
	}
	w := usedBacklog(t, 31, steps)
	observer := w.agent("observer")
	ex := observer.export()

	if ex.Project != testProject || ex.SchemaVersion != store.SchemaVersion || !ex.ExportedAt.Equal(w.now()) {
		t.Errorf("header: project %q, schema %d, exported at %v", ex.Project, ex.SchemaVersion, ex.ExportedAt)
	}

	// Tasks: every one, in id order, each as show reports it.
	if want := w.count(`SELECT count(*) FROM task`); len(ex.Tasks) != want || want < 15 {
		t.Fatalf("%d tasks exported, the store has %d", len(ex.Tasks), want)
	}
	notes := 0
	for i, task := range ex.Tasks {
		if task.ID != ref(int64(i+1)) {
			t.Fatalf("task %d of the export is %s; tasks are not in id order", i, task.ID)
		}
		brief := *ok[api.ShowResult](observer, api.OpShow, api.ShowArgs{ID: task.ID, MaxTokens: 1_000_000, Notes: -1}).Brief
		if got, want := asJSON(t, task.TaskDetail), asJSON(t, brief.Task); got != want {
			t.Errorf("%s as exported\n  %s\nas shown\n  %s", task.ID, got, want)
		}
		// Links, both ways round for the ones without a direction.
		if got, want := task.Blocks, ids(brief.Blocks); !sameSet(got, want) {
			t.Errorf("%s blocks %v, show lists %v", task.ID, got, want)
		}
		if got, want := task.Related, ids(brief.Related); !sameSet(got, want) {
			t.Errorf("%s is related to %v, show lists %v", task.ID, got, want)
		}
		for _, list := range [][]string{task.Blocks, task.Related} {
			for j := 1; j < len(list); j++ {
				if num(list[j-1]) >= num(list[j]) {
					t.Errorf("%s: linked tasks %v are not in id order", task.ID, list)
				}
			}
		}
		// Notes, oldest first; show lists the same notes newest first.
		if len(task.Notes) != len(brief.Notes) {
			t.Errorf("%s has %d notes in the export and %d in show", task.ID, len(task.Notes), len(brief.Notes))
			continue
		}
		for j, n := range task.Notes {
			if got, want := asJSON(t, n), asJSON(t, brief.Notes[len(brief.Notes)-1-j]); got != want {
				t.Errorf("%s note %d as exported %s, as shown %s", task.ID, j, got, want)
			}
		}
		notes += len(task.Notes)
	}
	if want := w.count(`SELECT count(*) FROM note WHERE kind <> 'lesson'`); notes != want || want < 10 {
		t.Errorf("%d notes exported, the store has %d", notes, want)
	}
	states := map[string]bool{}
	for _, task := range ex.Tasks {
		states[task.State] = true
	}
	for _, state := range []string{api.StateReady, api.StateActive, api.StateBlocked, api.StateDone, api.StateCanceled} {
		if !states[state] {
			t.Errorf("no exported task is %s; the fixture does not exercise it", state)
		}
	}

	// Questions and lessons: every one, in id order, each as show reports it.
	if want := w.count(`SELECT count(*) FROM question`); len(ex.Questions) != want || want < 3 {
		t.Fatalf("%d questions exported, the store has %d", len(ex.Questions), want)
	}
	for i, q := range ex.Questions {
		if q.ID != qref(int64(i+1)) {
			t.Fatalf("question %d of the export is %s", i, q.ID)
		}
		shown := *ok[api.ShowResult](observer, api.OpShow, api.ShowArgs{ID: q.ID}).Question
		if got, want := asJSON(t, q), asJSON(t, shown); got != want {
			t.Errorf("%s as exported\n  %s\nas shown\n  %s", q.ID, got, want)
		}
	}
	lessons := w.rows(`SELECT 'L-' || id FROM note WHERE kind = 'lesson' ORDER BY id`)
	if len(ex.Lessons) != len(lessons) || len(lessons) < 2 {
		t.Fatalf("%d lessons exported, the store has %d", len(ex.Lessons), len(lessons))
	}
	superseded := false
	for i, l := range ex.Lessons {
		shown := *ok[api.ShowResult](observer, api.OpShow, api.ShowArgs{ID: lessons[i]}).Lesson
		if got, want := asJSON(t, l), asJSON(t, shown); got != want {
			t.Errorf("%s as exported\n  %s\nas shown\n  %s", lessons[i], got, want)
		}
		superseded = superseded || l.SupersededBy != ""
	}
	if !superseded || len(ex.Lessons[0].Keywords) == 0 || len(ex.Lessons[0].Labels) == 0 || len(ex.Lessons[0].Paths) == 0 {
		t.Errorf("the first lesson lost its tags or its successor: %+v", ex.Lessons[0])
	}

	// The whole log, in id order, as the events view has it.
	view := w.rows(`SELECT id, at, actor, actor_kind, session, op, COALESCE('T-' || task, ''), COALESCE('Q-' || question, ''), summary, data FROM events ORDER BY id`)
	if len(ex.Events) != len(view) {
		t.Fatalf("%d events exported, the log has %d", len(ex.Events), len(view))
	}
	for i, e := range ex.Events {
		data := "{}"
		if e.Data != nil {
			data = string(e.Data)
		}
		got := strings.Join([]string{strconv.FormatInt(e.ID, 10), e.At.Format(time.RFC3339), e.Actor, e.ActorKind, e.Session, e.Op, e.Task, e.Question, e.Summary, data}, "|")
		if got != view[i] {
			t.Errorf("event %d as exported\n  %s\nin the log\n  %s", i, got, view[i])
		}
	}

	// Aliases and tags of every kind came through.
	first := ex.Tasks[num(w.one(`SELECT 'T-' || task_id FROM tag WHERE kind = 'alias' ORDER BY task_id LIMIT 1`))-1]
	if len(first.Aliases) == 0 || len(first.Keywords) == 0 || len(first.Paths) == 0 || len(first.Labels) == 0 {
		t.Errorf("%s lost tags: %+v", first.ID, first.TaskDetail)
	}

	// Export reads: nothing changed.
	before := w.snapshot()
	observer.export()
	if after := w.snapshot(); after != before {
		t.Errorf("export changed the store:\n%s", diffLines(before, after))
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	in := map[string]bool{}
	for _, x := range a {
		in[x] = true
	}
	for _, x := range b {
		if !in[x] {
			return false
		}
	}
	return true
}

// The export is one JSON document that decodes into ExportResult with nothing left
// over and encodes back to the same bytes; the same store gives the same bytes again.
func TestExportRoundTripsThroughJSON(t *testing.T) {
	w := usedBacklog(t, 32, 180)
	// Whose claims are "yours" depends on who asks, so the two callers below are
	// sessions that hold none.
	raw, err := w.hub.Dispatch(t.Context(), testProject, api.OpExport, w.agent("observer").meta, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ex api.ExportResult
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ex); err != nil {
		t.Fatalf("the export does not decode into ExportResult: %v", err)
	}
	again, err := json.Marshal(ex)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, again) {
		t.Errorf("the export changed on its way through ExportResult: %d bytes out, %d bytes back\n%s", len(raw), len(again), firstDifference(raw, again))
	}
	if len(ex.Tasks) < 20 || len(ex.Events) < 100 {
		t.Errorf("the export holds %d tasks and %d events; the fixture is too small to mean much", len(ex.Tasks), len(ex.Events))
	}

	// Deterministic: the same store, the same bytes, whoever asks from whichever Hub.
	other := w.newHub()
	defer other.Close()
	second, err := other.Dispatch(t.Context(), testProject, api.OpExport, w.person("olga").meta, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, second) {
		t.Errorf("a second export of the same store differs:\n%s", firstDifference(raw, second))
	}

	// Event data comes through as the JSON object it is, not as a string of JSON.
	withData := false
	for _, e := range ex.Events {
		if e.Data != nil {
			withData = true
			if !json.Valid(e.Data) || e.Data[0] != '{' {
				t.Errorf("event %d data is %s", e.ID, e.Data)
			}
		}
	}
	if !withData {
		t.Error("no exported event carries data")
	}
}

func firstDifference(a, b []byte) string {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			from, to := max(i-80, 0), min(i+80, n)
			return "first: ..." + string(a[from:to]) + "...\nthen:  ..." + string(b[from:to]) + "..."
		}
	}
	return "one is a prefix of the other"
}

func TestExportOfAnEmptyStore(t *testing.T) {
	w := newWorld(t)
	raw, err := w.hub.Dispatch(t.Context(), testProject, api.OpExport, agentMeta, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"project":"proj","schema_version":1,"exported_at":"2026-12-10T09:00:00Z","tasks":[],"questions":[],"lessons":[],"events":[]}`
	if string(raw) != want {
		t.Errorf("export of an empty store\n  %s\nwant\n  %s", raw, want)
	}
	// It takes no arguments, and says so when given one.
	if _, err := dispatch(t, w.hub, testProject, api.OpExport, agentMeta, `{"limit": 3}`); err == nil || err.Code != api.CodeUsage {
		t.Errorf("export with an argument: %v", err)
	}
}

// The bounce count of every task in an export is the count show reports, also across
// answers to retry-cap problems and across releases that a later claim forgave.
func TestExportBounceCounts(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	steps := map[string][]step{
		"never bounced":               {claimBy("x"), doneBy("x")},
		"two handoffs":                {claimBy("x"), handoffBy("x"), claimBy("y"), handoffBy("y")},
		"a release that was forgiven": {claimBy("x"), endOf("x"), claimBy("x")},
		"stuck":                       {claimBy("x"), releaseBy("x"), claimBy("y"), releaseBy("y"), claimBy("z"), releaseBy("z")},
		"answered, then one more":     {claimBy("x"), releaseBy("x"), claimBy("y"), releaseBy("y"), claimBy("z"), releaseBy("z"), answerCap(), claimBy("v"), handoffBy("v")},
		"reopened":                    {claimBy("x"), doneBy("x"), reopenBy("maria", "not right")},
	}
	want := map[string]int{"never bounced": 0, "two handoffs": 2, "a release that was forgiven": 0, "stuck": 3, "answered, then one more": 1, "reopened": 1}
	tasks := map[string]string{}
	for _, name := range []string{"never bounced", "two handoffs", "a release that was forgiven", "stuck", "answered, then one more", "reopened"} {
		id := a.file(name)
		tasks[id] = name
		for _, s := range steps[name] {
			s(w, id)
		}
	}
	for _, task := range a.export().Tasks {
		name := tasks[task.ID]
		if task.Bounces != want[name] {
			t.Errorf("%s (%s): %d bounces exported, want %d", task.ID, name, task.Bounces, want[name])
		}
		if shown := a.show(task.ID).Task.Bounces; shown != task.Bounces {
			t.Errorf("%s (%s): %d bounces exported, show reports %d", task.ID, name, task.Bounces, shown)
		}
	}
}
