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

// The first session that changes something looks through the whole list of old tasks once, before its work, and
// closes what is over. Told to look for such tasks itself, an agent did not look: so the program names them
// (docs/decisions/2026-12-28-old-tasks-near-the-work-are-checked.md).
//
// The words of two tasks that ask for the same are often different ones, and so are those of a task and the
// decision that rules it out. So no order by words finds them. The session does, once it sees the names of the
// whole list and of the decisions together
// (docs/decisions/2026-12-28-old-tasks-are-checked-beside-the-whole-list.md).
//
// Then there is quiet. Handing out a few in each session brought nearly nothing after the first look, and each
// of those sessions paid for it. New tasks wait until there are enough of them
// (docs/decisions/2026-12-28-the-old-list-is-looked-through-once.md).
const (
	oldTasksMost  = 100  // in one look
	oldTasksFew   = 10   // new ones that are worth another look
	oldTasksNear  = 1    // of them for the work, where one shares a word with it
	oldTasksLike  = 0.25 // how much of a task another entry has to say for the session to hear of it
	oldTasksNames = 100  // of other tasks, and as many of decisions: of a longer list those closest to the ones to check
	oldTasksRest  = 180 * 24 * time.Hour
	oldTasksNew   = 14 // days in which a task with a date is too new to be finished by the way

	oldTasksRecord = "the old tasks" // stands among the closed sessions, as in asleep.go: a session id has no space in it
)

// OldTask is one to check. Where is its file, with the line in a file that holds several. Like is the entry
// that says much the same, or nil.
type OldTask struct {
	Title, Where, Text string
	Like               *home.Entry
}

// OldCheck is what a session checks: old tasks, and beside them the names of the other open ones and of the
// decisions. All says whether these are all there are.
// Ask says that the list is looked through for the first time, so the person decides what is closed.
type OldCheck struct {
	Tasks          []OldTask
	Others, Ruling []home.Entry
	All            bool
	Ask            bool
}

// OldTasks returns the tasks in files that the session of this loop is to check, the one nearest to the
// words first, and records them. A session gets them once, and later ones only what is new. It returns none
// where the tasks stand in a tool that only the agent reaches.
//
// The record stands with the inbox, for a session in the cloud, which is a new machine each time, and
// for others who share it. An inbox that nobody has put a note into keeps none, so it stands on this
// machine too: here.
func (l *Loop) OldTasks(ctx context.Context, near string, here Asked) OldCheck {
	here.Keep = oldTasksRest
	if l.Homes == nil {
		return OldCheck{}
	}
	ends, err := l.Buffer.Ends(ctx)
	if err != nil {
		return OldCheck{}
	}
	session := strings.Join(strings.Fields(l.Who.Session), "")
	had := here.since(l.Now.Add(-oldTasksRest))
	if had == nil || session != "" && had[session] {
		return OldCheck{}
	}
	looks := here.numbers() // how many tasks each look had, of whatever age
	for _, e := range ends {
		words := strings.Fields(e.Reason)
		if e.Session == oldTasksRecord && len(words) > 0 {
			looks = append(looks, int64(len(words)-1))
		}
		if e.Session != oldTasksRecord || len(words) == 0 || l.Now.Sub(e.At) >= oldTasksRest {
			continue
		}
		if session != "" && words[0] == session {
			return OldCheck{}
		}
		for _, w := range words[1:] {
			had[w] = true
		}
	}

	first := len(had) == 0 // in half a year
	var found []entry      // the open tasks, those that rest too: they can be a twin
	var free []int         // the places of those that can be named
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
	if len(free) == 0 || !first && len(free) < oldTasksFew {
		return OldCheck{}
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
	order = order[:min(len(order), oldTasksMost)]
	// A long list takes several looks, and the first round is over with one that is not full.
	out := OldCheck{Ask: !slices.ContainsFunc(looks, func(n int64) bool { return n < oldTasksMost })}
	own := cmp.Or(session, "-")
	for _, i := range order {
		out.Tasks = append(out.Tasks, OldTask{Title: found[i].Title, Where: string(found[i].Pointer), Text: found[i].text, Like: like[i]})
		own += " " + oldTaskKey(found[i].Title)
	}
	if !here.Add(own, int64(len(order)), l.Now) {
		return OldCheck{}
	}
	if _, err := l.Buffer.EndSession(ctx, buffer.End{Session: oldTasksRecord, Actor: l.Who.Actor, Reason: own, At: l.Now}); err != nil {
		return OldCheck{}
	}
	var rest []entry
	for i, e := range found {
		if !slices.Contains(order, i) {
			rest = append(rest, e)
		}
	}
	var allTasks, allRulings bool
	out.Others, allTasks = beside(out.Tasks, rest)
	out.Ruling, allRulings = beside(out.Tasks, decided)
	out.All = allTasks && allRulings
	return out
}

// beside are the entries that a session compares the tasks with, in the order of their list, and whether they
// are all of them. Of a long list it is those closest to one of the tasks.
func beside(tasks []OldTask, list []entry) (out []home.Entry, all bool) {
	keep := map[int]bool{}
	if len(list) > oldTasksNames {
		texts := make([]rank.Text, len(list))
		for i, e := range list {
			texts[i] = rank.Text{Title: e.Title, Body: e.text}
		}
		closest := rank.NewClosest(texts)
		var rows [][]int
		for _, t := range tasks {
			rows = append(rows, closest.To(rank.Text{Title: t.Title, Body: t.Text}, -1, oldTasksNames))
		}
		for place := range oldTasksNames {
			for _, row := range rows {
				if place < len(row) && len(keep) < oldTasksNames {
					keep[row[place]] = true
				}
			}
		}
	}
	for i, e := range list {
		if len(list) <= oldTasksNames || keep[i] {
			out = append(out, e.Entry)
		}
	}
	return out, len(out) == len(list)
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
