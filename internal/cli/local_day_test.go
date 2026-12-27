package cli

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/home/markdown"
)

// A day without a time beside it is the day where the session runs, whatever UTC says. That held for
// an item an agent sent, and not for one that a person said yes to (issue 404).
func TestADayIsTheOneOnThePersonsCalendar(t *testing.T) {
	late := time.Date(2026, 12, 27, 21, 0, 0, 0, time.UTC)
	for _, z := range []struct {
		name, day string
		hours     int
		now       time.Time
	}{
		{"east", "2026-12-28", 4, late},
		{"far east", "2026-12-28", 14, late},
		{"west", "2026-12-26", -8, late.Add(-20 * time.Hour)}, // 17:00 on the 26th, 01:00 on the 27th in UTC
	} {
		t.Run(z.name, func(t *testing.T) {
			x := sortCLI(t)
			x.Now, x.Zone = z.now, time.FixedZone(z.name, z.hours*3600)
			sortOK(t, x, "add", "Send the invoice twice a month", "--why", "customers asked for it", "--kind", "decision")
			sortOK(t, x, "sort", "B-1", "--ask", "--owner", "ana")
			sortOK(t, x, "sort", "B-1", "--yes", "--by", "ana")
			sent := x.home(markdown.Adapter.Key).Sent()
			if len(sent) != 1 || sent[0].Day() != z.day {
				t.Errorf("after a yes the item is dated %+v, want %s", sent, z.day)
			}
			contains(t, "sort --show", sortOK(t, x, "sort", "--show", "B-1"), " on "+z.day)

			// A day that somebody names is that day everywhere.
			sortOK(t, x, "add", "The importer stays until March", "--why", "two customers use it", "--noticed", "2026-12-03")
			contains(t, "a named day", sortOK(t, x, "sort", "--show", "B-2"), "2026-12-03")
		})
	}
}
