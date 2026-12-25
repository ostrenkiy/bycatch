package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Fixtures for the tests of the read commands: results as the core would return them,
// dated against testNow.

// readFixAgo is a moment d before testNow.
func readFixAgo(d time.Duration) time.Time { return testNow.Add(-d) }

const readFixDay = 24 * time.Hour

// readFixTask builds a task summary whose effective priority is its own.
func readFixTask(id, title string, priority int, age time.Duration) api.TaskSummary {
	return api.TaskSummary{
		ID: id, Title: title, Status: api.StatusOpen, State: api.StateReady,
		Priority: priority, EffectivePriority: priority, CreatedAt: readFixAgo(age),
	}
}

// readFixSession is a harness session id of the usual length; text shows its first
// eight characters.
const readFixSession = "a3f2c1d4-5b6e-4f70-8a91-b2c3d4e5f607"

// readFixPrime is a briefing with something in every section.
func readFixPrime() api.PrimeResult {
	held := readFixTask("T-41", "Fix flaky login test", 1, 2*readFixDay)
	held.Status, held.State = api.StatusActive, api.StateActive
	held.Claim = &api.Claim{
		Session: readFixSession, Actor: "claude-code", Yours: true,
		ClaimedAt: readFixAgo(8 * time.Minute), ExpiresAt: testNow.Add(7*time.Hour + 52*time.Minute),
	}
	bump := readFixTask("T-52", "Bump parser dependency", 3, 3*readFixDay)
	bump.EffectivePriority = 0
	bump.Unblocks = []string{"T-60"}

	return api.PrimeResult{
		Project: "myrepo-3fa9",
		Now:     testNow,
		Actor:   api.Meta{Actor: "claude-code", Kind: api.KindAgent, Session: readFixSession},
		Claims: []api.PrimeClaim{{
			Task: held,
			LastNote: &api.Note{
				ID: 9, Task: "T-41", Kind: api.NoteHandoff, Actor: "codex", ActorKind: api.KindAgent, Session: "b7c1",
				Body:      "Reproduced with -count=50; suspect shared clock in auth_test.go.",
				CreatedAt: readFixAgo(2 * time.Hour),
			},
		}},
		Released: []api.TaskSummary{readFixTask("T-44", "Fix export encoding", 2, 3*readFixDay)},
		Ready: []api.TaskSummary{
			bump,
			readFixTask("T-45", "Speed up the importer", 1, 2*time.Hour),
			readFixTask("T-90", "Document the export flag", 2, 5*readFixDay),
		},
		ReadyTotal: 14,
		Questions: []api.Question{
			{ID: "Q-7", Task: "T-60", Kind: api.QuestionKindQuestion, Text: "Keep v1 API?", Status: api.QuestionOpen, Open: true,
				Source: api.QuestionSourceAsked, Blocks: 4, AskedBy: "codex", AskedKind: api.KindAgent, AskedAt: readFixAgo(3 * readFixDay)},
			{ID: "Q-12", Task: "T-52", Kind: api.QuestionKindProblem, Text: "T-52 bounced 3 times (released 2, reopened 1)", Status: api.QuestionOpen, Open: true,
				Source: api.QuestionSourceRetryCap, Blocks: 1, AskedBy: brand.SystemActor(), AskedKind: api.KindAgent, AskedAt: readFixAgo(readFixDay)},
		},
		QuestionsOpen: 2,
		GroomFindings: 3,
		Lessons: []api.Lesson{
			{ID: "L-3", Kind: api.LessonGotcha, Body: "tests share a package-level clock; reset it in TestMain", Actor: "codex", CreatedAt: readFixAgo(9 * readFixDay)},
		},
		Queue: api.QueueCounts{Ready: 14, Active: 2, Blocked: 1, Waiting: 2, Stuck: 1, Goals: 3, NoCriteria: 0},
	}
}

// readFixNum is a number as it arrives in arguments decoded by readFixArgs.
func readFixNum(n int) json.Number { return json.Number(strconv.Itoa(n)) }

// readFixArgs decodes the arguments of the one call a command made into a JSON object,
// for tests that compare them key by key.
func readFixArgs(t *testing.T, x *testCLI, op string) map[string]any {
	t.Helper()
	call := x.Fake.only(t)
	if call.Op != op {
		t.Fatalf("the command called %s, want %s", call.Op, op)
	}
	var got map[string]any
	dec := json.NewDecoder(strings.NewReader(call.Args))
	dec.UseNumber()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("the arguments are not a JSON object: %v\n%s", err, call.Args)
	}
	return got
}

// readFixTree reads every file under dir into a map from slash-separated relative path
// to content, skipping the directories named in skip. Two trees compare equal exactly
// when no byte differs.
func readFixTree(t *testing.T, dir string, skip ...string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			for _, s := range skip {
				if rel == s {
					return filepath.SkipDir
				}
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}
