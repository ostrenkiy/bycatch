// Package api is the contract between the command line, the HTTP transport and the core.
//
// Every command is one operation: a typed Args value goes in and a typed Result value
// comes out, both plain JSON. Local mode and serve mode differ only in how these values
// travel (an in-process call or an HTTP POST), so anything that works in one works in
// the other. Text output is rendered by the command line from the Result, never by the core.
//
// The package has no dependencies beyond the standard library and holds no behaviour
// other than id formatting and the error type.
package api

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Operation names. One per command; these are also the last path segment in serve mode.
const (
	OpAdd          = "add"
	OpClaim        = "claim"
	OpShow         = "show"
	OpNote         = "note"
	OpUpdate       = "update"
	OpDone         = "done"
	OpReopen       = "reopen"
	OpCancel       = "cancel"
	OpAsk          = "ask"
	OpAnswer       = "answer"
	OpReady        = "ready"
	OpGroom        = "groom"
	OpDigest       = "digest"
	OpPrime        = "prime"
	OpQuery        = "query"
	OpExport       = "export"
	OpSessionStart = "session_start" // harness hook: renew and resume this session's claims, then prime
	OpSessionEnd   = "session_end"   // harness hook: release this session's claims
)

// Ops lists every operation.
var Ops = []string{
	OpPrime, OpAdd, OpClaim, OpShow, OpNote, OpUpdate, OpDone, OpReopen, OpCancel,
	OpAsk, OpAnswer, OpReady, OpGroom, OpDigest, OpQuery, OpExport,
	OpSessionStart, OpSessionEnd,
}

// Actor kinds.
const (
	KindPerson = "person"
	KindAgent  = "agent"
)

// Meta identifies who is calling. It comes from the environment (see internal/project)
// and is recorded on every event.
type Meta struct {
	Actor   string `json:"actor"`
	Kind    string `json:"kind"` // KindPerson or KindAgent
	Session string `json:"session"`
}

// Request and Response are the envelopes used by both transports.
type Request struct {
	Meta Meta            `json:"meta"`
	Args json.RawMessage `json:"args"`
}

type Response struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// ---------------------------------------------------------------------------------------
// Errors and exit codes
// ---------------------------------------------------------------------------------------

// Code classifies an error. Each class has its own process exit code so that scripts and
// agents can branch without parsing text. An operation that fails changes nothing.
type Code string

const (
	CodeInternal     Code = "internal"     // unexpected failure
	CodeUsage        Code = "usage"        // bad arguments
	CodeNotFound     Code = "not_found"    // no such task, question, lesson or project
	CodeCandidates   Code = "candidates"   // nothing created, likely duplicates found
	CodeRefused      Code = "refused"      // refused, needs confirmation (a guard rail)
	CodeConflict     Code = "conflict"     // the current state does not allow it
	CodeUnauthorized Code = "unauthorized" // serve mode: missing or wrong bearer token
	CodeUnavailable  Code = "unavailable"  // store busy or server unreachable; safe to retry
)

// Process exit codes.
const (
	ExitOK         = 0
	ExitFailure    = 1 // internal, unauthorized, unavailable
	ExitUsage      = 2
	ExitNotFound   = 3
	ExitCandidates = 4
	ExitRefused    = 5
	ExitConflict   = 6
	ExitFindings   = 7 // `groom --check` found something an agent can fix
)

// ExitCode maps an error class to its process exit code.
func (c Code) ExitCode() int {
	switch c {
	case CodeUsage:
		return ExitUsage
	case CodeNotFound:
		return ExitNotFound
	case CodeCandidates:
		return ExitCandidates
	case CodeRefused:
		return ExitRefused
	case CodeConflict:
		return ExitConflict
	default:
		return ExitFailure
	}
}

// Error is the only error type that crosses the api boundary. Hints say what to do
// next, most useful first: each is a runnable command or one line of advice. A hint
// never suggests bypassing a guard as the first step.
type Error struct {
	Code       Code        `json:"code"`
	Message    string      `json:"message"`
	Hints      []string    `json:"hints,omitempty"`
	Retryable  bool        `json:"retryable,omitempty"`  // true only for CodeUnavailable
	Candidates []Candidate `json:"candidates,omitempty"` // with CodeCandidates
}

func (e *Error) Error() string { return e.Message }

// Errorf builds an Error of the given class.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...), Retryable: code == CodeUnavailable}
}

