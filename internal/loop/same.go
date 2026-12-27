package loop

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/rank"
)

// A session does not know what others noted before it, so the same matter comes into the inbox again
// in other words. Joining by words was tried and joined what does not belong together. So whoever
// notes something is shown the older notes about the same file, and says whether one is the same.
// docs/decisions/2026-12-25-what-comes-first-reads-all-and-doubles-are-joined.md

// same begins what is kept of a note that was joined with an older one, before the id of that one.
const same = "the same as "

// beforeMost is how many older notes are shown.
const beforeMost = 8

// fitFiles is how many files a note names at most to be about each of them. One that names more is a
// larger matter, and nearly every change touches some part of it.
const fitFiles = 2

// passing are files that a change touches whatever it is about, by the start of their name.
var passing = []string{"changelog", "changes.", "history.", "news.", "readme", "agents.md", "claude.md",
	"go.mod", "go.sum", "package.json", "package-lock", "pnpm-lock", "yarn.lock", "cargo.toml", "cargo.lock", "pyproject.toml",
	"poetry.lock", "uv.lock", "requirements", "gemfile", "composer.", "index.", "__init__.py", ".gitignore"}

func passes(file string) bool {
	name := strings.ToLower(path.Base(file))
	return slices.ContainsFunc(passing, func(p string) bool { return strings.HasPrefix(name, p) })
}

// Before returns the notes that may be about the same matter as it, the likeliest first: they are
// about the same file. Where the file says little, because every change touches it or the note names
// many, the titles need words in common too.
func Before(items []buffer.Item, it buffer.Item) []buffer.Item {
	mine := it.Origin.Files.List()
	words := rank.Words(it.Title)
	type scored struct {
		item  buffer.Item
		words float64
	}
	var found []scored
	for _, old := range items {
		if old.ID == it.ID || old.Locked() || old.Title == "" {
			continue
		}
		s := scored{old, shared(words, rank.Words(old.Title))}
		files := old.Origin.Files.List()
		narrow := len(mine) <= fitFiles && len(files) <= fitFiles
		if slices.ContainsFunc(files, func(f string) bool {
			f = unlined(f)
			return (s.words > 0 || narrow && !passes(f)) && slices.ContainsFunc(mine, func(m string) bool { return unlined(m) == f })
		}) {
			found = append(found, s)
		}
	}
	slices.SortStableFunc(found, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.words, a.words), cmp.Compare(b.item.ID, a.item.ID))
	})
	out := []buffer.Item{}
	shown := map[string]bool{} // a full inbox has the same title more than once
	for _, f := range found {
		if len(out) < beforeMost && !shown[f.item.Title] {
			shown[f.item.Title] = true
			out = append(out, f.item)
		}
	}
	return out
}

// Same joins an item with an older one that is about the same matter. The older one gets all that
// this one says and counts as noted now, so that it is in view again. Only then does this one leave
// the inbox, and it can be brought back like one that was dropped.
func (l *Loop) Same(ctx context.Context, id, older int64) (Result, error) {
	if id == older {
		return Result{}, api.Errorf(api.CodeUsage, "%s is the same item twice", buffer.Ref(id)).
			Hint("%s", brand.Cmd("sort", "NEW", "--same", "OLDER"))
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	was, err := l.get(ctx, older)
	if err != nil {
		return Result{}, err
	}
	pointer := same + was.Ref
	if !it.Open() {
		if it.Pointer != pointer {
			return gone(it, "")
		}
		return gone(it, buffer.Dropped)
	}
	if err := l.guard(it, guardLeaves); err != nil {
		return Result{}, err
	}
	if !was.Open() {
		return Result{}, api.Errorf(api.CodeConflict, "%s left the buffer before: %s", was.Ref, left(was)).
			Hint("if that settles %s too, take it out: %s; otherwise sort it by itself", it.Ref, brand.Cmd("sort", "--drop", it.Ref))
	}
	for _, e := range []buffer.Item{it, was} {
		if why := stands(e); why != "" {
			return Result{}, api.Errorf(api.CodeRefused, "%s stays as it is, because %s", e.Ref, why).
				Hint("sort %s by itself, and name %s in its reason or to the person", it.Ref, was.Ref)
		}
	}
	text := again(it, l.Now)
	if !strings.Contains(was.Why, text) { // a repeat, after the second step went wrong
		if utf8.RuneCountInString(was.Why)+1+utf8.RuneCountInString(text) > MaxWhy {
			return Result{}, api.Errorf(api.CodeRefused, "%s has no room for what %s says: a reason has %d characters at most", was.Ref, it.Ref, MaxWhy).
				Hint("keep both, and sort %s by itself", it.Ref)
		}
		if was, err = l.Buffer.Update(ctx, older, buffer.Change{Again: text, AgainAt: l.Now, Holder: l.ownHold()}); err != nil {
			return Result{}, changedSince(err)
		}
	}
	res, err := l.close(ctx, id, buffer.Dropped, pointer)
	if err != nil {
		return Result{}, err
	}
	res.Joined = &was
	return res, nil
}

// stands says why an item cannot be joined with another one, or nothing. A person's word is on the
// item as it was when they gave it.
func stands(it buffer.Item) string {
	switch {
	case it.Locked():
		return "its text is locked"
	case it.Approved != "":
		return it.Approved + " said yes to it as it is"
	case it.Answer != "":
		return "a person has answered it"
	case it.Night.Note != "":
		return "it has a draft"
	}
	return ""
}

// again is all that an item says, as it goes under the reason of the older one.
func again(it buffer.Item, now time.Time) string {
	text := "Noted again on " + now.UTC().Format(time.DateOnly) + ": " + it.Title + "\n" + it.Why
	if it.DoneWhen != "" {
		text += "\nDone when: " + it.DoneWhen
	}
	return text
}

// unlined is a file of an item without its line.
func unlined(file string) string {
	if i := strings.LastIndexByte(file, ':'); i > 0 && strings.Trim(file[i+1:], "0123456789") == "" {
		return file[:i]
	}
	return file
}
