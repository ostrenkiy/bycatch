package loop

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// A decision counts from the day it was made, and is often sorted later. Agents of every model
// left the day of the sort in its file although the note named another one (issue 258). So a
// decision whose own words name an earlier day is not sent until somebody says which day it is.
// Bycatch does not choose: the day in the words can also be that of an outage or a meeting.

const monthWords = `(Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|June?|July?|Aug(?:ust)?|Sept?(?:ember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)\b\.?`

var (
	// A day inside a path or the name of a file is part of a name. The groups around the day are
	// what tells.
	isoDay = regexp.MustCompile(`(^|[^\w/.-])(\d{4})-(\d{2})-(\d{2})($|[^\w/-]|T\d)`)

	dotDay   = regexp.MustCompile(`(^|[^\w/.-])(\d{1,2})\.(\d{1,2})\.(\d{4})\b`)
	dayMonth = regexp.MustCompile(`\b(\d{1,2})(?:st|nd|rd|th)?(?: of)? ` + monthWords + `(?:,? (\d{4})\b)?`)
	monthDay = regexp.MustCompile(`\b` + monthWords + ` (?:the )?(\d{1,2})(?:st|nd|rd|th)?\b(?:,? (\d{4})\b)?`)
)

// daysNamed returns the days before today that a text names, in the order of the text. A day
// without a year is the last one of that name. Months are read in English, and days in numbers as
// 2026-12-22 and 22.12.2026; 3/4/2026 is a different day in different countries, and is left alone.
func daysNamed(text string, today time.Time) []time.Time {
	type found struct {
		at  int
		day time.Time
	}
	var all []found
	add := func(at int, year, month, day string) {
		y, _ := strconv.Atoi(year)
		m, _ := strconv.Atoi(month)
		if m == 0 && len(month) >= 3 {
			m = strings.Index("janfebmaraprmayjunjulaugsepoctnovdec", strings.ToLower(month[:3]))/3 + 1
		}
		d, _ := strconv.Atoi(day)
		noYear := y == 0
		if noYear {
			y = today.Year()
		}
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if noYear && t.After(today) {
			t = time.Date(y-1, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		}
		if t.Day() != d || int(t.Month()) != m || !t.Before(today) {
			return // no such day, today, or a day to come, on which nothing was decided yet
		}
		all = append(all, found{at, t})
	}
	group := func(m []int, i int) string {
		if m[2*i] < 0 {
			return ""
		}
		return text[m[2*i]:m[2*i+1]]
	}
	for _, m := range isoDay.FindAllStringSubmatchIndex(text, -1) {
		add(m[4], group(m, 2), group(m, 3), group(m, 4))
	}
	for _, m := range dotDay.FindAllStringSubmatchIndex(text, -1) {
		add(m[4], group(m, 4), group(m, 3), group(m, 2))
	}
	for _, m := range dayMonth.FindAllStringSubmatchIndex(text, -1) {
		add(m[0], group(m, 3), group(m, 2), group(m, 1))
	}
	for _, m := range monthDay.FindAllStringSubmatchIndex(text, -1) {
		add(m[0], group(m, 3), group(m, 1), group(m, 2))
	}
	slices.SortStableFunc(all, func(a, b found) int { return a.at - b.at })
	var out []time.Time
	for _, f := range all {
		if !slices.ContainsFunc(out, f.day.Equal) {
			out = append(out, f.day)
		}
	}
	return out
}

// otherDays returns the days that a decision names and that are not the day it would get. It is
// empty for every other kind, and where the caller said the day.
func (l *Loop) otherDays(it buffer.Item, k rules.Kind, a SendArgs) []string {
	if k.Name != "decision" || a.Dated {
		return nil
	}
	var out []string
	for _, day := range daysNamed(it.Title+"\n"+WithoutAdvice(it.Why)+"\n"+it.Answer, l.dayOf(a.Date)) {
		if len(out) == 3 {
			break
		}
		out = append(out, day.Format(time.DateOnly))
	}
	return out
}

// dayOf is the calendar day of a sort: the one the caller says, or today.
func (l *Loop) dayOf(date time.Time) time.Time {
	if date.IsZero() {
		return l.Today()
	}
	return midnight(date.UTC())
}

// Today is the calendar day where the caller is, as midnight UTC, which a home prints as the day alone.
func (l *Loop) Today() time.Time { return midnight(l.there(l.Now)) }

// Day is the day of a moment as the caller's own calendar has it. Moments are kept in UTC, and a day
// without a time beside it says nothing of the kind to whoever reads it.
func (l *Loop) Day(at time.Time) string { return l.there(at).Format(time.DateOnly) }

func (l *Loop) there(at time.Time) time.Time {
	if l.Zone == nil {
		return at.UTC()
	}
	return at.In(l.Zone)
}

func midnight(at time.Time) time.Time {
	y, m, d := at.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// whichDay is the question of a send that would give a decision the wrong day.
func (l *Loop) whichDay(it buffer.Item, days []string, a SendArgs) *api.Error {
	today := l.dayOf(a.Date).Format(time.DateOnly)
	e := api.Errorf(api.CodeUsage, "%s names %s, and would be kept as decided today, %s", it.Ref, list(days), today)
	return e.Hint("send it again with the day it was decided: %s", brand.Cmd("sort", it.Ref, "--send", "--date", `"`+days[0]+`"`)).
		Hint("if it was decided today: --date \"%s\"", today)
}