// Hint returns e with one more hint appended.
func (e *Error) Hint(format string, args ...any) *Error {
	e.Hints = append(e.Hints, fmt.Sprintf(format, args...))
	return e
}

// AsError converts any error into an *Error, wrapping unknown ones as internal.
func AsError(err error) *Error {
	if err == nil {
		return nil
	}
	if e, ok := err.(*Error); ok {
		return e
	}
	return &Error{Code: CodeInternal, Message: err.Error()}
}

// ---------------------------------------------------------------------------------------
// Ids: short and typable. T-41 task, Q-7 question, L-3 lesson.
// ---------------------------------------------------------------------------------------

const (
	PrefixTask     = 'T'
	PrefixQuestion = 'Q'
	PrefixLesson   = 'L'
)

// TaskID formats a task id; zero formats as the empty string.
func TaskID(n int64) string { return formatID(PrefixTask, n) }

// QuestionID formats a question id.
func QuestionID(n int64) string { return formatID(PrefixQuestion, n) }

// LessonID formats a lesson id.
func LessonID(n int64) string { return formatID(PrefixLesson, n) }

func formatID(prefix byte, n int64) string {
	if n <= 0 {
		return ""
	}
	return string(prefix) + "-" + strconv.FormatInt(n, 10)
}

// ParseID reads "T-41", "t-41", "T41" or, when want is non-zero, a bare "41".
// It returns the prefix letter in upper case and the number.
func ParseID(s string, want byte) (prefix byte, n int64, err error) {
	raw := strings.TrimSpace(s)
	if raw == "" {
		return 0, 0, Errorf(CodeUsage, "missing id")
	}
	up := strings.ToUpper(raw)
	prefix = want
	digits := up
	if c := up[0]; c == PrefixTask || c == PrefixQuestion || c == PrefixLesson {
		prefix = c
		digits = strings.TrimPrefix(up[1:], "-")
	}
	n, perr := strconv.ParseInt(digits, 10, 64)
	if perr != nil || n <= 0 || prefix == 0 {
		return 0, 0, Errorf(CodeUsage, "%q is not an id", raw).Hint("ids look like T-41 (task), Q-7 (question) or L-3 (lesson)")
	}
	if want != 0 && prefix != want {
		return 0, 0, Errorf(CodeUsage, "%q is not a %s id", raw, idNoun(want)).Hint("expected something like %s", formatID(want, 41))
	}
	return prefix, n, nil
}

