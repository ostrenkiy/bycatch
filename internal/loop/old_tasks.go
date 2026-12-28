package loop

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Before a session ends it checks a few old tasks against the project, and closes what is done. Told to
// look for such tasks itself, an agent did not look: so the program names them
// (docs/decisions/2026-12-28-old-tasks-near-the-work-are-checked.md).
//
// The nearest to the work comes first, because the session reads that code anyway. The others are those that
// look finished, doubled or ruled out (suspects). A task often describes a complaint in words that no code
// has, so words alone never find it. What was named rests, and others fill the places: so in time each task
// of the list gets its turn, and then there is quiet.
const (
	oldTasksMost = 3
	oldTasksNear = 1    // of them for the work, where one shares a word with it
	oldTasksLike = 0.25 // how much of a task another entry has to say for the session to hear of it
	oldTasksRest = askedKeep
	oldTasksNew  = 14 // days in which a task with a date is too new to be finished by the way

	oldTasksRecord = "the old tasks" // stands among the closed sessions, as in asleep.go: a session id has no space in it
)

// OldTask is one to check. Where is its file, with the line in a file that holds several. Like is the entry
// that says much the same, or nil.
type OldTask struct {
	Title, Where, Text string
	Like               *home.Entry
}

// OldTasks returns the tasks in files that the session of this loop is to check, the one nearest to the
// words first, and records them. A session gets them once. It returns none where the tasks stand in a
// tool that only the agent reaches.
//
// The record stands with the inbox, for a session in the cloud, which is a new machine each time, and
// for others who share it. An inbox that nobody has put a note into keeps none, so it stands on this
// machine too: here.
func (l *Loop) OldTasks(ctx context.Context, near string, here Asked) []OldTask {
	if l.Homes == nil {
		return nil
	}
	ends, err := l.Buffer.Ends(ctx)
	if err != nil {
		return nil
	}
	session := strings.Join(strings.Fields(l.Who.Session), "")
	had := here.since(l.Now.Add(-oldTasksRest))
	if had == nil || session != "" && had[session] {
		return nil
	}
	for _, e := range ends {
		words := strings.Fields(e.Reason)
		if e.Session != oldTasksRecord || len(words) == 0 || l.Now.Sub(e.At) >= oldTasksRest {
			continue
		}
		if session != "" && words[0] == session {
			return nil
		}
		for _, w := range words[1:] {
			had[w] = true
		}
	}

	var found []entry // the open tasks, those that rest too: they can be a twin
	var free []int    // the places of those that can be named
	read := l.reader(ctx)
	seen := map[string]bool{}
	var closed []entry
	for _, k := range l.Rules.Kinds {
		if !k.NeedsDoneWhen() || k.Home == rules.HomeAgent || k.Adapter() == nil {
			continue
		}
		entries, ok, err := read(k)
		if !ok || err != nil {
			continue
		}
		for _, e := range entries {
			key := oldTaskKey(e.Title)
			if seen[string(e.Pointer)] {
				continue // two kinds can share a place
			}
			seen[string(e.Pointer)] = true
			if !had[key] && (e.created.IsZero() || l.daysAgo(e.created) >= oldTasksNew) {
				had[key] = true
				free = append(free, len(found))
			}
			found = append(found, e)
		}
		closed = append(closed, l.closedTasks(ctx, k)...)
	}
	if len(free) == 0 {
		return nil
	}
	var decided []entry
	if k, ok := l.Rules.Kind("decision"); ok && k.Home != rules.HomeAgent && k.Adapter() != nil {
		if entries, ok, err := read(k); ok && err == nil {
			decided = entries
		}
	}

	texts := make([]rank.Text, len(free))
	for n, i := range free {
		texts[n] = rank.Text{Title: found[i].Title, Body: found[i].text}
	}
	var order []int
	for _, n := range rank.NewClosest(texts).To(rank.Text{Title: near}, -1, oldTasksNear) {
		order = append(order, free[n])
	}
	like := map[int]*home.Entry{}
	for _, i := range suspects(found, free, like, decided, closed) {
		if !slices.Contains(order, i) {
			order = append(order, i)
		}
	}
	// Which ones fill up differs from session to session, so that it goes round even where nothing
	// keeps the record.
	var others []int
	for _, i := range free {
		if !slices.Contains(order, i) {
			others = append(others, i)
		}
	}
	slices.SortFunc(others, func(a, b int) int {
		return cmp.Compare(oldTaskKey(session+found[a].Title), oldTaskKey(session+found[b].Title))
	})
	order = append(order, others...)
	var out []OldTask
	own := cmp.Or(session, "-")
	for _, i := range order[:min(len(order), oldTasksMost)] {
		out = append(out, OldTask{Title: found[i].Title, Where: string(found[i].Pointer), Text: found[i].text, Like: like[i]})
		own += " " + oldTaskKey(found[i].Title)
	}
	if !here.Add(own, 0, l.Now) {
		return nil
	}
	if _, err := l.Buffer.EndSession(ctx, buffer.End{Session: oldTasksRecord, Actor: l.Who.Actor, Reason: own, At: l.Now}); err != nil {
		return nil
	}
	return out
}

