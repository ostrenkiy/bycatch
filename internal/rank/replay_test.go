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

// filing is a list of tasks that are all different work, to be filed one after another.
type filing struct {
	name  string
	tasks []testTask
	known int // wrong stops over replaySeeds that are known and explained in replaySets
}

// replaySets are the backlogs that TestReplay files: the stored tasks of the development
// fixture, which are all different work (its guarantee), the fresh backlogs, and the two
// hand-written sets of TestOtherWording, each as its stored tasks followed by its
// unrelated reports.
//
// One pair of the second set is still stopped when the shorter title is filed first:
// "Lobby server leaks sockets when a player disconnects mid-handshake" by "Lobby server
// should reject handshakes from banned players". The two share four words in another
// order, so they neither differ at one place nor share one name, and four words
// outweigh the two the stored title has of its own.
func replaySets(t testing.TB) []filing {
	sets := []filing{{name: "development fixture", tasks: devTasks(t)}}
	for _, b := range freshBacklogs {
		set := filing{name: b.name}
		for _, title := range b.titles {
			set.tasks = append(set.tasks, testTask{Title: title})
		}
		sets = append(sets, set)
	}
	for _, hand := range []struct {
		name        string
		paraphrases [][2]string
		unrelated   []string
		known       int
	}{{"first hand-written", otherParaphrases, otherUnrelated, 0}, {"second hand-written", blindParaphrases, blindUnrelated, 2}} {
		set := filing{name: hand.name, known: hand.known}
		for _, p := range hand.paraphrases {
			set.tasks = append(set.tasks, testTask{Title: p[0]})
		}
		for _, title := range hand.unrelated {
			set.tasks = append(set.tasks, testTask{Title: title})
		}
		sets = append(sets, set)
	}
	return sets
}

// TestReplay measures wrong stops the way a backlog meets them: it grows from nothing,
// and every task is checked against what was filed before it. The pair fixtures ask
// about each report once, against a full store; they cannot see a stored title that
// stops ordinary other work, because few of their reports contain one.
//
// Each backlog is filed in the order written and in three shuffled orders. Every task
// in it is work of its own, so every stop is a wrong stop. The test prints stops / tasks
// filed and fails on any stop that is not a known one (filing.known).
func TestReplay(t *testing.T) {
	for _, set := range replaySets(t) {
		var stops []string
		for _, seed := range replaySeeds {
			for _, s := range replay(t, Default(), set.tasks, seed) {
				stops = append(stops, fmt.Sprintf("order %d, %s", seed, s))
			}
		}
		t.Logf("%-20s %d / %d wrong stops over %d orders", set.name, len(stops), len(set.tasks)*len(replaySeeds), len(replaySeeds))
		if len(stops) > set.known {
			t.Errorf("%s: %d wrong stops, %d known:\n%s", set.name, len(stops), set.known, strings.Join(stops, "\n"))
		}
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
// rule.
func TestRuleCosts(t *testing.T) {
	if testing.Short() {
		t.Skip("files the replays nine times over")
	}
	sets := replaySets(t)
	all := oneName | manyGaps | markWords | numbering
	row := func(what string, without rule) {
		r := lexical{margin: strongMargin, minTasks: smallStore, without: without}
		stopped, paraphrases, wrongly, unrelated := devPairs(t, r)
		line := fmt.Sprintf("%-42s pairs %d/%d stopped, %d/%d wrongly; replay", what, stopped, paraphrases, wrongly, unrelated)
		for _, set := range sets {
			stops := 0
			for _, seed := range replaySeeds {
				stops += len(replay(t, r, set.tasks, seed))
			}
			line += fmt.Sprintf(" %s %d/%d,", set.name, stops, len(set.tasks)*len(replaySeeds))
		}
		t.Log(strings.TrimSuffix(line, ","))
	}
	row("none of the four rules", all)
	row("+ one name", all&^oneName)
	row("+ a difference at one place among others", all&^oneName&^manyGaps)
	row("+ marks of dropped words", numbering)
	row("+ different numbers (all four)", 0)
	row("all but: one name", oneName)
	row("all but: a difference among others", manyGaps)
	row("all but: marks of dropped words", markWords)
	row("all but: different numbers", numbering)
}