// LooksLikeID reports whether s has the shape of an id with a prefix letter (T-41, q7).
// The command line uses it to tell an id from free text in commands that take both.
func LooksLikeID(s string) bool {
	if len(s) < 2 {
		return false
	}
	c := s[0] &^ 0x20 // upper-case ASCII
	if c != PrefixTask && c != PrefixQuestion && c != PrefixLesson {
		return false
	}
	digits := strings.TrimPrefix(s[1:], "-")
	if digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func idNoun(prefix byte) string {
	switch prefix {
	case PrefixTask:
		return "task"
	case PrefixQuestion:
		return "question"
	case PrefixLesson:
		return "lesson"
	}
	return "known"
}

// ---------------------------------------------------------------------------------------
// Shared shapes
// ---------------------------------------------------------------------------------------

// Task statuses (stored) and states (derived; see the task_state view in schema.sql).
const (
	StatusOpen     = "open"
	StatusActive   = "active"
	StatusDone     = "done"
	StatusCanceled = "canceled"

	StateReady      = "ready"
	StateActive     = "active"
	StateBlocked    = "blocked"
	StateWaiting    = "waiting"
	StateStuck      = "stuck"
	StateGoal       = "goal"
	StateNoCriteria = "no-criteria"
	StateDone       = "done"
	StateCanceled   = "canceled"
)

// Claim says who holds a task and until when.
type Claim struct {
	Session   string    `json:"session"`
	Actor     string    `json:"actor"`
	ClaimedAt time.Time `json:"claimed_at"`
	ExpiresAt time.Time `json:"expires_at"`
	Yours     bool      `json:"yours"` // held by the calling session
}

// TaskSummary is the one-line form of a task used in every list.
type TaskSummary struct {
	ID                string     `json:"id"`
	Title             string     `json:"title"`
	Status            string     `json:"status"`
	State             string     `json:"state"`
	Priority          int        `json:"priority"`
	EffectivePriority int        `json:"effective_priority"`
	Parent            string     `json:"parent,omitempty"`
	Labels            []string   `json:"labels,omitempty"`
	Unblocks          []string   `json:"unblocks,omitempty"` // live tasks waiting on this one; filled in queue listings
	Claim             *Claim     `json:"claim,omitempty"`
	FiledByPerson     bool       `json:"filed_by_person,omitempty"`
	Outcome           string     `json:"outcome,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	ClosedAt          *time.Time `json:"closed_at,omitempty"`
}

// Origin records who filed a task, from which session and while working on which task.
type Origin struct {
	Kind    string `json:"kind"`
	Actor   string `json:"actor"`
	For     string `json:"for,omitempty"`
	Session string `json:"session,omitempty"`
	Task    string `json:"task,omitempty"`
}

// Criterion is one done-when line. N is stable: it is never renumbered.
type Criterion struct {
	N    int    `json:"n"`
	Text string `json:"text"`
}

// TaskDetail is the full record of one task.
type TaskDetail struct {
	TaskSummary
	Why       string      `json:"why,omitempty"`
	DoneWhen  []Criterion `json:"done_when,omitempty"`
	Paths     []string    `json:"paths,omitempty"`
	Keywords  []string    `json:"keywords,omitempty"`
	Aliases   []string    `json:"aliases,omitempty"` // titles of reports folded into this task
	Origin    Origin      `json:"origin"`
	DupOf     string      `json:"duplicate_of,omitempty"`
	Evidence  string      `json:"evidence,omitempty"`
	ClosedBy  string      `json:"closed_by,omitempty"`
	Bounces   int         `json:"bounces,omitempty"` // releases and reopens counted toward the retry cap
	UpdatedAt time.Time   `json:"updated_at"`
}

// Note kinds.
const (
	NoteProgress = "progress"
	NoteHandoff  = "handoff"
	NoteDecision = "decision"
	NoteProblem  = "problem"
	NoteLesson   = "lesson"
)

// Note is one append-only entry on a task.
type Note struct {
	ID        int64     `json:"id"`
	Task      string    `json:"task,omitempty"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	Cut       bool      `json:"cut,omitempty"`  // Body was shortened to fit a budget
	Auto      bool      `json:"auto,omitempty"` // written by the tool, not by an actor
	Actor     string    `json:"actor"`
	ActorKind string    `json:"actor_kind"`
	Session   string    `json:"session,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Lesson kinds.
const (
	LessonDecision = "decision"
	LessonGotcha   = "gotcha"
	LessonHowTo    = "howto"
)

// Lesson is a note worth keeping beyond its task. Lessons are superseded, never edited.
type Lesson struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	Body         string    `json:"body"`
	Task         string    `json:"task,omitempty"`
	Keywords     []string  `json:"keywords,omitempty"`
	Labels       []string  `json:"labels,omitempty"`
	Paths        []string  `json:"paths,omitempty"`
	SupersededBy string    `json:"superseded_by,omitempty"`
	Actor        string    `json:"actor"`
	Session      string    `json:"session,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// Question kinds, sources and statuses.
const (
	QuestionKindQuestion = "question"
	QuestionKindProblem  = "problem"
	QuestionKindApproval = "approval"

	QuestionSourceAsked    = "asked"
	QuestionSourceRetryCap = "retry_cap"

	QuestionOpen      = "open"
	QuestionAnswered  = "answered"
	QuestionWithdrawn = "withdrawn"
)

// Question is something only a person can settle. It needs a person (Open) while it is
// unanswered and its task, if it has one, is live; while Open it keeps that task out of
// the ready queue.
type Question struct {
	ID           string     `json:"id"`
	Task         string     `json:"task,omitempty"`
	TaskTitle    string     `json:"task_title,omitempty"`
	Kind         string     `json:"kind"`
	Text         string     `json:"text"`
	Status       string     `json:"status"` // open | answered | withdrawn
	Open         bool       `json:"open"`
	Answer       string     `json:"answer,omitempty"`
	Source       string     `json:"source"`
	Blocks       int        `json:"blocks"` // live tasks that wait on it, directly or through links
	AskedBy      string     `json:"asked_by"`
	AskedKind    string     `json:"asked_kind"`
	AskedSession string     `json:"asked_session,omitempty"`
	AskedAt      time.Time  `json:"asked_at"`
	AnsweredBy   string     `json:"answered_by,omitempty"`
	AnsweredFor  string     `json:"answered_for,omitempty"`
	AnsweredAt   *time.Time `json:"answered_at,omitempty"`
}

// Event is one line of the log.
type Event struct {
	ID        int64           `json:"id"`
	At        time.Time       `json:"at"`
	Actor     string          `json:"actor"`
	ActorKind string          `json:"actor_kind"`
	Session   string          `json:"session,omitempty"`
	Op        string          `json:"op"`
	Task      string          `json:"task,omitempty"`
	Question  string          `json:"question,omitempty"`
	Summary   string          `json:"summary"` // one readable line, e.g. "claim by a3f2 expired after 8h without a write"
	Data      json.RawMessage `json:"data,omitempty"`
}

// Candidate is a task that may be the same work as a new report.
type Candidate struct {
	ID       string     `json:"id"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	State    string     `json:"state"`
	Score    float64    `json:"score"`
	Reasons  []string   `json:"reasons,omitempty"` // e.g. "shared words: login, flaky", "same path"
	Actor    string     `json:"actor"`
	Session  string     `json:"session,omitempty"`
	FiledAt  time.Time  `json:"filed_at"`
	Outcome  string     `json:"outcome,omitempty"` // for a done match, so a regression can be reopened
	Reason   string     `json:"reason,omitempty"`  // for a canceled match, why it was canceled
	ClosedAt *time.Time `json:"closed_at,omitempty"`
}

// Omitted counts what a result left out to stay inside its token budget.
type Omitted struct {
	Notes   int  `json:"notes,omitempty"`
	Lessons int  `json:"lessons,omitempty"`
	History int  `json:"history,omitempty"`
	Links   int  `json:"links,omitempty"`   // children and linked tasks not listed
	WhyCut  bool `json:"why_cut,omitempty"` // a why text was shortened
}

// GoalRef is an ancestor of a task: the goal it belongs to.
type GoalRef struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Status   string      `json:"status"`
	Why      string      `json:"why,omitempty"`
	DoneWhen []Criterion `json:"done_when,omitempty"`
}

// Brief is everything a session with no memory needs to pick a task up.
type Brief struct {
	Task      TaskDetail    `json:"task"`
	Goals     []GoalRef     `json:"goals,omitempty"` // ancestors, nearest first
	BlockedBy []TaskSummary `json:"blocked_by,omitempty"`
	Blocks    []TaskSummary `json:"blocks,omitempty"`
	Children  []TaskSummary `json:"children,omitempty"`
	Related   []TaskSummary `json:"related,omitempty"`
	Questions []Question    `json:"questions,omitempty"` // open ones and answered ones, newest first
	Notes     []Note        `json:"notes,omitempty"`     // newest first; the latest handoff an actor wrote is always kept
	Lessons   []Lesson      `json:"lessons,omitempty"`   // the few that match this task
	History   []Event       `json:"history,omitempty"`   // newest first: claims, releases, expiries, reopens
	Omitted   *Omitted      `json:"omitted,omitempty"`
}

// QueueCounts summarises live work by derived state.
type QueueCounts struct {
	Ready      int `json:"ready"`
	Active     int `json:"active"`
	Blocked    int `json:"blocked"`
	Waiting    int `json:"waiting"`
	Stuck      int `json:"stuck"`
	Goals      int `json:"goals"`
	NoCriteria int `json:"no_criteria"`
}

// ---------------------------------------------------------------------------------------
// Operations
// ---------------------------------------------------------------------------------------

// AddArgs files a task. When a strong duplicate candidate exists that is named by
// neither DupOf nor Related, and New is not set, nothing is created and the call fails
// with CodeCandidates.
type AddArgs struct {
	Title     string   `json:"title"`
	Why       string   `json:"why,omitempty"`
	DoneWhen  []string `json:"done_when,omitempty"`
	Priority  *int     `json:"priority,omitempty"` // nil means the default, 2
	Parent    string   `json:"parent,omitempty"`
	Blocks    []string `json:"blocks,omitempty"`
	BlockedBy []string `json:"blocked_by,omitempty"`
	Related   []string `json:"related,omitempty"` // also acknowledges those tasks as duplicate candidates
	Labels    []string `json:"labels,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	Keywords  []string `json:"keywords,omitempty"`
	For       string   `json:"for,omitempty"`   // the person on whose behalf an agent files
	While     string   `json:"while,omitempty"` // task being worked on; empty infers it from the session's claim
	New       bool     `json:"new,omitempty"`
	DupOf     string   `json:"dup_of,omitempty"`
}

// AddResult reports what add did: exactly one of Created or Noted is set.
type AddResult struct {
	Created     *TaskSummary `json:"created,omitempty"`
	Noted       *Noted       `json:"noted,omitempty"`        // --dup-of: the report became a note
	Similar     []Candidate  `json:"similar,omitempty"`      // strong candidates the caller overrode with --new
	Split       string       `json:"split,omitempty"`        // parent the caller held; its claim was given back because it now has children
	CheckFailed string       `json:"check_failed,omitempty"` // goal whose completion check this new child fails
	Raised      []Question   `json:"raised,omitempty"`       // problems the retry cap raised
	NotApplied  []string     `json:"not_applied,omitempty"`  // --dup-of: parts of the report that were not copied to the task
	Hints       []string     `json:"hints,omitempty"`
}

// Noted says where a duplicate report was recorded.
type Noted struct {
	Task   TaskSummary `json:"task"`
	NoteID int64       `json:"note_id"`
}

// ClaimArgs takes one task, or with Next the top of the ready queue.
type ClaimArgs struct {
	Task       string   `json:"task,omitempty"`
	Next       bool     `json:"next,omitempty"`
	Labels     []string `json:"labels,omitempty"` // with Next: only tasks carrying one of these
	TTLSeconds int64    `json:"ttl_seconds,omitempty"`
	SelfCheck  bool     `json:"self_check,omitempty"`
	MaxTokens  int      `json:"max_tokens,omitempty"`
}

// Completion check kinds recorded when a goal is claimed or closed.
const (
	CheckIndependent = "independent"
	CheckSelf        = "self"
)

// Skipped is a ready task that `claim --next` passed over for the calling session.
type Skipped struct {
	ID     string `json:"id"`
	Reason string `json:"reason"` // "you did its children" or "you released it"
}

// ClaimResult carries the brief of the claimed task. Claimed is false, with no error,
// when Next found nothing to hand out.
type ClaimResult struct {
	Claimed  bool          `json:"claimed"`
	Already  bool          `json:"already,omitempty"` // this session already held it; nothing changed
	Check    string        `json:"check,omitempty"`   // set when the task is a goal up for its completion check
	Brief    *Brief        `json:"brief,omitempty"`
	AlsoHeld []TaskSummary `json:"also_held,omitempty"` // other tasks this session holds
	Skipped  []Skipped     `json:"skipped,omitempty"`
	Queue    *QueueCounts  `json:"queue,omitempty"` // when nothing was claimed: where the live work is
	Held     []TaskSummary `json:"held,omitempty"`  // when nothing was claimed: tasks other sessions hold
}

// ShowArgs asks for one task, question or lesson by id.
type ShowArgs struct {
	ID        string `json:"id"`
	MaxTokens int    `json:"max_tokens,omitempty"`
	Notes     int    `json:"notes,omitempty"` // 0 default, -1 all (exempt from the budget)
}

// ShowResult has exactly one field set, according to the id's prefix.
type ShowResult struct {
	Brief    *Brief    `json:"brief,omitempty"`
	Question *Question `json:"question,omitempty"`
	Lesson   *Lesson   `json:"lesson,omitempty"`
}

// NoteArgs appends a note. Kind handoff also releases the caller's claim on the task.
// Kind lesson needs LessonKind and may stand without a task.
type NoteArgs struct {
	Task       string   `json:"task,omitempty"` // empty: the one task this session holds
	Kind       string   `json:"kind"`
	Body       string   `json:"body"`
	LessonKind string   `json:"lesson_kind,omitempty"`
	Keywords   []string `json:"keywords,omitempty"`
	Labels     []string `json:"labels,omitempty"`
	Paths      []string `json:"paths,omitempty"`
	Supersedes string   `json:"supersedes,omitempty"`
}

type NoteResult struct {
	NoteID     int64      `json:"note_id"`
	Task       string     `json:"task,omitempty"`
	Kind       string     `json:"kind"`
	Lesson     string     `json:"lesson,omitempty"`     // id of the lesson created
	Superseded string     `json:"superseded,omitempty"` // id of the lesson it replaces
	Released   bool       `json:"released,omitempty"`   // a handoff gave the claim back
	Raised     []Question `json:"raised,omitempty"`     // problems the retry cap raised
}

// UpdateArgs edits fields and links. Pointer fields are unchanged when nil.
type UpdateArgs struct {
	Task          string   `json:"task"`
	Title         *string  `json:"title,omitempty"`
	Why           *string  `json:"why,omitempty"`
	Priority      *int     `json:"priority,omitempty"`
	Parent        *string  `json:"parent,omitempty"` // "none" clears it
	AddDoneWhen   []string `json:"add_done_when,omitempty"`
	DropDoneWhen  []int    `json:"drop_done_when,omitempty"` // criterion numbers as shown by show
	AddBlocks     []string `json:"add_blocks,omitempty"`
	DropBlocks    []string `json:"drop_blocks,omitempty"`
	AddBlockedBy  []string `json:"add_blocked_by,omitempty"`
	DropBlockedBy []string `json:"drop_blocked_by,omitempty"`
	AddRelated    []string `json:"add_related,omitempty"`
	DropRelated   []string `json:"drop_related,omitempty"`
	AddLabels     []string `json:"add_labels,omitempty"`
	DropLabels    []string `json:"drop_labels,omitempty"`
	AddPaths      []string `json:"add_paths,omitempty"`
	DropPaths     []string `json:"drop_paths,omitempty"`
	AddKeywords   []string `json:"add_keywords,omitempty"`
	DropKeywords  []string `json:"drop_keywords,omitempty"`
	Release       bool     `json:"release,omitempty"`
	For           string   `json:"for,omitempty"` // with Release: the person who said to free another session's claim
}

type UpdateResult struct {
	Task     TaskSummary `json:"task"`
	Changed  []string    `json:"changed,omitempty"` // names of what changed, e.g. "priority", "blocks"
	Released bool        `json:"released,omitempty"`
	Raised   []Question  `json:"raised,omitempty"` // problems the retry cap raised
}

// DoneArgs closes a task with a one-line outcome and the evidence for it.
type DoneArgs struct {
	Task      string `json:"task"`
	Outcome   string `json:"outcome"`
	Evidence  string `json:"evidence"`
	SelfCheck bool   `json:"self_check,omitempty"`
}

type DoneResult struct {
	Task     TaskSummary   `json:"task"`
	Already  bool          `json:"already,omitempty"` // this session had already closed it
	Check    string        `json:"check,omitempty"`   // for a goal: independent or self
	NowReady []TaskSummary `json:"now_ready,omitempty"`
}

// ReopenArgs sends a done task back with the specific failure, or undoes a cancel or merge.
type ReopenArgs struct {
	Task    string `json:"task"`
	Because string `json:"because,omitempty"` // required when the task is done
}

type ReopenResult struct {
	Task        TaskSummary `json:"task"`
	Already     bool        `json:"already,omitempty"`      // this session had just reopened it; nothing changed
	Undid       string      `json:"undid,omitempty"`        // "cancel" or "merge"
	Restored    []string    `json:"restored,omitempty"`     // what an undo put back
	Reopened    []string    `json:"reopened,omitempty"`     // done ancestors that became live again with it
	CheckFailed string      `json:"check_failed,omitempty"` // goal whose completion check this fails
	Raised      []Question  `json:"raised,omitempty"`       // problems the retry cap raised
}

// CancelArgs cancels a task, or with DupOf merges it into another. On a task filed by a
// person an agent needs For or Confirmed.
type CancelArgs struct {
	Task      string `json:"task"`
	Reason    string `json:"reason,omitempty"`
	DupOf     string `json:"dup_of,omitempty"`
	For       string `json:"for,omitempty"`
	Confirmed string `json:"confirmed,omitempty"` // id of a question a person answered that approved it
}

type CancelResult struct {
	Task       TaskSummary `json:"task"`
	Already    bool        `json:"already,omitempty"`
	MergedInto string      `json:"merged_into,omitempty"`
	Moved      []string    `json:"moved,omitempty"`     // what a merge moved to the surviving task
	Left       []string    `json:"left,omitempty"`      // links a merge left behind because moving them would loop
	Orphans    []string    `json:"orphans,omitempty"`   // live children left behind
	Questions  []string    `json:"questions,omitempty"` // unanswered questions that went quiet with the task
	Undo       string      `json:"undo"`                // the command that reverses this
}

// AskArgs raises a question for a person and parks a task on it.
type AskArgs struct {
	Task    string `json:"task,omitempty"` // empty: the one task this session holds, if any
	Text    string `json:"text"`
	Kind    string `json:"kind,omitempty"`    // question (default), problem or approval
	General bool   `json:"general,omitempty"` // about no task, even while holding one
}

type AskResult struct {
	Question Question `json:"question"`
	Already  bool     `json:"already,omitempty"`  // the same question is already open on that task
	Parked   string   `json:"parked,omitempty"`   // the task that left the ready queue
	Released bool     `json:"released,omitempty"` // the caller's claim on it was given back
}

// AnswerArgs resolves a question. An agent needs For (the person who answered) unless it
// withdraws a question that is no longer needed.
type AnswerArgs struct {
	Question string `json:"question"`
	Text     string `json:"text"`
	For      string `json:"for,omitempty"`
	Withdraw bool   `json:"withdraw,omitempty"`
}

type AnswerResult struct {
	Question Question     `json:"question"`
	Already  bool         `json:"already,omitempty"`
	Task     *TaskSummary `json:"task,omitempty"` // the task it was parked on, with its new state
}

// ReadyArgs lists the ready queue in hand-out order.
type ReadyArgs struct {
	Limit  int      `json:"limit,omitempty"`
	Labels []string `json:"labels,omitempty"`
}

type ReadyResult struct {
	Tasks []TaskSummary `json:"tasks"`
	Total int           `json:"total"`
	Queue QueueCounts   `json:"queue"`
}

// Grooming finding kinds.
const (
	FindingDuplicates  = "duplicates"
	FindingNoCriteria  = "no-criteria"
	FindingOrphaned    = "orphaned"
	FindingStuck       = "stuck"        // waits on a person
	FindingOldQuestion = "old-question" // waits on a person
)

// Finding is one thing wrong with the backlog. Findings an agent can fix carry the
// commands that would fix them; findings that wait on a person carry WaitingOn instead
// and do not count toward Total.
type Finding struct {
	Kind      string   `json:"kind"`
	IDs       []string `json:"ids"`
	Reason    string   `json:"reason"`
	Suggest   []string `json:"suggest,omitempty"`
	WaitingOn string   `json:"waiting_on,omitempty"` // question id a person has to answer
}

type GroomArgs struct {
	Limit int `json:"limit,omitempty"`
}

type GroomResult struct {
	Findings []Finding `json:"findings"` // fixable ones first, then those waiting on a person
	Total    int       `json:"total"`    // findings an agent can fix; zero means the backlog is clean
	Waiting  int       `json:"waiting"`  // findings that wait on a person
}

// DigestArgs asks for the summary a person reads. SinceSeconds is the window length;
// zero means the default of 24 hours.
type DigestArgs struct {
	SinceSeconds int64 `json:"since_seconds,omitempty"`
	Limit        int   `json:"limit,omitempty"`
}

// StuckTask is a task the retry cap is holding, with the reason in words.
type StuckTask struct {
	Task     TaskSummary `json:"task"`
	Reason   string      `json:"reason"` // e.g. "released 3 times"
	Question string      `json:"question,omitempty"`
}

type DigestResult struct {
	Project       string        `json:"project"`
	Since         time.Time     `json:"since"`
	Until         time.Time     `json:"until"`
	NeedsYou      []Question    `json:"needs_you"`
	NeedsYouTotal int           `json:"needs_you_total"`
	Unready       []TaskSummary `json:"unready"` // filed by a person, not handed out for want of done-when
	UnreadyTotal  int           `json:"unready_total"`
	Done          []TaskSummary `json:"done"`
	DoneTotal     int           `json:"done_total"`
	Stuck         []StuckTask   `json:"stuck"`
	StuckTotal    int           `json:"stuck_total"`
	NewByAgents   int           `json:"new_by_agents"`
	NewUrgent     int           `json:"new_urgent"`
	Merged        int           `json:"merged"`
	Canceled      int           `json:"canceled"`
}

// PrimeArgs asks for the session briefing.
type PrimeArgs struct {
	Limit     int `json:"limit,omitempty"`
	MaxTokens int `json:"max_tokens,omitempty"`
}

// PrimeClaim is a task the calling session holds, with the note to resume from.
type PrimeClaim struct {
	Task     TaskSummary `json:"task"`
	LastNote *Note       `json:"last_note,omitempty"` // the newest handoff or progress note an actor wrote
}

// PrimeResult is the session briefing. session_start returns the same shape.
type PrimeResult struct {
	Project       string        `json:"project"`
	Now           time.Time     `json:"now"`
	Actor         Meta          `json:"actor"`
	Claims        []PrimeClaim  `json:"claims"`
	Reclaimed     []string      `json:"reclaimed,omitempty"` // session_start on resume: claims taken back
	Released      []TaskSummary `json:"released"`            // released by this session and still unclaimed
	Ready         []TaskSummary `json:"ready"`               // the top of the queue
	ReadyTotal    int           `json:"ready_total"`
	Questions     []Question    `json:"questions"` // open ones, most blocking first
	QuestionsOpen int           `json:"questions_open"`
	GroomFindings int           `json:"groom_findings"` // findings an agent can fix
	Lessons       []Lesson      `json:"lessons,omitempty"`
	Queue         QueueCounts   `json:"queue"`
	Omitted       *Omitted      `json:"omitted,omitempty"`
}

// QueryArgs runs one read-only SELECT over the documented views.
type QueryArgs struct {
	SQL   string `json:"sql"`
	Limit int    `json:"limit,omitempty"`
}

type QueryResult struct {
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated,omitempty"`
}

// ExportArgs asks for a full dump.
type ExportArgs struct{}

// ExportTask is a task with everything attached to it.
type ExportTask struct {
	TaskDetail
	Blocks  []string `json:"blocks,omitempty"`
	Related []string `json:"related,omitempty"`
	Notes   []Note   `json:"notes,omitempty"`
}

type ExportResult struct {
	Project       string       `json:"project"`
	SchemaVersion int          `json:"schema_version"`
	ExportedAt    time.Time    `json:"exported_at"`
	Tasks         []ExportTask `json:"tasks"`
	Questions     []Question   `json:"questions"`
	Lessons       []Lesson     `json:"lessons"`
	Events        []Event      `json:"events"`
}

// SessionStartArgs is sent by the session-start hook: renew the session's claims, take
// back the ones its own session end released (Source "resume"), and return the briefing.
type SessionStartArgs struct {
	Source    string `json:"source,omitempty"` // startup, resume, clear, compact, fork
	Limit     int    `json:"limit,omitempty"`
	MaxTokens int    `json:"max_tokens,omitempty"`
}

// SessionEndArgs is sent by the session-end hook: release every claim the session holds.
type SessionEndArgs struct {
	Reason string `json:"reason,omitempty"`
}

// ReleasedClaim is one claim a session end gave back.
type ReleasedClaim struct {
	Task    string `json:"task"`
	Handoff bool   `json:"handoff"` // false: the tool noted "ended without handoff"
}

type SessionEndResult struct {
	Released []ReleasedClaim `json:"released"`
}

// ---------------------------------------------------------------------------------------
// Results of commands that are not operations (they never reach the core); typed here so
// that --json output is stable.
// ---------------------------------------------------------------------------------------

// InitAction is one path `init` looked at.
type InitAction struct {
	Path   string `json:"path"`
	Action string `json:"action"` // created, updated, unchanged, removed, skipped
	Note   string `json:"note,omitempty"`
}

type InitResult struct {
	Project string       `json:"project"`
	Root    string       `json:"root"`
	Actions []InitAction `json:"actions"`
	Next    []string     `json:"next,omitempty"` // what a person still has to do

	Homes *InitHomes `json:"homes,omitempty"` // where things go; absent when this run had nothing to say of it
}

// InitHomes is where the kinds of item go: what a run recorded, and what a person has yet to
// choose, with what the project uses and the advice that follows from it.
type InitHomes struct {
	Chosen    []InitHome   `json:"chosen,omitempty"`
	Undecided []string     `json:"undecided,omitempty"` // kinds without a home
	Found     []InitFound  `json:"found,omitempty"`
	Advice    []InitAdvice `json:"advice,omitempty"`
	Accept    string       `json:"accept,omitempty"` // the command that records all of the advice
	Choose    string       `json:"choose,omitempty"` // the form of the command for another choice
}

type InitHome struct {
	Kind string `json:"kind"`
	Home string `json:"home"`
	Note string `json:"note,omitempty"` // what the home lacks for the kind
}

type InitFound struct {
	What  string `json:"what"`
	Where string `json:"where,omitempty"`
}

type InitAdvice struct {
	Kind string `json:"kind"`
	Home string `json:"home"`
	Fit  string `json:"fit"` // good, fair or poor
	Why  string `json:"why"`
}

type VersionResult struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Schema  int    `json:"schema"`
}