// suspects are the free ones among the open tasks in the order in which they look as if they could go. A task
// that a decision has ruled out is worded like the decision, one that was done before like a closed one, and
// one that is there twice like another open one. Words alone don't tell which of the three it is, so each task
// has the best of its places in the three rows. like gets the entry that a task looks like.
func suspects(found []entry, free []int, like map[int]*home.Entry, others ...[]entry) []int {
	all := slices.Clone(found)
	from := make([]int, len(found)) // which list an entry is of: 0 for the open tasks
	for n, list := range others {
		for _, e := range list {
			all = append(all, e)
			from = append(from, n+1)
		}
	}
	texts := make([]rank.Text, len(all))
	for i, e := range all {
		texts[i] = rank.Text{Title: e.Title, Body: e.text}
	}
	closest := rank.NewClosest(texts)
	best := map[int]int{}
	most := map[int]float64{}
	for list := range len(others) + 1 {
		share := map[int]float64{}
		var row []int
		for _, i := range free {
			twin, s := closest.Twin(i, texts[i], func(j int) bool { return from[j] == list })
			if twin < 0 {
				continue
			}
			share[i] = s
			row = append(row, i)
			if s >= oldTasksLike && s > most[i] {
				most[i], like[i] = s, &all[twin].Entry
			}
		}
		slices.SortStableFunc(row, func(a, b int) int { return cmp.Compare(share[b], share[a]) })
		for place, i := range row {
			if had, ok := best[i]; !ok || place < had {
				best[i] = place
			}
		}
	}
	var out []int
	for _, i := range free {
		if _, ok := best[i]; ok {
			out = append(out, i)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int {
		return cmp.Or(cmp.Compare(best[a], best[b]), cmp.Compare(most[b], most[a]))
	})
	return out
}

// closedNames are the folders beside open tasks in which projects keep those that are over.
var closedNames = []string{"closed", "done", "archive"}

// closedTasks reads the tasks that are over, where they stand in a folder of their own below the open ones.
func (l *Loop) closedTasks(ctx context.Context, k rules.Kind) []entry {
	if !strings.HasSuffix(k.Spot(), "/") {
		return nil
	}
	var out []entry
	for _, name := range closedNames {
		h, err := l.Homes(k.In(k.Spot() + name + "/"))
		if err != nil {
			continue
		}
		if r, ok := h.(home.Reader); ok {
			if entries, err := entriesOf(ctx, h, r); err == nil {
				out = append(out, entries...)
			}
		}
	}
	return out
}

// oldTaskKey stands for a title in the record: it is short and has no space. A line number would not do,
// because it moves.
func oldTaskKey(title string) string {
	sum := sha256.Sum256([]byte(title))
	return hex.EncodeToString(sum[:6])
}

// daysAgo counts the days since a day that a file names.
func (l *Loop) daysAgo(day time.Time) int {
	today, _ := time.Parse(time.DateOnly, l.Day(l.Now))
	return int(today.Sub(day) / (24 * time.Hour))
}
