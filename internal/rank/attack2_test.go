package rank

import "testing"

// The tests in this file are the defects a second independent reader found in the
// duplicate check. They fail on purpose: each states what the check should do and does
// not. A wrong stop is the costly error, because `add` then files nothing and asks about
// work that is not the same. No pair here is taken from the eval fixtures.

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
