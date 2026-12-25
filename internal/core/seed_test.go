package core

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// seedSpec describes a synthetic backlog written straight into the tables, for the
// timing tests: going through the operations would take minutes for 10,000 tasks.
type seedSpec struct {
	Tasks    int
	LiveFrac float64 // share of tasks that are open or active
	Seed     uint64
	Now      int64
}

var seedWords = strings.Fields(`login logout session token cache parser export import csv json
flaky test retry timeout queue worker scheduler index search ranking upload download
image thumbnail email invite billing invoice refund webhook signature rate limit
pagination filter sort schema migration backup restore metric trace log alert
dashboard chart tooltip footer header sidebar modal form validation locale timezone
currency rounding overflow deadlock race leak crash panic nil pointer bounds
config flag environment secret rotation certificate proxy redirect cookie header
permission role audit history diff merge rebase branch release changelog version`)

var seedAreas = []string{"auth", "billing", "export", "search", "ui", "infra", "docs", "api", "ci", "data", "mobile", "ops"}

// seedStore fills an empty store with a backlog of realistic shape: goals with children,
// blockers, criteria, tags, questions, notes, lessons, events and full-text rows.
// Every waits-on edge points from a lower id to a higher one (a parent is older than
// its children, a blocker is newer than what it blocks), so the graph has no loop.
// A closed goal has only closed children, as the operations guarantee.
func seedStore(tb testing.TB, st *store.Store, spec seedSpec) {
	tb.Helper()
	ctx := context.Background()
	r := rand.New(rand.NewPCG(spec.Seed, 0x9e3779b97f4a7c15))
	n := spec.Tasks
	now := spec.Now

	type task struct {
		parent   int
		live     bool
		canceled bool
		active   bool
		priority int
		created  int64
		closed   int64
		title    string
	}
	tasks := make([]task, n+1) // 1-based, like ids

	pick := func(k int) string {
		ws := make([]string, k)
		for i := range ws {
			ws[i] = seedWords[r.IntN(len(seedWords))]
		}
		return strings.Join(ws, " ")
	}
	priority := func() int {
		switch x := r.IntN(100); {
		case x < 3:
			return 0
		case x < 15:
			return 1
		case x < 85:
			return 2
		default:
			return 3
		}
	}

	// Goals first (4% of tasks), each followed later by its children.
	goals := max(n/25, 1)
	for id := 1; id <= n; id++ {
		t := &tasks[id]
		t.priority = priority()
		t.created = now - int64(90*86400) + int64(id)*int64(90*86400)/int64(n+1)
		t.title = strings.ToUpper(pick(1)[:1]) + pick(1)[1:] + " " + pick(3)
		t.live = r.Float64() < spec.LiveFrac
		if id > goals && r.IntN(100) < 30 {
			t.parent = 1 + r.IntN(goals)
		} else if id <= goals && id > 1 && r.IntN(100) < 10 {
			t.parent = 1 + r.IntN(id-1) // a goal under an older goal
		}
	}
	// A goal with a live descendant is live: walk from the newest task up.
	for id := n; id >= 1; id-- {
		if p := tasks[id].parent; p != 0 && tasks[id].live {
			tasks[p].live = true
		}
	}
	for id := 1; id <= n; id++ {
		t := &tasks[id]
		if t.live {
			t.active = r.IntN(100) < 3
			continue
		}
		t.canceled = r.IntN(100) < 10
		t.closed = t.created + int64(r.IntN(30*86400))
		if t.closed > now {
			t.closed = now
		}
	}
	// An active task is a leaf that nothing holds back; keep the claim only where the
	// derived state would allow one.
	hasLiveChild := make([]bool, n+1)
	for id := 1; id <= n; id++ {
		if p := tasks[id].parent; p != 0 && tasks[id].live {
			hasLiveChild[p] = true
		}
	}

	err := st.Write(ctx, func(tx store.Tx) error {
		prep := func(q string) func(args ...any) {
			// Prepared once: a hundred thousand inserts would otherwise each be parsed.
			stmt, err := tx.(*sql.Tx).PrepareContext(ctx, q)
			if err != nil {
				tb.Fatalf("prepare %s: %v", q, err)
			}
			return func(args ...any) {
				if _, err := stmt.ExecContext(ctx, args...); err != nil {
					tb.Fatalf("%s %v: %v", q, args, err)
				}
			}
		}
		insTask := prep(`INSERT INTO task(id, title, why, status, priority, parent_id, origin_kind, origin_actor,
			origin_for, origin_session, claim_session, claim_actor, claimed_at, claim_ttl, claim_expires,
			outcome, evidence, closed_by, created_at, updated_at, closed_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		insCrit := prep(`INSERT INTO criterion(task_id, pos, text) VALUES(?,?,?)`)
		insTag := prep(`INSERT OR IGNORE INTO tag(task_id, kind, value) VALUES(?,?,?)`)
		insLink := prep(`INSERT OR IGNORE INTO link(src, dst, kind) VALUES(?,?,?)`)
		insNote := prep(`INSERT INTO note(task_id, kind, body, lesson_kind, auto, actor, actor_kind, session, created_at)
			VALUES(?,?,?,?,?,?,?,?,?)`)
		insNoteTag := prep(`INSERT OR IGNORE INTO note_tag(note_id, kind, value) VALUES(?,?,?)`)
		insQuestion := prep(`INSERT INTO question(task_id, kind, text, status, answer, source, asked_actor, asked_kind,
			asked_session, asked_at, answered_actor, answered_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
		insEvent := prep(`INSERT INTO event(at, actor, actor_kind, session, op, task_id, summary, data) VALUES(?,?,?,?,?,?,?,?)`)
		insSearch := prep(`INSERT INTO task_search(rowid, title, why, tags) VALUES(?,?,?,?)`)
		insLessonSearch := prep(`INSERT INTO lesson_search(rowid, body, tags) VALUES(?,?,?)`)
		insSuspect := prep(`INSERT OR IGNORE INTO suspect(task_id, other_id, score, at) VALUES(?,?,?,?)`)

		session := func() string { return fmt.Sprintf("s%04x", r.IntN(400)) }
		noteID := 0
		for id := 1; id <= n; id++ {
			t := &tasks[id]
			var parent, originFor, claimSession, claimActor, claimedAt, claimTTL, claimExpires any
			var outcome, evidence, closedBy, closedAt any
			if t.parent != 0 {
				parent = t.parent
			}
			originKind := "agent"
			if r.IntN(100) < 12 {
				originKind = "person"
			} else if r.IntN(100) < 4 {
				originFor = "maria"
			}
			status := "open"
			switch {
			case !t.live && t.canceled:
				status = "canceled"
				closedBy, closedAt = session(), t.closed
			case !t.live:
				status = "done"
				outcome, evidence = "Works: "+pick(4), "see "+pick(2)
				closedBy, closedAt = session(), t.closed
			case t.active && !hasLiveChild[id]:
				status = "active"
				claimSession, claimActor = session(), "claude-code"
				claimedAt, claimTTL, claimExpires = now-600, 8*3600, now-600+8*3600
			}
			why := ""
			if r.IntN(100) < 70 {
				why = "Because " + pick(12) + "."
			}
			insTask(id, t.title, why, status, t.priority, parent, originKind, "claude-code", originFor, session(),
				claimSession, claimActor, claimedAt, claimTTL, claimExpires, outcome, evidence, closedBy,
				t.created, t.created, closedAt)

			var keywords, labels, paths []string
			if r.IntN(100) < 92 {
				for pos := 1; pos <= 1+r.IntN(3); pos++ {
					insCrit(id, pos, "passes when "+pick(5))
				}
			}
			if r.IntN(100) < 60 {
				labels = append(labels, seedAreas[r.IntN(len(seedAreas))])
			}
			if r.IntN(100) < 40 {
				paths = append(paths, "internal/"+seedAreas[r.IntN(len(seedAreas))]+"/"+pick(1)+".go")
			}
			if r.IntN(100) < 30 {
				keywords = append(keywords, pick(1), pick(1))
			}
			for _, v := range labels {
				insTag(id, "label", v)
			}
			for _, v := range paths {
				insTag(id, "path", v)
			}
			for _, v := range keywords {
				insTag(id, "keyword", v)
			}
			insSearch(id, t.title, why, store.SearchTags(keywords, nil, labels, paths))

			// A blocker is a newer task; link from it back to an older one.
			if id > 1 && r.IntN(100) < 12 {
				insLink(id, 1+r.IntN(id-1), "blocks")
			}
			if id > 1 && r.IntN(100) < 5 {
				insLink(1+r.IntN(id-1), id, "related")
			}
			if id > 1 && r.IntN(1000) < 8 {
				insSuspect(id, 1+r.IntN(id-1), 0.8, t.created)
			}

			for k := r.IntN(4); k > 0; k-- {
				kind := []string{"progress", "progress", "handoff", "decision", "problem"}[r.IntN(5)]
				insNote(id, kind, strings.ToUpper(kind[:1])+kind[1:]+": "+pick(14), nil, 0, "claude-code", "agent", session(), t.created+60)
				noteID++
			}

			insEvent(t.created, "claude-code", "agent", session(), "add", id, "filed", "{}")
			if !t.live || status == "active" || r.IntN(100) < 20 {
				s := session()
				insEvent(t.created+120, "claude-code", "agent", s, "claim", id, "claimed by "+s, `{"ttl":28800}`)
				switch status {
				case "done":
					insEvent(t.closed, "claude-code", "agent", s, "done", id, "closed by "+s, "{}")
				case "canceled":
					insEvent(t.closed, "claude-code", "agent", s, "cancel", id, "canceled by "+s, `{"reason":"not needed"}`)
				case "open":
					insEvent(t.created+900, "claude-code", "agent", s, "release", id, "released by "+s+" with a handoff",
						fmt.Sprintf(`{"reason":"handoff","holder":%q}`, s))
				}
			}

			if t.live && status == "open" {
				switch x := r.IntN(1000); {
				case x < 15:
					insQuestion(id, "question", "Should we "+pick(6)+"?", "open", nil, "asked", "claude-code", "agent", session(), t.created+300, nil, nil)
				case x < 18:
					insQuestion(id, "problem", fmt.Sprintf("T-%d bounced 3 times.", id), "open", nil, "retry_cap", "system", "agent", "", t.created+300, nil, nil)
				}
			}
			if r.IntN(100) < 3 {
				insQuestion(id, "question", "Keep "+pick(3)+"?", "answered", "Yes, "+pick(4), "asked", "claude-code", "agent", session(), t.created+300, "maria", t.created+900)
			}
		}

		// Lessons: some attached to tasks, some standing alone.
		for i := 0; i < max(n/100, 3); i++ {
			var taskID any
			if r.IntN(2) == 0 {
				taskID = 1 + r.IntN(n)
			}
			kind := []string{"decision", "gotcha", "howto"}[r.IntN(3)]
			body := "Remember: " + pick(12)
			insNote(taskID, "lesson", body, kind, 0, "claude-code", "agent", session(), now-int64(r.IntN(80*86400)))
			noteID++
			kw := pick(1)
			insNoteTag(noteID, "keyword", kw)
			insLessonSearch(noteID, body, kw)
		}
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
}
