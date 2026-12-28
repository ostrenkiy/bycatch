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
	"github.com/ostrenkiy/bycatch/internal/rank"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Before a session ends it checks a few old tasks against the project, and closes what is done. Told to
// look for such tasks itself, an agent did not look: so the program names them
// (docs/decisions/2026-12-28-old-tasks-near-the-work-are-checked.md).
//
// Nearest to the work come first. A task often describes a complaint in words that no code has, so
// words alone never find it. What was named rests, and others fill the places: so in time each task of
// the list gets its turn, and then there is quiet.
const (
	oldTasksMost = 3
	oldTasksRest = askedKeep
	oldTasksNew  = 14 // days in which a task with a date is too new to be finished by the way

	oldTasksRecord = "the old tasks" // stands among the closed sessions, as in asleep.go: a session id has no space in it
)

// OldTask is one to check. Where is its file, with the line in a file that holds several.
type OldTask struct{ Title, Where, Text string }

// OldTasks returns the tasks in files that the session of this loop is to check, those nearest to the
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

	var found []OldTask
	var texts []rank.Text
	read := l.reader(ctx)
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
			if had[key] || !e.created.IsZero() && l.daysAgo(e.created) < oldTasksNew {
				continue
			}
			had[key] = true // two kinds can share a place
			found = append(found, OldTask{Title: e.Title, Where: string(e.Pointer), Text: e.text})
			texts = append(texts, rank.Text{Title: e.Title, Body: e.text})
		}
	}
	if len(found) == 0 {
		return nil
	}

	order := rank.NewClosest(texts).To(rank.Text{Title: near}, -1, oldTasksMost)
	// Which ones fill up differs from session to session, so that it goes round even where nothing
	// keeps the record.
	var others []int
	for i := range found {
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
		out = append(out, found[i])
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
