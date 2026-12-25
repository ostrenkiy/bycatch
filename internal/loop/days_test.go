package loop

import (
	"strings"
	"testing"
	"time"
)

func TestDaysNamed(t *testing.T) {
	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	for text, want := range map[string]string{
		"Decided 2026-12-22, by both.":                          "2026-12-22",
		"Decided at 2026-12-22T10:00:00Z.":                      "2026-12-22",
		"We chose it on 22 December.":                           "2026-12-22",
		"We chose it on the 22nd of December 2025":              "2025-12-22",
		"On December 22, 2025 we chose it":                      "2025-12-22",
		"Since Dec. 3 it is so":                                 "2026-12-03",
		"Am 22.12.2026 beschlossen":                             "2026-12-22",
		"From 30 December":                                      "2025-12-30", // the last one there was
		"On 2 May and Sept 4, then again on 2 May":              "2026-05-02 2026-09-04",
		"Jan 1, Feb 1, Mar 1, Apr 1, May 1, Jun 1":              "2026-01-01 2026-02-01 2026-03-01 2026-04-01 2026-05-01 2026-06-01",
		"July 1, August 1, September 1, October 1, November 1":  "2026-07-01 2026-08-01 2026-09-01 2026-10-01 2026-11-01",
		"Today, 2026-12-25, and until 2027-01-05":               "",
		"See docs/decisions/2026-12-22-one.md and v2026-12-22x": "",
		"It may 3 times fail, in 22 of 25 runs":                 "",
		"On 3/4/2026, 2026-13-40, 31 February or 31.02.2026":    "",
		"": "",
	} {
		var got []string
		for _, day := range daysNamed(text, today) {
			got = append(got, day.Format(time.DateOnly))
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q names %q, want %q", text, s, want)
		}
	}
}
