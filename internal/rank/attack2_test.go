package rank

import (
	"context"
	"testing"
)

// The tests in this file are the defects a second independent reader found in the
// duplicate check. They fail on purpose: each states what the check should do and does
// not. A wrong stop is the costly error, because `add` then files nothing and asks about
// work that is not the same. No pair here is taken from the eval fixtures.

// attackBacklogs are three backlogs as people file them for three kinds of project:
// short titles, follow-ups, opposites, next versions and several tasks about one
// component. Every title is work of its own. same lists reports that plainly restate a
// stored title in other words.
var attackBacklogs = []struct {
	name   string
	titles []string
	same   [][2]string // stored title, report
}{
	{"mobile app", []string{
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
	}, [][2]string{
		{"Add login page", "Create the login screen"},
		{"Dark mode", "Support a dark theme"},
		{"Push notifications arrive twice on iOS", "iOS users get every push notification two times"},
		{"Login page crashes on Android 12", "App crashes when opening the login page on Android 12"},
		{"Upgrade React Native to 0.74", "Bump React Native to 0.74"},
		{"Profile photo upload fails on slow networks", "Uploading a profile photo fails on a slow connection"},
		{"Onboarding: skip button does nothing", "Skip button in onboarding does nothing when tapped"},
		{"Localize the app into German", "Translate the app into German"},
	}},
	{"data pipeline", []string{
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
	}, [][2]string{
		{"Orders ingestion is slow", "Ingesting orders takes too long"},
		{"Deduplicate customer records", "Remove duplicate customer records"},
		{"Backfill orders for 2023", "Backfill the 2023 orders"},
		{"Alert on failed DAG runs", "Send an alert when a DAG run fails"},
		{"Upgrade Spark to 3.5", "Bump Spark to 3.5"},
		{"Data quality checks fail on null emails", "Null emails make the data quality checks fail"},
		{"Migrate the warehouse to BigQuery", "Move the warehouse to BigQuery"},
		{"Reduce the cost of the nightly job", "Make the nightly job cheaper"},
	}},
	{"infrastructure", []string{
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
	}, [][2]string{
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

// TestAttack2Backlogs files each backlog into an empty store, in the order written and
// in the shuffled orders of replaySeeds, and fails on every stop: each one is a wrong
// stop. It also prints how many plain restatements are stopped by their stored title
// in the full backlog; that number is information and does not fail the test.
func TestAttack2Backlogs(t *testing.T) {
	inOrder, filed, hits, asked := 0, 0, 0, 0
	for _, b := range attackBacklogs {
		var tasks []testTask
		for _, s := range b.titles {
			tasks = append(tasks, testTask{Title: s})
		}
		for _, seed := range replaySeeds {
			stops := replay(t, Default(), tasks, seed)
			if seed == 0 {
				inOrder += len(stops)
				filed += len(tasks)
			}
			for _, s := range stops {
				t.Errorf("%s, order %d: %s", b.name, seed, s)
			}
		}
		db := newStore(t)
		ids := map[string]int64{}
		for _, x := range tasks {
			ids[x.Title] = addTask(t, db, x)
		}
		for _, p := range b.same {
			ms, err := Default().Duplicates(context.Background(), db, Draft{Title: p[1]}, testNow.AddDate(0, 0, -30))
			if err != nil {
				t.Fatal(err)
			}
			asked++
			if find(ms, ids[p[0]]).Strong {
				hits++
			}
		}
	}
	t.Logf("wrong stops in written order: %d / %d; restatements stopped: %d / %d", inOrder, filed, hits, asked)
}

// A title that is a three-word name of a feature, stored alone, stops every later
// report about that feature: a bug in it, a follow-up to it. "Search results page" and
// "Search results page is slow" are two pieces of work; so are the report and its
// export. The engineer's name rule covers a three-word name only when both titles add
// something, so a bare name on either side is left to the weights, which a store of any
// size makes strong. Blocker: short feature titles and follow-ups are what backlogs are
// made of.
func TestAttack2BareThreeWordNameStopsItsFollowUps(t *testing.T) {
	notStopped(t, [][2]string{
		{"Daily revenue report", "Daily revenue report is missing refunds"},
		{"Daily revenue report", "Email the daily revenue report to finance"},
		{"Export the daily revenue report to Google Sheets", "Daily revenue report"},
		{"Nightly backup job", "Nightly backup job fails on Sundays"},
		{"Search results page", "Search results page is slow"},
		{"Weekly revenue report", "Weekly revenue report shows the wrong week"},
		{"Order history screen", "Order history screen is empty after logout"},
	})
}

// The same name with its words in another order is not seen as a name, so a feature
// title stops a bug report or a follow-up that mentions the feature in its own word
// order. Major.
func TestAttack2ReorderedNameStopsItsFollowUps(t *testing.T) {
	notStopped(t, [][2]string{
		{"Profile photo upload", "Uploading a profile photo fails on slow networks"},
		{"User avatar upload", "Resize user avatars after upload"},
	})
}

// Undoing a piece of work, or doing its counterpart, is other work. "Stop" before the
// stored sentence and "restore" against "back up" leave every content word shared.
// Major.
func TestAttack2OppositesAreStopped(t *testing.T) {
	notStopped(t, [][2]string{
		{"Cache user sessions in Redis", "Stop caching user sessions in Redis"},
		{"Back up the database nightly", "Restore the database from the nightly backup"},
	})
}

// Reports that say the same thing in plainly other words and are not stopped. A missed
// duplicate costs less than a wrong stop; these are listed because the two titles of
// each pair name the same work with a common synonym. Minor.
func TestAttack2PlainRestatementsAreMissed(t *testing.T) {
	stoppedBy(t, [][2]string{
		{"Localize the app into German", "Translate the app into German"},
		{"Move secrets to Vault", "Store our secrets in Vault"},
	})
}
