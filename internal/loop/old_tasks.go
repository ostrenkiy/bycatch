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

	// A look counts when the agent says that it went through the list. Until then the list comes again: what a
	// command prints can be cut, and a session can end in the middle
	// (docs/decisions/2026-12-28-a-look-counts-when-it-is-done.md).
	oldTasksBusy  = 2 * time.Hour // a look that another session has begun is left to it
	oldTasksTries = 3             // sessions that got the list and never said so, before it comes less often
	oldTasksPause = 7 * 24 * time.Hour

	// They stand among the closed sessions, as in asleep.go: a session id has no space in it.
	oldTasksRecord = "the old tasks"
	oldTasksBegun  = "the old tasks begun"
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
	Keys           []string // stand for the tasks in the record of the look
	Busy           bool     // another session is looking through them now, so there are none here
}

// oldLook is a look that a session has begun or done.
type oldLook struct {
	at      time.Time
	session string
	keys    []string // none where it was only begun
}

// oldLooks are the looks of this machine and of all that share the inbox: those done, and those begun, the
// oldest first. ok is false when they cannot be read.
func (l *Loop) oldLooks(ctx context.Context, here Asked) (done, begun []oldLook, ok bool) {
	ends, err := l.Buffer.Ends(ctx)
	if err != nil {
		return nil, nil, false
	}
	for _, e := range ends {
		words := strings.Fields(e.Reason)
		switch {
		case len(words) == 0:
		case e.Session == oldTasksRecord:
			done = append(done, oldLook{e.At, words[0], words[1:]})
		case e.Session == oldTasksBegun:
			begun = append(begun, oldLook{at: e.At, session: words[0]})
		}
	}
	lines, ok := here.lines()
	for _, line := range lines {
		if line.words[0] == oldBegunWord {
			begun = append(begun, oldLook{at: line.at, session: line.words[1]})
		} else {
			done = append(done, oldLook{line.at, line.words[0], line.words[1:]})
		}
	}
	return done, begun, ok
}

// oldBegunWord stands before the session in a line of this machine about a look that was only begun.
const oldBegunWord = "begun:"

// OldTasksDone records that the session went through the tasks of these keys.
func (l *Loop) OldTasksDone(ctx context.Context, keys []string, here Asked) bool {
	here.Keep = oldTasksRest
	own := strings.Join(append([]string{l.oldSession()}, keys...), " ")
	if !here.Add(own, int64(len(keys)), l.Now) {
		return false
	}
	_, err := l.Buffer.EndSession(ctx, buffer.End{Session: oldTasksRecord, Actor: l.Who.Actor, Reason: own, At: l.Now})
	return err == nil
}

func (l *Loop) oldSession() string {
	return cmp.Or(strings.Join(strings.Fields(l.Who.Session), ""), "-")
}

// OldTasksHold reports whether an offer to clean up the list has to wait, because the look through the old tasks does
// the same: while one is due that was never done, and for a month after one. With both in one message the person
// read two questions about one list.
func (l *Loop) OldTasksHold(ctx context.Context, here Asked) bool {
	if l.Homes == nil {
		return false
	}
	here.Keep = oldTasksRest
	done, _, ok := l.oldLooks(ctx, here)
	if !ok || len(done) > 0 {
		return !ok || slices.ContainsFunc(done, func(d oldLook) bool { return l.Now.Sub(d.at) < cleanUpRest })
	}
	read := l.reader(ctx)
	for _, k := range l.Rules.Kinds {
		if !k.NeedsDoneWhen() || k.Home == rules.HomeAgent || k.Adapter() == nil {
			continue
		}
		entries, ok, err := read(k)
		if ok && err == nil && slices.ContainsFunc(entries, l.oldTask) {
			return true
		}
	}
	return false
}

// oldTask reports whether a task has no day, or is too old to be finished by the way.
func (l *Loop) oldTask(e entry) bool {
	return e.created.IsZero() || l.daysAgo(e.created) >= oldTasksNew
}

// OldTasks returns the tasks in files that the session of this loop is to check, the one nearest to the
// words first. Once a session has gone through them (OldTasksDone), they come no more, and later sessions get only
// what is new. It returns none where the tasks stand in a tool that only the agent reaches.
//
// The record stands with the inbox, for a session in the cloud, which is a new machine each time, and
// for others who share it. An inbox that nobody has put a note into keeps none, so it stands on this
// machine too: here.
func (l *Loop) OldTasks(ctx context.Context, near string, here Asked) OldCheck {
	here.Keep = oldTasksRest
	if l.Homes == nil {
		return OldCheck{}
	}
	done, begun, ok := l.oldLooks(ctx, here)
	if !ok {
		return OldCheck{}
	}
	session := l.oldSession()
	had := map[string]bool{}
	var last time.Time // when a look was done last
	// A long list takes several looks, and the first round is over with one that is not full.
	out := OldCheck{Ask: true}
	for _, d := range done {
		if session != "-" && d.session == session {
			return OldCheck{}
		}
		if d.at.After(last) {
			last = d.at
		}
		if len(d.keys) < oldTasksMost {
			out.Ask = false
		}
		if l.Now.Sub(d.at) < oldTasksRest {
			for _, k := range d.keys {
				had[k] = true
			}
		}
	}
	tries := map[string]bool{}
	var latest time.Time
	for _, b := range begun {
		if b.session == session || b.at.Before(last) || slices.ContainsFunc(done, func(d oldLook) bool { return d.session == b.session }) {
			continue
		}
		if l.Now.Sub(b.at) < oldTasksBusy {
			return OldCheck{Busy: true}
		}
		tries[b.session] = true
		if b.at.After(latest) {
			latest = b.at
		}
	}
	if len(tries) >= oldTasksTries && l.Now.Sub(latest) < oldTasksPause {
		return OldCheck{}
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
			if !had[key] && l.oldTask(e) {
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
	for _, i := range order {
		out.Tasks = append(out.Tasks, OldTask{Title: found[i].Title, Where: string(found[i].Pointer), Text: found[i].text, Like: like[i]})
		out.Keys = append(out.Keys, oldTaskKey(found[i].Title))
	}
	if !here.Add(oldBegunWord+" "+session, 0, l.Now) {
		return OldCheck{}
	}
	if _, err := l.Buffer.EndSession(ctx, buffer.End{Session: oldTasksBegun, Actor: l.Who.Actor, Reason: session, At: l.Now}); err != nil {
		return OldCheck{}
	}
	// Of two sessions that begin at the same moment, the one whose line stands first has the look.
	if lines, ok := here.lines(); ok {
		for _, line := range lines {
			if line.words[0] != oldBegunWord || l.Now.Sub(line.at) >= oldTasksBusy {
				continue
			}
			if line.words[1] == session {
				break
			}
			if !slices.ContainsFunc(done, func(d oldLook) bool { return d.session == line.words[1] }) {
				return OldCheck{Busy: true}
			}
		}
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
