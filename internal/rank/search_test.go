package rank

import (
	"fmt"
	"strings"
	"testing"
)

// The search reads the thirty best matches, and the best is the task that mentions the
// most telling of the report's terms, however long its row is: among ninety short tasks
// that each mention some of the report's words, the one task that mentions them all
// stays in reach when it has a why, and when reports have been folded into it.
func TestLongRowsAreNotPushedDownTheSearch(t *testing.T) {
	aliases := []string{
		"The nightly ingest loses whatever it cannot read",
		"Ingest job: records vanish between the upload and the warehouse",
		"Customers report that yesterday's uploads are incomplete",
		"Data loss in the nightly ingest",
	}
	why := strings.Repeat("The nightly run is the only consumer of this path and nobody watches its output. ", 5)
	for _, c := range []struct {
		name string
		task testTask
	}{
		{"as it was filed", testTask{}},
		{"with a why of five sentences", testTask{Why: why}},
		{"with one report folded into it", testTask{Aliases: aliases[:1]}},
		{"with four reports folded into it and a why", testTask{Aliases: aliases, Why: why}},
	} {
		db := newStore(t)
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 45; i++ {
			addTask(t, tx, testTask{Title: fmt.Sprintf("Importer skips rows, case %d", i)})
			addTask(t, tx, testTask{Title: fmt.Sprintf("Zebra tenant backfill %d", i)})
		}
		for i := 0; i < 150; i++ {
			addTask(t, tx, testTask{Title: fmt.Sprintf("Unrelated chore number %d", i)})
		}
		c.task.Title = "Zebra tenant: importer skips rows"
		id := addTask(t, tx, c.task)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		ms := duplicates(t, db, Draft{Title: "Importer skips rows for the zebra tenant"})
		if len(ms) == 0 || ms[0].TaskID != id || !ms[0].Strong {
			t.Errorf("the task %s: want it first and strong, got %+v", c.name, ms[:min(1, len(ms))])
		}
	}
}
