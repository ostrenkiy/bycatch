package loop

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Where an item was noticed is said in two lengths: a line for its home and for whoever looks at
// it (Noticed), and a few words for a list (From).

const (
	shownFiles = 3  // files that the line names; the rest is a number
	fromChars  = 60 // characters of the few words
	shortTip   = 7  // characters of a commit, as git and the trackers shorten one
)

// Noticed is where an item was noticed, in one line for its home, such as
//
//	Noticed 2026-12-25 on branch `fix/login` (1a2b3c4), in `internal/login/form.go:42`
//
// It is empty where nothing is known but the day of the note itself. The lines from around the item are never in it:
// a home can have other readers than the inbox.
func (l *Loop) Noticed(it buffer.Item) string {
	where := Where(it.Origin, func(s string) string { return "`" + strings.ReplaceAll(s, "`", "'") + "`" })
	if where == "" && it.Origin.At.IsZero() {
		return ""
	}
	return strings.TrimSpace("Noticed " + l.noticedDay(it).Format(time.DateOnly) + " " + where)
}

// noticedDay is the day of noticedAt. A day that somebody named is kept as its noon in UTC and is the
// same day for every reader; the time of the note is a moment, and has the caller's day.
func (l *Loop) noticedDay(it buffer.Item) time.Time {
	if !it.Origin.At.IsZero() {
		return it.Origin.At.UTC()
	}
	return l.there(it.NotedAt)
}

func noticedAt(it buffer.Item) time.Time {
	if !it.Origin.At.IsZero() {
		return it.Origin.At
	}
	return it.NotedAt
}

// Where is the work and the files of an origin in words, with every name as quote writes it.
func Where(o buffer.Origin, quote func(string) string) string {
	var parts []string
	tip := o.Commit
	if len(tip) > shortTip {
		tip = tip[:shortTip]
	}
	switch {
	case o.Branch != "" && tip != "":
		parts = append(parts, "on branch "+quote(flat(o.Branch))+" ("+flat(tip)+")")
	case o.Branch != "":
		parts = append(parts, "on branch "+quote(flat(o.Branch)))
	case tip != "":
		parts = append(parts, "at commit "+flat(tip))
	}
	if files := o.Files.List(); len(files) > 0 {
		var names []string
		for i, f := range files {
			if i == shownFiles {
				names = append(names, strconv.Itoa(len(files)-i)+" more")
				break
			}
			names = append(names, quote(flat(f)))
		}
		parts = append(parts, "in "+list(names))
	}
	return strings.Join(parts, ", ")
}

// From is where an item comes from in a few words for a list: "fix/login, 24 Dec". It is empty
// where the work is not known.
func (l *Loop) From(it buffer.Item) string {
	if it.Origin.Branch == "" {
		return ""
	}
	at := l.noticedDay(it)
	day := at.Format("2 Jan")
	if at.Year() != l.there(l.Now).Year() {
		day = at.Format("2 Jan 2006")
	}
	work, most := []rune(flat(it.Origin.Branch)), fromChars-utf8.RuneCountInString(day)-2
	if len(work) > most {
		work = append(work[:most-1], '…')
	}
	return string(work) + ", " + day
}

// readable refuses to send, place or answer an item whose text is locked: this version cannot read
// it, and what it would write into a home says nothing.
func readable(it buffer.Item) error {
	if !it.Locked() || !it.Open() {
		return nil
	}
	return api.Errorf(api.CodeRefused, "%s is locked, and this version of %s cannot open it", it.Ref, brand.Title).
		Hint("it is still in the inbox, and nothing about it was changed").
		Hint("sort it on a computer where %s is newer and has the lock", brand.Title)
}
