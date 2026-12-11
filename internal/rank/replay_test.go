package rank

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// freshBacklogs are two backlogs as a session would file them at the start of a project,
// twenty tasks each, every task different work from all the others: a feature, then its
// tests, its documentation, a bug in it.
var freshBacklogs = []struct {
	name   string
	titles []string
}{
	{"web app", []string{
		"Set up the repository and CI",
		"Add user registration",
		"Add login page",
		"Add password reset",
		"Add user profile page",
		"Add tests for user registration",
		"Add tests for the login page",
		"Write README",
		"Deploy to staging",
		"Add logout button",
		"Add email verification",
		"Document the API",
		"Set up the database schema",
		"Add database migrations",
		"Add CI for pull requests",
		"Add password strength meter",
		"Fix login page layout on mobile",
		"Add rate limiting to login",
		"Add dark mode",
		"Dark mode toggle in settings",
	}},
	{"command-line tool", []string{
		"Scaffold the CLI with cobra",
		"Add config file loading",
		"Add --json output flag",
		"Add init command",
		"Add status command",
		"Add tests for config file loading",
		"Add tests for the init command",
		"Document the config file format",
		"Add shell completion",
		"Release binaries with goreleaser",
		"Add --verbose flag",
		"Status command shows wrong exit code",
		"Init command overwrites existing config file",
		"Add version command",
		"Document the status command",
		"Add Homebrew formula",
		"Config file loading ignores environment variables",
		"Add --json output to the status command",
		"Add integration tests for the CLI",
		"Init command: add --force flag",
	}},
}

// replaySeeds are the shuffled orders a backlog is filed in beside the order it was
// written in (seed 0).
var replaySeeds = []int64{0, 1, 2, 3}

// replay files tasks one after another into an empty store, in the order given by seed
// (0: as listed, else shuffled), asking r about each before it is stored. It returns
// one line for every task that r would have stopped.
func replay(t testing.TB, r Ranker, tasks []testTask, seed int64) (stops []string) {
	t.Helper()
	order := append([]testTask{}, tasks...)
	if seed != 0 {
		rand.New(rand.NewSource(seed)).Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	db := newStore(t)
	defer db.Close()
	titles := map[int64]string{}
	for _, x := range order {
		ms, err := r.Duplicates(context.Background(), db, draftOf(x), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.Strong {
				stops = append(stops, fmt.Sprintf("with %d tasks stored: %q is stopped by %q (score %.3f, %q)",
					len(titles), x.Title, titles[m.TaskID], m.Score, m.Reasons))
				break
			}
		}
		titles[addTask(t, db, x)] = x.Title
	}
	return stops
}

// devTasks are the stored tasks of the development fixture, background first: all of
// them different pieces of work.
func devTasks(t testing.TB) []testTask {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	tasks := append([]testTask{}, f.Background...)
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		tasks = append(tasks, p.Stored)
	}
	return tasks
}

// replaySets are the backlogs that TestReplay files: the stored tasks of the development
// fixture, which are all different work (its guarantee), and the fresh backlogs.
func replaySets(t testing.TB) (names []string, sets [][]testTask) {
	names, sets = []string{"development fixture"}, [][]testTask{devTasks(t)}
	for _, b := range freshBacklogs {
		var tasks []testTask
		for _, title := range b.titles {
			tasks = append(tasks, testTask{Title: title})
		}
		names, sets = append(names, b.name), append(sets, tasks)
	}
	return names, sets
}

// TestReplay measures wrong stops the way a backlog meets them: it grows from nothing,
// and every task is checked against what was filed before it. The pair fixtures ask
// about each report once, against a full store; they cannot see a stored title that
// stops ordinary other work, because few of their reports contain one.
//
// Three backlogs are filed, each in the order written and in three shuffled orders.
// Every task in them is work of its own, so every stop is a wrong stop. The test prints
// stops / tasks filed and fails on any.
func TestReplay(t *testing.T) {
	names, sets := replaySets(t)
	for i, tasks := range sets {
		stopped, filed := 0, 0
		for _, seed := range replaySeeds {
			stops := replay(t, Default(), tasks, seed)
			for _, s := range stops {
				t.Errorf("%s, order %d: %s", names[i], seed, s)
			}
			stopped, filed = stopped+len(stops), filed+len(tasks)
		}
		t.Logf("%-20s %d / %d wrong stops over %d orders", names[i], stopped, filed, len(replaySeeds))
	}
}

// devPairs runs the pair protocol of the eval package on the development fixture: every
// stored task in one store, each report asked once. A paraphrase is stopped when its
// own task is a strong match, an unrelated report when any task is.
func devPairs(t testing.TB, r Ranker) (stopped, paraphrases, wrongly, unrelated int) {
	b, err := os.ReadFile(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	var f devFixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	db := newStore(t)
	defer db.Close()
	for _, x := range f.Background {
		addTask(t, db, x)
	}
	own := map[string]int64{}
	for _, p := range append(append([]devPair{}, f.Paraphrases...), f.Unrelated...) {
		own[p.ID] = addTask(t, db, p.Stored)
	}
	ask := func(p devPair, paraphrase bool) bool {
		ms, err := r.Duplicates(context.Background(), db, draftOf(p.Report), testNow.AddDate(0, 0, -30))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.Strong && (!paraphrase || m.TaskID == own[p.ID]) {
				return true
			}
		}
		return false
	}
	for _, p := range f.Paraphrases {
		if ask(p, true) {
			stopped++
		}
	}
	for _, p := range f.Unrelated {
		if ask(p, false) {
			wrongly++
		}
	}
	return stopped, len(f.Paraphrases), wrongly, len(f.Unrelated)
}

// TestRuleCosts prints what each rule held against a match (apart) costs and buys: the
// pairs of the development fixture stopped and wrongly stopped, and the wrong stops of
// the replays, first with the rules added one after the other and then with each one
// left out of the full set. It asserts nothing; the numbers are for whoever changes a
// rule. Before any of this, with titles and aliases read as one text and the words of
// labels and paths counted, the same measurements were 29/55, 0/56 and 0/700, 9/80,
// 16/80.
func TestRuleCosts(t *testing.T) {
	if testing.Short() {
		t.Skip("files the replays eleven times over")
	}
	names, sets := replaySets(t)
	all := oneName | manyGaps | markWords | numbering
	row := func(what string, without rule) {
		r := lexical{margin: strongMargin, minTasks: smallStore, without: without}
		stopped, paraphrases, wrongly, unrelated := devPairs(t, r)
		line := fmt.Sprintf("%-46s pairs %d/%d stopped, %d/%d wrongly; replay", what, stopped, paraphrases, wrongly, unrelated)
		for i, tasks := range sets {
			stops := 0
			for _, seed := range replaySeeds {
				stops += len(replay(t, r, tasks, seed))
			}
			line += fmt.Sprintf(" %s %d/%d,", names[i], stops, len(tasks)*len(replaySeeds))
		}
		t.Log(strings.TrimSuffix(line, ","))
	}
	row("titles apart, places not compared, no rule", all)
	row("+ one name", all&^oneName)
	row("+ one word swapped among other differences", all&^oneName&^manyGaps)
	row("+ marks of dropped words", numbering)
	row("+ different numbers (all rules)", 0)
	row("all but: one name", oneName)
	row("all but: one word swapped among others", manyGaps)
	row("all but: marks of dropped words", markWords)
	row("all but: different numbers", numbering)
}
