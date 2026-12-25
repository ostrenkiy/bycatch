package core

import (
	"encoding/json"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// Event ops (DESIGN section 6). Renewals are not logged.
const (
	evAdd         = "add"
	evAddDup      = "add_dup" // a report folded into an existing task
	evClaim       = "claim"
	evRelease     = "release"
	evExpire      = "expire"
	evPark        = "park"
	evSplit       = "split"
	evCheckFailed = "check_failed"
	evNote        = "note"
	evLesson      = "lesson"
	evSupersede   = "supersede"
	evUpdate      = "update"
	evDone        = "done"
	evReopen      = "reopen"
	evCancel      = "cancel"
	evMerge       = "merge"
	evUndo        = "undo"
	evAsk         = "ask"
	evAnswer      = "answer"
	evWithdraw    = "withdraw"
	evRetryCap    = "retry_cap"
)

// Reasons a release event carries.
const (
	reasonHandoff    = "handoff"
	reasonReleased   = "released"
	reasonSessionEnd = "session_end"
)

// The data each event stores. The rules read these back (who held a claim, whether a
// claim was a completion check, what a merge moved), so they are typed here rather than
// assembled as loose maps where each event is written.

type addData struct {
	Parent    int64   `json:"parent,omitempty"`
	For       string  `json:"for,omitempty"`
	While     int64   `json:"while,omitempty"`
	Blocks    []int64 `json:"blocks,omitempty"`
	BlockedBy []int64 `json:"blocked_by,omitempty"`
	Related   []int64 `json:"related,omitempty"`
	Similar   []int64 `json:"similar,omitempty"` // strong candidates the filer overrode with --new
}

type addDupData struct {
	Title    string   `json:"title"`
	Why      string   `json:"why,omitempty"`
	For      string   `json:"for,omitempty"`
	Alias    bool     `json:"alias,omitempty"` // the title became a new alias
	Keywords []string `json:"keywords,omitempty"`
}

type claimData struct {
	TTL     int64  `json:"ttl"`
	Check   string `json:"check,omitempty"`   // independent or self: the claim is a completion check
	Next    bool   `json:"next,omitempty"`    // handed out from the top of the queue
	Resumed bool   `json:"resumed,omitempty"` // taken back when the session resumed
}

// releaseData is the data of release, expire, park, split and check_failed: every event
// that ends a claim says whose claim it was.
type releaseData struct {
	Reason   string `json:"reason,omitempty"` // release: handoff, released or session_end
	Holder   string `json:"holder"`
	Actor    string `json:"holder_actor,omitempty"`
	TTL      int64  `json:"ttl,omitempty"`
	Check    string `json:"check,omitempty"`      // the claim was a completion check
	Note     int64  `json:"note,omitempty"`       // the handoff note
	For      string `json:"for,omitempty"`        // person on whose word another session's claim was freed
	Hook     string `json:"hook,omitempty"`       // session end: the reason the harness gave
	Handoff  bool   `json:"handoff,omitempty"`    // session end: a handoff note was written during this claim
	Because  string `json:"because,omitempty"`    // check_failed: the failure, in the checker's words
	Reopened int64  `json:"reopened,omitempty"`   // check_failed: the descendant that was reopened
	Child    int64  `json:"child,omitempty"`      // split and check_failed: the new child
	Question int64  `json:"question,omitempty"`   // park: the question the task now waits on
	Claimed  int64  `json:"claimed_at,omitempty"` // expire: when the claim was taken
}

type doneData struct {
	Outcome  string `json:"outcome"`
	Evidence string `json:"evidence"`
	Direct   bool   `json:"direct,omitempty"` // closed without a claim
	Check    string `json:"check,omitempty"`
}

type reopenData struct {
	Because  string `json:"because,omitempty"`
	Cascade  bool   `json:"cascade,omitempty"` // reopened because a descendant became live again
	From     int64  `json:"from,omitempty"`    // cascade: that descendant
	Outcome  string `json:"outcome,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	ClosedBy string `json:"closed_by,omitempty"`
	ClosedAt int64  `json:"closed_at,omitempty"`
	Note     int64  `json:"note,omitempty"`
}

// cancelData is the data of cancel and merge: what reopen needs to undo them.
type cancelData struct {
	Reason    string  `json:"reason,omitempty"`
	For       string  `json:"for,omitempty"`       // rule 7: the person who said so
	Confirmed int64   `json:"confirmed,omitempty"` // rule 7: the answered question that approved it
	Status    string  `json:"status"`              // what the task was before
	Holder    string  `json:"holder,omitempty"`    // whose claim the cancel ended
	Into      int64   `json:"into,omitempty"`      // merge: the surviving task
	Alias     string  `json:"alias,omitempty"`     // merge: the alias the survivor gained, if it was new
	Moved     []int64 `json:"moved,omitempty"`     // merge: tasks whose blocker changed from this task to the survivor
	Left      []int64 `json:"left,omitempty"`      // merge: tasks this task still blocks
	Note      int64   `json:"note,omitempty"`      // merge: the note written on the survivor
}

type undoData struct {
	Undid    string  `json:"undid"` // cancel or merge
	Event    int64   `json:"event"` // the event that was undone
	Into     int64   `json:"into,omitempty"`
	Because  string  `json:"because,omitempty"`
	Restored []int64 `json:"restored,omitempty"` // blocks links moved back
	Note     int64   `json:"note,omitempty"`
}

type noteData struct {
	Kind string `json:"kind"`
	Auto bool   `json:"auto,omitempty"`
}

type lessonData struct {
	Lesson     int64  `json:"lesson"`
	Kind       string `json:"kind,omitempty"`
	Supersedes int64  `json:"supersedes,omitempty"`
	By         int64  `json:"superseded_by,omitempty"`
}

type updateData struct {
	Changed []string       `json:"changed"`
	Was     map[string]any `json:"was,omitempty"` // previous values of the fields that changed
	// What was put in and taken out, by the same names as Changed: links as task ids,
	// tags as their values, criteria as "number: text". The log keeps what the task
	// no longer shows.
	Added   map[string][]string `json:"added,omitempty"`
	Removed map[string][]string `json:"removed,omitempty"`
	// Criterion numbers this update used and retired. A number is never used again;
	// later updates read these back to know which are taken.
	CriteriaAdded   []int `json:"criteria_added,omitempty"`
	CriteriaDropped []int `json:"criteria_dropped,omitempty"`
	Released        bool  `json:"released,omitempty"`
}

// add notes values that an update put in under one of its Changed names.
func (d *updateData) add(what string, values ...string) {
	if len(values) == 0 {
		return
	}
	if d.Added == nil {
		d.Added = map[string][]string{}
	}
	d.Added[what] = append(d.Added[what], values...)
}

// remove notes values that an update took out.
func (d *updateData) remove(what string, values ...string) {
	if len(values) == 0 {
		return
	}
	if d.Removed == nil {
		d.Removed = map[string][]string{}
	}
	d.Removed[what] = append(d.Removed[what], values...)
}

type askData struct {
	Kind   string `json:"kind"`
	Parked bool   `json:"parked,omitempty"` // the asker's claim was given back
}

type answerData struct {
	For    string `json:"for,omitempty"`
	Source string `json:"source,omitempty"`
}

type retryCapData struct {
	Count    int `json:"count"`
	Released int `json:"released,omitempty"`
	Expired  int `json:"expired,omitempty"`
	Reopened int `json:"reopened,omitempty"`
	Failed   int `json:"check_failed,omitempty"`
}

// eventSpec is one entry for the log.
type eventSpec struct {
	Op       string
	Task     int64
	Question int64
	Note     int64
	Summary  string // one readable line; history, the events view and export print it as it is
	Data     any    // nil stores an empty object

	// Tool attributes the event to the tool itself rather than to the caller: claim
	// expiry and the retry cap. Session is then the session the event concerns.
	Tool    bool
	Session string
}

// event appends one entry to the log and returns its id. Every change an operation
// makes goes through here, in the same transaction as the change.
func (c *opCtx) event(e eventSpec) (int64, error) {
	data := []byte("{}")
	if e.Data != nil {
		b, err := json.Marshal(e.Data)
		if err != nil {
			return 0, err
		}
		data = fitData(b, storedTextLimit)
	}
	actor, kind, session := c.meta.Actor, c.meta.Kind, c.meta.Session
	if e.Tool {
		// The tool is not a person; of the two kinds the contract has, it is an agent.
		actor, kind, session = brand.SystemActor(), api.KindAgent, e.Session
	}
	return c.insert(`INSERT INTO event(at, actor, actor_kind, session, op, task_id, question_id, note_id, summary, data)
	                 VALUES(?,?,?,?,?,?,?,?,?,?)`,
		c.now, actor, kind, session, e.Op, nullID(e.Task), nullID(e.Question), nullID(e.Note),
		line(e.Summary, 200), string(data))
}

// eventRow is a stored event, with its data still encoded.
type eventRow struct {
	ID       int64
	At       int64
	Actor    string
	Kind     string
	Session  string
	Op       string
	Task     int64
	Question int64
	Note     int64
	Summary  string
	Data     string
}

const eventCols = `id, at, actor, actor_kind, session, op, COALESCE(task_id, 0), COALESCE(question_id, 0),
                   COALESCE(note_id, 0), summary, data`

func scanEvent(s scanner) (eventRow, error) {
	var e eventRow
	err := s.Scan(&e.ID, &e.At, &e.Actor, &e.Kind, &e.Session, &e.Op, &e.Task, &e.Question, &e.Note, &e.Summary, &e.Data)
	return e, err
}

func (e eventRow) decode(into any) error {
	return json.Unmarshal([]byte(e.Data), into)
}

func (e eventRow) api() api.Event {
	out := api.Event{
		ID: e.ID, At: unix(e.At), Actor: e.Actor, ActorKind: e.Kind, Session: e.Session, Op: e.Op,
		Task: ref(e.Task), Question: qref(e.Question), Summary: e.Summary,
	}
	if e.Data != "" && e.Data != "{}" {
		out.Data = json.RawMessage(e.Data)
	}
	return out
}

// taskEvents loads a task's log entries, oldest first, or newest first when desc is
// set. and is a further condition over the event table's columns, or "". The index on
// (task_id, id) is named so that no statistics can talk the planner into reading every
// event of one op instead.
func (c *opCtx) taskEvents(task int64, and string, desc bool, limit int, args ...any) ([]eventRow, error) {
	return collect(c, scanEvent, sqlTaskEvents(and, desc, limit), taskEventArgs(task, limit, args)...)
}

func sqlTaskEvents(and string, desc bool, limit int) string {
	q := `SELECT ` + eventCols + ` FROM event INDEXED BY event_task WHERE task_id = ?`
	if and != "" {
		q += ` AND ` + and
	}
	q += ` ORDER BY id`
	if desc {
		q += ` DESC`
	}
	if limit > 0 {
		q += ` LIMIT ?`
	}
	return q
}

func taskEventArgs(task int64, limit int, args []any) []any {
	out := append([]any{task}, args...)
	if limit > 0 {
		out = append(out, limit)
	}
	return out
}

// eventsWhere loads log entries by any condition over the event table's columns, oldest
// first. It is for operations that read the log across tasks (the digest's window,
// export); a single task's events are read with taskEvents, which names its index.
func (c *opCtx) eventsWhere(where string, args ...any) ([]eventRow, error) {
	return collect(c, scanEvent, `SELECT `+eventCols+` FROM event WHERE `+where+` ORDER BY id`, args...)
}

// latestEvent returns the newest event of a task among the given ops (any op when none
// is given), or nil. "Latest" is by id: the test clock stands still between commands.
func (c *opCtx) latestEvent(task int64, ops ...string) (*eventRow, error) {
	and, args := opFilter(ops)
	rows, err := c.taskEvents(task, and, true, 1, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// opFilter renders "op IN (...)" for the given ops, with its arguments.
func opFilter(ops []string) (string, []any) {
	if len(ops) == 0 {
		return "", nil
	}
	args := make([]any, len(ops))
	for i, op := range ops {
		args[i] = op
	}
	return `op IN (` + placeholders(len(ops)) + `)`, args
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	b := make([]byte, 0, 2*n)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}
