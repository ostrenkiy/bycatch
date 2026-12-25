package rank_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rank/eval"
)

// backlog is a list of titles as a session files them, every one work of its own, and
// reports that plainly restate one of them (same: the stored title, then the report).
type backlog struct {
	name   string
	titles []string
	same   [][2]string
}

// freshBacklogs are two backlogs as a session would file them at the start of a project,
// twenty tasks each, every task different work from all the others: a feature, then its
// tests, its documentation, a bug in it.
var freshBacklogs = []backlog{
	{name: "web app", titles: []string{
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
	{name: "command-line tool", titles: []string{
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

// attackBacklogs are three backlogs as people file them for three kinds of project:
// short titles, follow-ups, opposites, next versions and several tasks about one
// component. Every title is work of its own. same lists reports that plainly restate a
// stored title in other words.
var attackBacklogs = []backlog{
	{name: "mobile app", titles: []string{
		"Set up the Expo project",
		"Dark mode",
		"Add login page",
		"Add tests for the login page",
		"Login page crashes on Android 12",
		"Add biometric login",
		"Push notifications",
		"Push notifications arrive twice on iOS",
		"Enable crash reporting in release builds",
		"Disable crash reporting in debug builds",
		"Add onboarding screens",
		"Onboarding: skip button does nothing",
		"Upgrade React Native to 0.74",
		"Upgrade React Native to 0.75",
		"Fix typo in README",
		"Add settings screen",
		"Settings screen: add language picker",
		"Localize the app into German",
		"Localize the app into Spanish",
		"Offline mode",
		"Cache images offline",
		"Profile photo upload",
		"Profile photo upload fails on slow networks",
		"Submit build to TestFlight",
		"Add accessibility labels to the tab bar",
	}, same: [][2]string{
		{"Add login page", "Create the login screen"},
		{"Dark mode", "Support a dark theme"},
		{"Push notifications arrive twice on iOS", "iOS users get every push notification two times"},
		{"Login page crashes on Android 12", "App crashes when opening the login page on Android 12"},
		{"Upgrade React Native to 0.74", "Bump React Native to 0.74"},
		{"Profile photo upload fails on slow networks", "Uploading a profile photo fails on a slow connection"},
		{"Onboarding: skip button does nothing", "Skip button in onboarding does nothing when tapped"},
		{"Localize the app into German", "Translate the app into German"},
	}},
	{name: "data pipeline", titles: []string{
		"Set up Airflow",
		"Ingest orders from Postgres",
		"Ingest customers from Postgres",
		"Add tests for the orders ingestion",
		"Orders ingestion is slow",
		"Deduplicate customer records",
		"Backfill orders for 2023",
		"Backfill orders for 2024",
		"Add data quality checks",
		"Data quality checks fail on null emails",
		"Upgrade Spark to 3.5",
		"Upgrade Python to 3.12",
		"Partition the events table by day",
		"Partition the events table by customer",
		"Daily revenue report",
		"Weekly revenue report",
		"Alert on failed DAG runs",
		"Retry failed DAG runs automatically",
		"Fix typo in README",
		"Document the schema of the orders table",
		"Enable Spark adaptive query execution",
		"Disable Spark speculative execution",
		"Migrate the warehouse to BigQuery",
		"Export the daily revenue report to Google Sheets",
		"Reduce the cost of the nightly job",
	}, same: [][2]string{
		{"Orders ingestion is slow", "Ingesting orders takes too long"},
		{"Deduplicate customer records", "Remove duplicate customer records"},
		{"Backfill orders for 2023", "Backfill the 2023 orders"},
		{"Alert on failed DAG runs", "Send an alert when a DAG run fails"},
		{"Upgrade Spark to 3.5", "Bump Spark to 3.5"},
		{"Data quality checks fail on null emails", "Null emails make the data quality checks fail"},
		{"Migrate the warehouse to BigQuery", "Move the warehouse to BigQuery"},
		{"Reduce the cost of the nightly job", "Make the nightly job cheaper"},
	}},
	{name: "infrastructure", titles: []string{
		"Set up Terraform state in S3",
		"Add a staging environment",
		"Add a production environment",
		"Upgrade Terraform to 1.8",
		"Upgrade Kubernetes to 1.30",
		"Upgrade Kubernetes to 1.31",
		"Enable autoscaling for the API",
		"Disable autoscaling for the workers",
		"Add monitoring with Prometheus",
		"Add Grafana dashboards for the API",
		"Alert when disk usage exceeds 80%",
		"Alert when memory usage exceeds 90%",
		"Rotate the database password",
		"Rotate TLS certificates",
		"Fix typo in README",
		"Move secrets to Vault",
		"Add tests for the Terraform modules",
		"Terraform plan fails on the VPC module",
		"Enable deletion protection on RDS",
		"Back up the database nightly",
		"Restore the database from backup in staging",
		"Add a bastion host",
		"Remove the bastion host",
		"Set up log shipping to Loki",
		"Reduce the NAT gateway cost",
	}, same: [][2]string{
		{"Rotate the database password", "Rotate the password of the database"},
		{"Upgrade Terraform to 1.8", "Bump Terraform to 1.8"},
		{"Terraform plan fails on the VPC module", "terraform plan errors out in the VPC module"},
		{"Move secrets to Vault", "Store our secrets in Vault"},
		{"Back up the database nightly", "Nightly database backups"},
		{"Enable autoscaling for the API", "Turn on autoscaling for the API"},
		{"Add monitoring with Prometheus", "Monitor the services with Prometheus"},
		{"Reduce the NAT gateway cost", "NAT gateway costs too much"},
	}},
}

// replaySeeds are the orders a backlog is filed in: as written (0) and three shuffles.
var replaySeeds = []int64{0, 1, 2, 3}

// filing is a set of tasks that are all different work, to be filed one after another.
type filing struct {
	name  string
	tasks *eval.Fixture // every task of it is filed (eval.Replay)
	known int           // wrong stops over replaySeeds that are known and explained in replaySets
}

// tasksOf are tasks that have a title and nothing else.
func tasksOf(titles ...string) []eval.Task {
	tasks := make([]eval.Task, len(titles))
	for i, title := range titles {
		tasks[i] = eval.Task{Title: title}
	}
	return tasks
}

// replaySets are the backlogs that TestReplay files: the stored tasks of the development
// fixture, which are all different work (its guarantee), the fresh backlogs, the backlogs
// of the second attack, and the two hand-written sets of TestOtherWording, each as its
// stored tasks followed by its unrelated reports.
//
// One pair of the second hand-written set is still stopped when the shorter title is
// filed first: "Lobby server leaks sockets when a player disconnects mid-handshake" by
// "Lobby server should reject handshakes from banned players". The two share four words
// in another order, so they neither differ at one place nor share one name, and four
// words outweigh the two the stored title has of its own.
func replaySets(t testing.TB) []filing {
	dev, err := eval.Load(filepath.Join("eval", "testdata", "dev.json"))
	if err != nil {
		t.Skip(err)
	}
	sets := []filing{{name: "development fixture", tasks: dev}}
	for _, b := range append(append([]backlog{}, freshBacklogs...), attackBacklogs...) {
		sets = append(sets, filing{name: b.name, tasks: &eval.Fixture{Background: tasksOf(b.titles...)}})
	}
	for _, hand := range []struct {
		name        string
		paraphrases [][2]string
		unrelated   []string
		known       int
	}{
		{"first hand-written", rank.OtherParaphrases, rank.OtherUnrelated, 0},
		{"second hand-written", rank.BlindParaphrases, rank.BlindUnrelated, 2},
	} {
		set := filing{name: hand.name, known: hand.known, tasks: &eval.Fixture{}}
		for _, p := range hand.paraphrases {
			set.tasks.Background = append(set.tasks.Background, eval.Task{Title: p[0]})
		}
		set.tasks.Background = append(set.tasks.Background, tasksOf(hand.unrelated...)...)
		sets = append(sets, set)
	}
	return sets
}

// wrongStops files a set once in each order of replaySeeds, by the replay protocol of
// the eval package: into an empty store, asking r about each task before it is stored.
// Every task of a set is work of its own, so every stop is a wrong stop. It returns one
// line for each and the number of tasks filed over all the orders.
func wrongStops(t testing.TB, r rank.Ranker, set filing) (stops []string, filed int) {
	t.Helper()
	for _, seed := range replaySeeds {
		res, err := eval.Replay(context.Background(), r, set.tasks, t.TempDir(), seed)
		if err != nil {
			t.Error(err)
			continue
		}
		filed += res.Filed
		for _, s := range res.Stops {
			stops = append(stops, fmt.Sprintf("order %d: %q is stopped by %q", seed, s.Title, s.Against))
		}
	}
	return stops, filed
}

// TestReplay measures wrong stops the way a backlog meets them: it grows from nothing,
// and every task is checked against what was filed before it. The pair fixtures ask
// about each report once, against a full store; they cannot see a stored title that
// stops ordinary other work, because few of their reports contain one.
//
// Each backlog is filed in the order written and in three shuffled orders. The test
// prints stops / tasks filed and fails on any stop that is not a known one
// (filing.known).
func TestReplay(t *testing.T) {
	for _, set := range replaySets(t) {
		stops, filed := wrongStops(t, rank.Default(), set)
		t.Logf("%-20s %d / %d wrong stops over %d orders", set.name, len(stops), filed, len(replaySeeds))
		if len(stops) > set.known {
			t.Errorf("%s: %d wrong stops, %d known:\n%s", set.name, len(stops), set.known, strings.Join(stops, "\n"))
		}
	}
}

// restated asks r about the restatements of the attack backlogs (backlog.same), each
// against its whole backlog, by the pair protocol of the eval package. It returns how
// many are stopped by the task they restate.
func restated(t testing.TB, r rank.Ranker) (stopped, asked int) {
	t.Helper()
	for _, b := range attackBacklogs {
		f := &eval.Fixture{}
		restates := map[string]bool{}
		for i, p := range b.same {
			restates[p[0]] = true
			f.Paraphrases = append(f.Paraphrases, eval.Pair{ID: fmt.Sprint(i), Stored: eval.Task{Title: p[0]}, Report: eval.Task{Title: p[1]}})
		}
		for _, title := range b.titles {
			if !restates[title] {
				f.Background = append(f.Background, eval.Task{Title: title})
			}
		}
		res, err := eval.Run(context.Background(), r, f, t.TempDir())
		if err != nil {
			t.Error(err)
			continue
		}
		stopped, asked = stopped+res.Hits, asked+res.Paraphrases
	}
	return stopped, asked
}

// TestRestatements prints how many plain restatements of the attack backlogs are
// stopped. The number is information: a restatement that slips through costs less than
// a wrong stop, and the rules that keep other work on the same thing apart give some of
// them up.
func TestRestatements(t *testing.T) {
	stopped, asked := restated(t, rank.Default())
	t.Logf("restatements stopped: %d / %d", stopped, asked)
}

// TestRuleCosts prints what each rule held against a match costs and buys: the pairs of
// the development fixture stopped and wrongly stopped, the restatements of the attack
// backlogs stopped, and the wrong stops of the replays, first with the rules added one
// after the other and then with each one left out of the full set. It asserts nothing;
// the numbers are for whoever changes a rule. Go shows them with -v only, so without it the
// test is skipped: it takes longer than the rest of the package together.
func TestRuleCosts(t *testing.T) {
	if testing.Short() || !testing.Verbose() {
		t.Skip("files the replays once for every row, and prints with -v only")
	}
	sets := replaySets(t)
	type row struct {
		what    string
		without []string
	}
	rows := []row{{"none of the rules", rank.Rules}}
	for i, name := range rank.Rules {
		rows = append(rows, row{"+ " + name, rank.Rules[i+1:]})
	}
	for _, name := range rank.Rules {
		rows = append(rows, row{"all but: " + name, []string{name}})
	}
	lines := make([]string, len(rows))
	var wg sync.WaitGroup
	busy := make(chan struct{}, 4)
	for i, x := range rows {
		wg.Add(1)
		go func() {
			defer wg.Done()
			busy <- struct{}{}
			defer func() { <-busy }()
			r := rank.Without(x.without...)
			res, err := eval.Run(context.Background(), r, sets[0].tasks, t.TempDir())
			if err != nil {
				t.Error(err)
				return
			}
			stopped, asked := restated(t, r)
			line := fmt.Sprintf("%-42s pairs %d/%d stopped, %d/%d wrongly; restatements %d/%d; replay",
				x.what, res.Hits, res.Paraphrases, res.FalsePositives, res.Unrelated, stopped, asked)
			for _, set := range sets {
				stops, filed := wrongStops(t, r, set)
				line += fmt.Sprintf(" %s %d/%d,", set.name, len(stops), filed)
			}
			lines[i] = strings.TrimSuffix(line, ",")
		}()
	}
	wg.Wait()
	for _, line := range lines {
		t.Log(line)
	}
}
