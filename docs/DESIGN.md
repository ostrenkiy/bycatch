# tq design

How tq v1 is built: the architecture, the data model, the exact meaning of each rule and
each command. `docs/SPEC.md` says what the product must do and wins any conflict;
`DECISIONS.md` lists where this design departs from it and why. The code contract lives in
two files that this document explains rather than repeats:

- `internal/api/api.go` — every operation's arguments and result, the error classes and exit codes
- `internal/store/schema.sql` — tables, indexes and the documented views

## 1. Shape

```
cmd/tq            main: calls cli.Main
internal/brand    the product name, in one constant, and every name derived from it
internal/api      the contract: op names, Args/Result types, Error, exit codes, id formatting
internal/clock    the one place the program asks what time it is (system, file-backed for tests)
internal/store    SQLite: open, migrate, transactions, the read-only query connection
internal/rank     Ranker interface + the lexical implementation (duplicates, lessons)
internal/core     the operations and the eight rules; Hub.Dispatch(ctx, project, op, meta, args)
internal/client   Client interface; Local (in-process core) and HTTP implementations
internal/server   `tq serve`: bearer auth, routing to Hub.Dispatch
internal/project  .tq.toml discovery, configuration and environment, data directory, identity
internal/setup    `tq init` / `--remove`: embedded skill, hooks and AGENTS.md templates
internal/cli      argument parsing, help, text and JSON rendering, exit codes
internal/tqtest   test harness: build the binary once, run it as an actor, both modes, fake clock
```

One code path for both modes:

```
cli command ── builds api.XArgs ──► client.Call(ctx, op, args, &result)
                                      ├─ Local: json ─► Hub.Dispatch ─► json        (same process)
                                      └─ HTTP:  json ─► POST /v1/{project}/{op} ─► server ─► Hub.Dispatch
cli renders text or --json from the typed result, identically in both modes
```

The local client marshals to JSON and back on purpose: whatever works locally is then
serialisable and works through `tq serve`. The core never formats text for a terminal and
never reads the environment, flags, the working directory or the wall clock directly.

Dependency rules (tests enforce the first and the last):

- `api`, `store`, `rank`, `core` do not import `net/http` or `net`. Only `server`, `client`
  (HTTP) and the digest push in `cli` touch the network.
- `core` imports `api`, `store`, `rank`, `clock`, `brand`. `cli` imports `api`, `client`,
  `project`, `setup`, `clock`, `brand` and never `core` or `store` (the local client owns that).
- Third-party modules: `modernc.org/sqlite` (driver), `github.com/spf13/pflag` (flags after
  positional arguments), `github.com/BurntSushi/toml` (`.tq.toml`), and `golang.org/x/sys`
  already linked by the driver (terminal detection). Nothing else without a line in
  `DECISIONS.md`.
- The name: `brand.Name = "tq"` is the single constant. The environment prefix (`TQ_`), the
  project file (`.tq.toml`), the data directory, the skill name and the marker comments
  derive from it. Commands shown to users in hints and suggestions are built with
  `brand.Name`. A test fails when a non-test Go file outside `internal/brand` contains the
  name as a word inside a string literal; embedded templates use a placeholder.

## 2. Project, store and identity

**Project file.** `.tq.toml` at the repo root, committed:

```toml
project = "myrepo-3fa9"       # names the backlog; every clone and worktree resolves to it
# claim_ttl = "8h"            # optional
```

`init` writes `project = "<directory name>-<4 random hex digits>"` unless `--project NAME`
is given, so two unrelated repos with the same directory name do not share a backlog.
Project names match `^[a-z0-9][a-z0-9._-]{0,63}$`.

Resolution: `TQ_PROJECT` if set, else walk up from the working directory to the nearest
`.tq.toml`. No project found is a `not_found` error. Its hints say where it looked and that
the command belongs inside the repository; `tq init` is mentioned last, as what starts a
new backlog and adds files to the repo. Nothing ever falls back to a default backlog.

**Store.** One SQLite file per project, in a directory of its own:
`<data dir>/<project>/tq.db`. The data directory is `TQ_DATA_DIR`, else
`~/Library/Application Support/tq` on macOS, else `${XDG_DATA_HOME:-~/.local/share}/tq`. It
is outside every working tree and is created on first use. Each project has its own
directory so that a harness sandbox can be given write access to one project's store and
nothing else (section 9).

- Connection: `busy_timeout` 10 s, `foreign_keys` on, `synchronous` NORMAL, one connection
  per process, write transactions begin IMMEDIATE (`_txlock=immediate`).
- WAL is not set in the connection string: after opening, read `PRAGMA journal_mode`; if it
  is not `wal`, set it in a retry loop on SQLITE_BUSY bounded by 10 s (the busy handler does
  not cover that pragma), and fail if the mode still is not `wal`.
- Schema creation and migration run inside one immediate transaction keyed on
  `PRAGMA user_version`, so twenty processes opening a fresh store at once converge.
- A test reads the pragmas back (a misspelt pragma is silently ignored otherwise) and
  asserts that FTS5 is compiled in.
- Never bind `time.Time`; times are unix seconds. Classify busy errors by `Code() & 0xff`,
  never by message; after the timeout they surface as `unavailable` (retryable).
- Run `PRAGMA optimize` before closing a connection that wrote.

**Transactions.** An operation that writes runs entirely inside one immediate transaction:
the sweep's selection, validation, ranker queries, rule checks, renewal, writes and events.
An operation that only reads runs its statements in one read transaction so it sees one
snapshot; before that it makes a cheap check and opens a short write transaction only when
there is something to sweep or renew.

**Server.** When `TQ_SERVER` is set in the environment, the CLI uses the HTTP client with
the bearer token from `TQ_TOKEN`. Otherwise it uses the local client. Both come from the
environment only: the project file is committed and may come from a repository the user
does not control, so it can name the backlog but never where requests and credentials go.
An unknown key in `.tq.toml`, `server` included, is an error that says so. The claim TTL is
resolved by the client (`--ttl`, `TQ_CLAIM_TTL`, `claim_ttl`) and sent with the claim.

**Identity** (`api.Meta`), resolved by `internal/project` from the environment. First match
wins, per field:

| Step | actor | kind | session |
| --- | --- | --- | --- |
| 1 | `TQ_ACTOR` | `TQ_ACTOR_KIND` | `TQ_SESSION` |
| 2 Claude Code: `CLAUDE_CODE_CHILD_SESSION=1` or `CLAUDECODE=1` | `claude-code` | agent | `CLAUDE_CODE_SESSION_ID` |
| 3 Codex: `CODEX_SESSION_ID` or `CODEX_THREAD_ID` set | `codex` | agent | `CODEX_SESSION_ID`, else `CODEX_THREAD_ID` |
| 4 nothing detected | OS user name | person when stdin or stderr is a terminal, else agent | fallback id |

The fallback session id is `wt-` + 8 hex digits of sha256(actor, host name, project root
path). It gives one stable identity per actor, machine and working tree: commands in one
checkout agree on who they are. It is right for a person at a terminal; an agent harness
that tq does not know should set `TQ_SESSION`. A harness marker without a session id
(step 2 or 3) still makes the caller an agent and uses the fallback id.

`tq hook … --harness NAME` takes the actor from `--harness` and the session from the
`session_id` on stdin, because hook processes do not reliably carry the variables above.

**Clock.** Everything takes "now" from `internal/clock`. Production uses the system clock.
When `TQ_TEST_CLOCK_FILE` names a file, the clock reads unix seconds from it on every call;
the test harness advances time by replacing the file (write and rename), and it works the
same for CLI processes and for a `tq serve` process. A file that is named but cannot be
read or parsed is a hard error, not a fall back to the wall clock. This is a test seam.

## 3. Data model

See `schema.sql` for columns. The points that are not obvious from it:

- **Criteria** are rows, because rule 1 and grooming test for their presence. A criterion's
  number (`pos`) is assigned once and never renumbered.
- **Tags** are `label` (routing), `path` (files or areas), `keyword` (synonyms the filer
  adds) and `alias` (the title of a report folded into this task; searched as an
  alternative title so the next paraphrase still matches).
- **Notes** are append-only. Kinds: progress, handoff, decision, problem, lesson. A lesson is
  a note of kind `lesson` with a `lesson_kind` (decision, gotcha, howto), its own tags and an
  `L-n` id; it may stand without a task. Lessons are superseded, never edited.
- **Filed by a person** means `origin_kind = 'person'` or `origin_for` is set (an agent
  filing on a person's behalf). Rule 7 guards these.
- **Questions** have a status (open, answered, withdrawn). A question needs a person while
  it is open and its task is live, or it has no task: closing a task silences its questions
  without touching them and reopening it brings them back. Nothing ever closes a question
  as a side effect. The `open_questions` view is the single definition.
- **Events** record every change with actor, kind, session and time, a one-line `summary`
  written with the event, and a JSON `data` object. For `cancel` and `merge`, `data` holds
  exactly what `reopen` needs to undo them.
- **Order is by id.** Timestamps serve expiry and the 24-hour, 3-day and 30-day windows
  only. Every "latest", "newest", "since" and "not since undone" is decided by id, using
  the event id when it crosses tables (every note, answer and release has an event). The
  test clock stands still between commands, so anything ordered by time would be wrong.
- **Search rows**: after any change to a task's title, why or tags the core rewrites that
  task's row in `task_search` (`tags` = `store.SearchTags(keywords, aliases, labels, paths)`).
  Lessons likewise in `lesson_search`.
- **Ids**: `T-41`, `Q-7`, `L-3`. `AUTOINCREMENT`, never reused. Commands accept `T-41`,
  `t-41`, `T41` and, where the kind is known, `41`.

### Derived state

Never stored; computed by the `task_state` view. In order of precedence for an open task:
`stuck` (open retry-cap problem) → `waiting` (any open question) → `blocked` (a blocker not
closed) → `goal` (children not closed) → `no-criteria` → `ready`. "Live" means open or
active; "closed" means done or canceled. Every operation begins with the sweep (rule 2), so
a stored `active` always means claimed and unexpired.

### The "waits on" graph

A parent waits on its children; a task waits on its blockers. Urgency flows along these
edges (rule 3), and no write may close a loop in this graph: `add`, `update`, merge and
undo all refuse (or skip, for a merge's moved links) a parent or blocks link that would
make a task wait on itself, directly or through any mix of the two kinds of edge.

### Cost rules

The views are the definition of derived state and the reference for tests, but they are
not free: `task_urgency` is a closure over the store and `task_state` probes several
indexes per row. On a 10,000-task store every operation must stay far below 100 ms as a
whole process. So:

- An operation computes `task_urgency` at most once and scans `task_state` over the open
  tasks at most once. Counts, the queue head and the summaries of neighbouring tasks come
  from that one pass.
- Single tasks are never looked up through `tasks` or `ready` (those evaluate the closure).
  Use `task` plus `task_state WHERE id IN (...)`, and `task_urgency WHERE id IN (...)` only
  when the effective priority is shown.
- `claim --next` does not scan the store: the candidates are the ready tasks that
  `task_urgency` boosts, plus the first ready rows in `(priority, created_at, id)` index
  order; the head of the merged list is the answer.
- Every recursive query over `parent_id` or `link` (ancestors, descendants, question impact,
  loop checks) names the recursive table first and uses `CROSS JOIN` to pin that order.
- The outermost query always states its `ORDER BY`; a view's own order does not survive a join.
- A property test builds random stores and checks that whatever the core computes its own
  way (states, counts, effective priorities, queue order) equals what the views say.

## 4. The eight rules, exactly

**1. Ready.** `state = 'ready'`: open, has at least one criterion, no blocker that is live,
no open question, no child that is live, unclaimed.

**2. Claims.**
- `claim` checks and writes in one immediate transaction: `status='active'`,
  `claim_session`, `claim_actor`, `claimed_at`, `claim_ttl`, `claim_expires = now + ttl`.
- Default TTL: **8 hours**. Reason in `DECISIONS.md`.
- Renewal: any operation by the holder that names the task, reads included, sets
  `claim_expires = now + claim_ttl` on it. `add` renews the task it was filed from. The
  session-start hook renews every claim of its session. Renewals are not logged.
- Sweep: at the start of every operation, each task whose `claim_expires < now` is
  released: status open, claim cleared, event `expire` attributed to actor `tq` with the
  old holder's session, summary "claim by <session> expired after <ttl> without a write".
  It is a bounce (rule 6). Selection and release happen in the same immediate transaction.
- Release: `note --handoff` (reason `handoff`), `update --release` (reason `released`),
  session end (reason `session_end`). Status open, claim cleared, event `release`. It is a
  bounce. At session end, a task the holder wrote no handoff note for during this claim
  also gets an automatic handoff note, "ended without handoff". A plain `--release` writes
  no note; the history line says it.
- Who may release: the holder. A person may release any claim. An agent releasing another
  session's claim needs `--for PERSON` (the person who said to free it); the event records it.
- Parking (`ask` on a task the caller holds) and splitting (rule 5) clear the claim with
  events `park` and `split`. Neither is a bounce.
- Resume: `session_start` with source `resume` takes back each task whose latest event is
  this session's own `release` with reason `session_end` and which is ready now: event
  `claim` with `resumed: true`.

**3. Order.** Effective priority, then `created_at`, then `id`. Effective priority is the
minimum of the task's own priority and the priority of every live task that waits on it:
its ancestors and the tasks it blocks, transitively and in any mix. `claim --next` hands
out the first ready task, in that order, that passes two filters, and reports what it
passed over in `Skipped` with the reason:
- goals whose completion check the session may not run (rule 5);
- tasks whose latest bounce is this session's own voluntary release (handoff, released or
  failed check): it just gave the task up, so it is not handed straight back. `claim T`
  still works.

**4. Unblocking.** Nothing to do: state is derived. A canceled blocker frees its dependents
as a done one does.

**5. Independent check.** A task that has children is a goal. When all of them are closed
it becomes ready, and claiming it or closing it is its completion check. The claim (or the
direct `done`) event then records `check`. Let W be the sessions that have a `claim` or
`done` event on any descendant of the goal.
- `claim T` and `done T` by a session in W are refused (`refused`) unless `--self-check`.
  The event records `check: "independent"` or `check: "self"`.
- `claim --next` skips such goals ("you did its children").
- Failed check: while a session holds a goal on a claim recorded as a check, its `reopen`
  of a descendant, or its `add --parent G`, releases the goal with event `check_failed`
  (data: the failure text or the new child). That is a bounce on the goal.
- Split: when a session adds a child under a task it holds on an ordinary claim, the
  parent can no longer be closed or handed out, so its claim is given back with event
  `split`. Not a bounce. The session claims a child to carry on.
- A done task has no live children: `done` refuses while a child is live; `add --parent`
  and `update --parent` refuse a closed parent; and making a task live again (`reopen` of a
  done task, undo of a cancel) reopens each done ancestor with it (event `reopen` with
  `cascade: true`, not a bounce), so the goal gets its check again.

**6. Retry cap.** Bounce events on a task are `release`, `expire`, `reopen` (not the
cascade) and `check_failed`. A release or expiry is forgiven when the next `claim` event on
that task is by the same session: the session came back. Count the unforgiven bounce
events whose id is greater than the `answer` event of the task's last retry-cap question,
or all of them if there is none. When the count is 3 or more and no retry-cap question is
open, the tool raises one: kind problem, source `retry_cap`, asked by actor `tq`, text
naming the counts and the last reason, e.g. `T-52 bounced 3 times (released 2, reopened 1).
Last: "…". Rewrite it, split it, cancel it, or say how to proceed.` The task is `stuck`
until a person answers it (or it is answered `--for` a person). A retry-cap question cannot
be withdrawn. Answering resets the count.

**7. Reversible grooming.**
- `cancel T` with a reason: status canceled, claim cleared, `closed_at`, event `cancel`
  with the reason. Refused with `conflict` when another session holds it (a person may
  override; an agent with `--for`). Live children stay where they are and are reported.
- `cancel T --dup-of S` (merge): as cancel, plus `dup_of = S`; S gains an alias tag with
  T's title, an automatic progress note "merged T-87: <title> — <why>", and T's outgoing
  `blocks` links, except a link to S itself, one S already has, and one that would close a
  loop (those stay on T and are reported in `Left`). No tags are copied and no children
  move. S must be live or done, not T, and not itself merged away (the error names its
  survivor). Event `merge` records the alias and each link moved.
- `reopen T` on a canceled task undoes it: T is open and unclaimed, `dup_of` is cleared,
  the alias is removed, each recorded link is moved back if S still has it, S gets a note
  that the merge was undone, and done ancestors reopen (rule 5). Event `undo`.
- Guard: when the actor is an agent and the task was filed by a person, `cancel` (with or
  without `--dup-of`) is refused (`refused`) unless `--for PERSON` or `--confirmed Q-n`,
  where Q-n was answered by or for a person (not withdrawn) and is task-less or attached to
  T or S. The event records which. A person acting directly needs neither. The refusal's
  hints put the step that respects the guard first: an approval question already open on
  the task ("already asked: Q-9, 2 days ago"), else `tq ask T-5 --approval "…"`; then, in
  words, "if a person told you to, add --for NAME".

**8. Duplicates.** Before creating, `add` asks the ranker for candidates among live tasks
and tasks closed in the last 30 days that were not merged away, plus siblings (same parent)
and tasks sharing a path. Tasks the report names itself (its parent and that parent's
ancestors, `--blocks`, `--blocked-by`) are not candidates.
- The ranker decides `Strong`. A report is scored against a task's title and against each
  of its aliases separately and the best score counts, so folding a report into a task
  never makes the next match weaker.
- If any strong candidate is named by neither `--related` nor `--dup-of`, and `--new` is
  not given, nothing is created and the error is `candidates` (exit 4), listing up to 3:
  a live one with who filed it and when; a done one with its outcome and
  `tq reopen S --because "…"`; a canceled one with its reason.
- `--dup-of S` (S live or done): nothing is created; S gets a progress note with the
  report (title, why, who), an alias tag with the title and the report's keywords. The rest
  of the report (done-when, priority, links, labels, paths) is not copied; `NotApplied`
  lists it with the `update` command that would apply it. If S is done the hints include
  the `reopen` command.
- `--related S`: created and linked `related` to S. It answers the question for S only.
- `--new`: created; each strong candidate is recorded in `suspect` so grooming reports the
  pair until it is merged, linked related, or one of the two closes.

## 5. Operations

Arguments and results are the structs in `api.go`. Behaviour beyond the rules above:

**Text that is stored.** Every operation rejects control characters in what it stores
(`usage` error naming the field): single-line fields (title, outcome, names, labels, paths,
keywords, the actor and the session) accept no control character at all; multi-line fields
(why, done-when, note bodies, question and answer text, evidence, reasons) accept newline
and tab only. The output rule in section 7 is the second layer.

**add** — title required, one line. `origin_task` is `While`, else the task the session
holds (the most recently claimed if several). Links must exist; the parent must be live;
the loop rule applies. Split and failed check as rule 5. The result's hints say when the
task is not ready and the one command that makes it ready.

**claim** — `Task` xor `Next`. An explicit claim of a task that is not ready fails with
`conflict` and says why and what to do (the blocker, the question, missing criteria, the
live children, or the holder with its last write and expiry). Same session again:
`Already`, renewed, nothing else changes. The result carries the brief (as `show`) and
`AlsoHeld`, the other tasks this session holds. `--next` is not repeat-safe on purpose:
subagents share their parent's session id and each needs its own task, so a second
`--next` takes a second task and `AlsoHeld` makes that visible. `--next` with nothing to
hand out: `Claimed=false`, no error, `Queue` counts and `Held`, up to three tasks other
sessions hold, most urgent first.

**show** — `T-n` returns a `Brief`; `Q-n` a question; `L-n` a lesson. The brief holds the
task, its ancestors, linked tasks, questions (open ones and answered ones with their
answers), notes, matching lessons (unsuperseded, at most 3, ranked by the ranker) and the
history lines for claims, releases, expiries and reopens.
Budget: `MaxTokens` (default 1500) is counted in the core as the summed length of the
result's text fields divided by 4, so text, `--json` and HTTP get the same cut. Never cut:
the title, done-when, questions with their answers, and the latest handoff note an actor
wrote. Cut, in this order, until it fits: automatic notes; history beyond 3; lessons beyond
3; notes beyond the 3 newest; linked-task lists beyond 10 each; the ancestors' why; other
note bodies (to 300 characters, marked `Cut`); the tail of the task's why. `Omitted` counts
what went. `Notes = -1` (`--notes all`) exempts notes from the cut. A brief still over
budget after the last step is returned as it is.

**note** — default kind progress. `Task` empty means the one task this session holds
(`usage` error listing them if there are several or none; lessons need no task). Kind
handoff releases the caller's claim in the same transaction. Lessons take `LessonKind`,
tags, and `Supersedes L-n` (error if that lesson is already superseded).

**update** — edits fields, criteria (drop by number), links and tags; the loop rule
applies; the parent must be live; `Parent "none"` clears it. `Release` as rule 2. Anyone may
update; the event records who. Changing title, why or tags rewrites the search row.

**done** — `Outcome` (one line) and `Evidence`, both required. Allowed on a task the
session holds, or on an open unclaimed task (a direct close, logged as such). Held by
another session: `conflict`. Live children: `conflict` listing them. Goals: rule 5.
`NowReady` lists up to 3 tasks this made ready. Same session repeating `done` on a task it
closed: `Already`. Another session on a done task: `conflict` showing the outcome.

**reopen** — done → open: `Because` required; appends a problem note with it; clears
outcome, evidence, `closed_at`, `closed_by` (the event keeps them); a bounce; a failed
check when rule 5 says so; ancestors cascade. canceled → open: undo (rule 7). On a task
that is already live: `Already` only when the latest event on it is this session's own
`reopen` (a retry); otherwise `conflict`, because the text would be lost: the hints offer
`tq note T --problem "…"`, and for a goal held as a check they name its done children and
`tq add "…" --parent G`.

**cancel** — rule 7. A reason or `DupOf` is required. Already canceled: `Already`.
`Orphans` lists live children left behind, `Questions` the unanswered questions that went
quiet with the task, `Undo` the command that reverses it.

**ask** — creates a question and parks a task on it. `Task` empty means the one task this
session holds; with several, a `usage` error listing them; with none, or with `General`,
the question is about no task. If the same text is already open on that task the existing
question is returned (`Already`). The caller's claim on the task is parked. Kinds:
question (default), problem, approval.

**answer** — sets the answer. An agent needs `For` (the person whose answer it relays) or
`Withdraw` (the question is moot; refused for retry-cap questions). A person needs neither.
Already answered: `conflict` showing the existing answer, unless the text is identical
(`Already`). Returns the parked task with its new state.

**ready** — the queue in hand-out order, `Limit` default 10, optional label filter (any
of). Each row carries `Unblocks`. `Total` and `Queue` come from the same pass.

**groom** — findings, `Limit` default 20. Those an agent can fix come first and make up
`Total`; those that wait on a person come last, carry `WaitingOn`, and count in `Waiting`
only. A clean backlog is `Total == 0`.

| Kind | Condition | Suggestions (one per line) |
| --- | --- | --- |
| duplicates | a `suspect` pair, both live, not linked related | `tq cancel B --dup-of A` · `tq update B --related A` |
| no-criteria | open task with no criterion; person-filed ones first | `tq update T --done-when "…"` |
| orphaned | live task whose parent is canceled | `tq update T --parent none` · `tq cancel T --reason "…"` |
| stuck | state stuck; waits on its retry-cap question | `tq show Q` |
| old-question | open question older than 3 days, not retry-cap | `tq show Q` |

**digest** — window `SinceSeconds` (default 24 h) ending now. `NeedsYou`: all open
questions, most blocking first (current, not windowed). `Unready`: tasks a person filed
that are not handed out for want of done-when (current). `Done`: tasks closed as done in
the window, newest first, with outcomes. `Stuck`: current. `NewByAgents`: tasks created in
the window with origin kind agent and no `--for`; `NewUrgent` of those have priority 0.
`Merged` / `Canceled`: merge and cancel events in the window not since undone. The CLI
renders the text; `--push` POSTs `{"project","since","until","text","digest":{…}}` as JSON to
the URL in `TQ_WEBHOOK_URL`, from the client side. The URL is read from the environment
only: webhook URLs are secrets and `.tq.toml` is committed.

**prime** — claims of this session, each with the newest handoff or progress note an actor
wrote; tasks this session released that are still unclaimed; the top of the ready queue
(default 5) with the total; open questions (default 3, most blocking first) with the total;
the count of grooming findings an agent can fix; up to 3 lessons matching the claimed
tasks; queue counts. One budget (default 600 tokens, counted as in `show`). Cut order:
lessons, ready beyond 3, questions beyond 1, then note bodies to 300 characters and
question and lesson texts to 120; claims and released tasks are never dropped.

**query** — exactly one statement whose first keyword is SELECT, WITH or VALUES; anything
after the first top-level `;` is a `usage` error. It runs on a separate connection opened
`mode=ro` with the attached-database limit set to zero, with a 5 s timeout and `Limit`
default 50 rows (`Truncated` when cut). A test proves that ATTACH, PRAGMA, a second
statement and `VACUUM INTO` leave the store and the disk unchanged.

**export** — everything, as `ExportResult`.

**session_start / session_end** — the hooks (section 9). `session_start` renews and
resumes (rule 2) and returns the prime data. `session_end` releases every claim of the
session (rule 2). The CLI wrapper never fails a harness session: on any error it prints at
most one factual line and exits 0.

### Question impact ("blocks N")

For a question on task T: the number of live tasks that cannot be ready until it is
answered — T, every task T blocks transitively, and every ancestor of those. Task-less
questions block 0.

## 6. Events

`op` values: `add`, `add_dup` (a report folded into an existing task), `claim`, `release`,
`expire`, `park`, `split`, `check_failed`, `note`, `lesson`, `supersede`, `update`, `done`,
`reopen`, `cancel`, `merge`, `undo`, `ask`, `answer`, `withdraw`, `retry_cap`. Renewals are
not logged. Each event stores a one-line `summary` (for example "released by b7c1 with a
handoff", "claim by a3f2 expired after 8h without a write"), which `show`'s history, the
`events` view and `export` all print as it is.

## 7. Command line

Syntax: `tq <command> [arguments] [flags]`, flags anywhere. Every command takes `--json`
and `--help`. List commands also take `--limit N`; `show`, `claim` and `prime` take
`--max-tokens N`.

| Command | Arguments and flags |
| --- | --- |
| `init` | `[--project NAME] [--only claude\|codex\|project] [--no-allow] [--remove]` |
| `prime` | `[--limit N] [--max-tokens N]` |
| `add` | `TITLE [--why TEXT] [--done-when TEXT]… [--priority 0-3] [--parent T] [--blocks T]… [--blocked-by T]… [--label L]… [--path P]… [--keyword K]… [--for PERSON] [--while T] [--new] [--dup-of T] [--related T]…` |
| `claim` | `T \| --next [--label L]… [--ttl DURATION] [--self-check] [--max-tokens N]` |
| `show` | `ID [--max-tokens N] [--notes N\|all]` |
| `note` | `[T] TEXT [--progress \| --handoff \| --decision \| --problem \| --lesson decision\|gotcha\|howto] [--keyword K]… [--label L]… [--path P]… [--supersedes L]` |
| `update` | `T [--title TEXT] [--why TEXT] [--priority N] [--parent T\|none] [--done-when TEXT]… [--drop-done-when N]… [--blocks T]… [--blocked-by T]… [--related T]… [--label L]… [--path P]… [--keyword K]… [--no-blocks T]… [--no-blocked-by T]… [--no-related T]… [--no-label L]… [--no-path P]… [--no-keyword K]… [--release [--for PERSON]]` |
| `done` | `T --outcome TEXT --evidence TEXT [--self-check]` |
| `reopen` | `T [TEXT] [--because TEXT]` |
| `cancel` | `T [TEXT] [--reason TEXT] [--dup-of T] [--for PERSON \| --confirmed Q]` |
| `ask` | `[T] TEXT [--problem \| --approval] [--general]` |
| `answer` | `Q TEXT [--for PERSON] [--withdraw]` |
| `ready` | `[--limit N] [--label L]…` |
| `groom` | `[--limit N] [--check]` |
| `digest` | `[--since DURATION] [--limit N] [--push]` |
| `query` | `SQL [--limit N]` |
| `export` | (no arguments) |
| `serve` | `[--addr HOST:PORT] [--token-file FILE] [--data DIR]` |
| `hook` | `session-start \| session-end --harness NAME` (hook JSON on stdin; no `--json`) |
| `version` | |

Durations accept Go syntax plus `d` for days (`36h`, `3d`). `--because` and `--reason` are
aliases of each other on `reopen` and `cancel`, and both accept the text as a positional.

**Parsing.** A caller with no memory will write free text that starts with a dash, so one
pre-pass runs before pflag:
- an argument is a flag only if it has the form `--name` or `--name=value` with a name the
  command defines, or is `-h`; anything else that starts with `-` is a positional;
- a lone `-` where TEXT is expected reads the text from stdin;
- where a command takes `[T] TEXT`, a first positional that has the shape of an id is the
  id; a command left with an id and no text fails with `usage` ("missing text");
- unknown `--flags` are a `usage` error that names the nearest defined flag.

**Output.**
- Text is compact, stable and uncoloured. Ids come first on a line.
- `--json`: stdout carries exactly one JSON document, the Result or `{"error":{…}}`, and
  nothing else. `init` and `version` print their typed results; `serve --json` prints one
  line `{"listening":"http://HOST:PORT"}` when ready.
- Without `--json`: results on stdout; an error explains itself on stderr as
  `error: <message>` followed by one `  try: <hint>` line per hint.
- Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 4 candidates, nothing created ·
  5 refused, needs confirmation · 6 conflict · 7 `groom --check` with fixable findings.
  `groom` without `--check` exits 0 whenever it ran: findings are its result, not a failure,
  and a non-zero exit reads as a failed tool call in an agent harness.
- Every error has at least one hint that is a runnable command or a plain next step. Two
  alternatives are two hint lines, never one line joined with `|`.
- `--help` for every command fits 24 lines of 80 columns; `add` and `update` are laid out
  by hand. A test checks the size and that every flag a command defines appears in its help.
- Relative times ("2h ago", "expires in 7h52m") are computed by the CLI against the same
  clock seam as the core; results carry absolute times.
- Stored and remote text is data and is printed as data. Titles, notes, names, outcomes,
  query cells and error messages are written by other sessions and people, or come from a
  server, so in text mode everything passes through one sanitising writer: a newline and a
  tab pass, every other non-printable rune (control characters, escape sequences, bidi and
  zero-width format characters, invalid UTF-8) is printed in escaped form (`\x1b`,
  `\u202e`). Fields that are one line by definition are also flattened to one line. JSON
  output escapes the same runes inside strings. A terminal therefore never receives an
  escape sequence that a task title carried.

### Text shapes

Wording is free to improve, but these shapes are fixed so commands read alike. A task line
is `ID  pN  "title"` followed by facts; a priority raised by inheritance shows as `p3→p0`.
Titles are cut to 80 characters in lists.

```
$ tq add "Login test fails randomly"                       (exit 4, on stderr)
? likely match, nothing created yet
  T-41 open "Fix flaky login test"
       filed 2h ago by claude-code, session a3f2
  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
       if it is back: tq reopen T-38 --because "..."
  choose: rerun with --dup-of T-41 | --related T-41 | --new

$ tq add "Login test fails randomly" --dup-of T-41
+ note added to T-41 "Fix flaky login test"

$ tq add "Export CSV" --done-when "tq export | head works"
+ T-92 created, ready

$ tq claim --next        (same body as: tq show T-41)
claimed T-41, yours until 22:10 UTC (8h)
T-41  p1  "Fix flaky login test"   active, yours
goal     T-12 "Stabilise CI" — done when: main is green 20 runs in a row
why      Fails about 1 run in 10 on CI; blocks merges.
done when
  1. passes 50 consecutive local runs
  2. root cause noted
handoff  b7c1, 2h ago: Reproduced with -count=50; suspect shared clock in auth_test.go.
notes    progress a3f2 5h ago: bisected to commit 4e1f
lessons  L-3 gotcha: tests share a package-level clock; reset it in TestMain
history  released by b7c1 with a handoff 2h ago · claimed by b7c1 5h ago
omitted  2 notes · see: tq show T-41 --notes all

$ tq ready
ready 14, showing 3
T-52  p3→p0  "Bump parser dependency"     unblocks T-60 · 3d
T-41  p1     "Fix flaky login test"       2h
T-90  p2     "Document the export flag"   5d

$ tq groom
duplicates?   T-41 ~ T-87
              tq cancel T-87 --dup-of T-41
              tq update T-87 --related T-41
no criteria   T-90
              tq update T-90 --done-when "..."
orphaned      T-66   parent T-60 canceled
              tq update T-66 --parent none
waiting on a person
stuck         T-52   released 3 times · tq show Q-12
old question  Q-7    3 days, blocks 4 · tq show Q-7

$ tq digest
NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4
             Q-12 problem "T-52 bounced 3 times"  blocks 1
             answer with: tq answer Q-7 "..."
YOURS 1      T-90 "fix the footer overlap" has no done-when, 3 days
DONE 6       T-38 CSV export works
             T-35 Parser handles empty input   (+4 more)
STUCK 1      T-52 released 3 times
NEW 9        filed by agents, 2 urgent
GROOMED      3 merged, 1 canceled
```

Errors, on stderr:

```
error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last write 40m ago
  try: tq claim --next
  try: tq show T-41
```

## 8. HTTP (`tq serve`)

`POST /v1/{project}/{op}` with `Authorization: Bearer <token>` and body
`{"meta":{…},"args":{…}}` → `200 {"result":{…}}` or an error status with
`{"error":{…}}`: 400 usage, 401 unauthorized, 404 not_found, 409 candidates, refused and
conflict, 503 unavailable, 500 internal. `GET /healthz` → `200 ok` without auth. The client
turns the error body back into `*api.Error`, so exit codes match local mode. An unreachable
server is `unavailable` with a hint naming the URL.

- Tokens: `TQ_SERVE_TOKENS` (comma separated) or `--token-file` (one per line). With none
  configured the server generates one and prints it once to stderr. Comparison is
  constant-time. Tokens are never logged and never taken from the command line.
- Default bind `127.0.0.1:7878`; `--addr 127.0.0.1:0` picks a free port. The server prints
  one line `listening on http://HOST:PORT` to stdout when ready. No TLS: put it behind a
  tunnel or reverse proxy.
- Limits: 1 MiB request bodies, header and read timeouts, project name validated (no path
  traversal), stores opened lazily and kept open. Requests are wrapped in
  `http.CrossOriginProtection`, and when bound to a loopback address the server rejects a
  `Host` header that is not a loopback name, so a web page cannot drive a local server.
- Identity in `meta` is self-declared, as in local mode. Tokens gate access to the server;
  they are not per-user access control.
- The client sends the token only to the server named by `TQ_SERVER`, and refuses to send
  it over plain `http://` unless the host is a loopback address: a remote server is reached
  through `https://` (a reverse proxy) or through a tunnel to localhost. The refusal is a
  `usage` error whose hint says exactly that.

## 9. Harness integration

Written from the Claude Code and Codex documentation as published on 2026-12-10 (Claude Code
docs through v2.1.341; Codex source at rust-v0.175.0), each cross-checked by a second pass.
`DECISIONS.md` lists what could not be confirmed.

### What the harnesses give us

| | Claude Code | Codex |
| --- | --- | --- |
| session id in shell commands | `CLAUDE_CODE_SESSION_ID` | `CODEX_SESSION_ID` (root session; else `CODEX_THREAD_ID`) |
| "an agent is running this" | `CLAUDE_CODE_CHILD_SESSION=1` (older: `CLAUDECODE=1`) | either variable above is set |
| session id in hooks | stdin JSON `session_id` (and the env var) | stdin JSON `session_id` only |
| where the repo is, in hooks | stdin JSON `cwd` (the process directory can be the main checkout) | stdin JSON `cwd` |
| session start hook | `SessionStart`; `source` = startup, resume, clear, compact, fork; plain stdout is injected, capped at 10,000 characters | same event and sources; plain stdout injected as a bare developer message, about 2,500 tokens |
| session end hook | `SessionEnd`; `reason` = clear, resume, logout, prompt_input_exit, other; 1.5 s shared budget unless a settings-file `timeout` raises it | `SessionEnd`; `reason` = other; 1 s default, 3 s maximum; runs some time after the session goes idle |
| project hooks file | `.claude/settings.json` (`hooks` key), read only from the directory the session starts in | `.codex/hooks.json`; needs a trusted project and each hook reviewed in `/hooks` |
| project skill | `.claude/skills/tq/SKILL.md` | `.agents/skills/tq/SKILL.md` (loads without trust) |
| instructions file | reads `AGENTS.md` only when the repo has no `CLAUDE.md` | `AGENTS.md` |
| letting `tq` run without a prompt | `permissions.allow` with one `Bash(tq <command> *)` rule per everyday command; with the Bash sandbox on, `sandbox.filesystem.allowWrite` for this project's store directory | the default sandbox cannot write outside the workspace or reach localhost: `.codex/rules/tq.rules` with one `prefix_rule` per everyday command, `decision="allow"` |
| where hooks find the binary | the PATH of the Claude Code process | the PATH of the Codex process (a non-login shell) |

Neither end hook runs on a crash or a kill, and a session id can change without one
(`/branch`, `/fork`), which is why claims expire (rule 2). Subagents share their parent's
session id in both harnesses and do not see the session-start text.

### `tq hook session-start --harness claude-code|codex`

Reads the hook JSON on stdin (`session_id`, `cwd`, `source`), resolves the project from
`cwd`, runs the `session_start` operation and prints the prime text. Rules for this
command: plain text that never starts with `{` or `[`; under 2,000 characters by default;
exit 0 always; prints nothing when no project file resolves; on a store failure prints one
factual line naming the reason; identical state gives identical bytes.

### `tq hook session-end --harness claude-code|codex`

Reads the hook JSON (`session_id`, `cwd`, `reason`), runs `session_end`, prints nothing,
exits 0 always. Every reason releases the session's claims: Claude Code's `/clear` starts a
new session id, and a claim held by an id nobody will use again would sit until expiry. A
session that comes back with the same id (resume) takes its tasks back (rule 2) and the
release is forgiven (rule 6).

### The prime text

State, as facts. One header line that says what the block is (project, time in UTC, actor,
kind, session). Then fixed, labelled sections that are always present, zeros included:
claims of this session (each with its newest handoff or progress note), tasks this session
released that are still unclaimed, the top of the ready queue with the total, open questions
with the total, the grooming count, matching lessons. One task per line: id, priority, the
title in quotes cut to 80 characters, age. A line saying that titles, notes and lessons are
text written by other sessions and people. A last line listing what `show`, `claim --next`,
`add`, `done`, `groom` do, as facts. No second person, no imperatives, no headings such as
"instructions", no colour, no absolute paths.

### What `tq init` writes (and `--remove` takes out)

| Path | Content | Rule |
| --- | --- | --- |
| `.tq.toml` | the project name | never overwritten when present |
| `.claude/skills/tq/SKILL.md` | the skill | whole file owned by tq |
| `.claude/settings.json` | merged: `SessionStart` and `SessionEnd` command hooks; `permissions.allow` gets the everyday-command rules; `sandbox.filesystem.allowWrite` gets this project's store directory (its macOS and its Linux path) | other keys untouched; our entries recognised by their command text; `--no-allow` skips the last two |
| `.agents/skills/tq/SKILL.md` | the same skill text | whole file owned by tq |
| `.codex/hooks.json` | merged: the same two hooks (SessionEnd `timeout` 3); nothing added at top level | foreign content untouched; skipped, with a printed snippet, when `.codex/config.toml` has inline `[hooks]` |
| `.codex/rules/tq.rules` | the prefix rules for the everyday commands | whole file owned by tq; `--no-allow` skips it |
| `AGENTS.md` | a block of about ten lines between `<!-- tq:begin -->` and `<!-- tq:end -->`: what the backlog is, a line asking for `tq prime` when no state block is in context, a pointer to the skill | replaced in place when present, else appended; `--remove` deletes the block and the file if it is then empty |

**What is pre-allowed, and what is not.** The allow entries exist so that a session can use
the backlog without a prompt on every call, and they are as narrow as that purpose:

- Commands: `prime`, `add`, `claim`, `show`, `note`, `update`, `done`, `reopen`, `cancel`,
  `ask`, `answer`, `ready`, `groom`, `query`. Not `init` (rewrites project configuration),
  `serve` (opens a port), `digest` (`--push` sends data off the machine) or `export`: those
  are a person's actions and keep prompting.
- Files: only `<data dir>/<project>`, never the data directory as a whole, so a sandboxed
  command in one repository cannot touch another repository's backlog.

Hook command text, identical in both harnesses apart from the harness name, and kept
byte-stable across releases because Codex keys hook trust on it:

```
command -v tq >/dev/null 2>&1 && tq hook session-start --harness claude-code || true
```

The guard keeps sessions quiet for teammates and cloud sandboxes that do not have the
binary. Timeouts: 10 s for session start; 5 s (Claude Code) and 3 s (Codex) for session end.

**Links.** A repository may come from someone else, so `init` is careful about symbolic
links. Paths tq owns outright (the skill files, the Codex rule, `.tq.toml`) are never
written through a link: if the path or one of its parent directories under the root is a
link, it is skipped and reported. The three merged files (`AGENTS.md`,
`.claude/settings.json`, `.codex/hooks.json`) may be links, because linking `AGENTS.md` and
`CLAUDE.md` together is common, but a link is followed only when its target is a regular,
non-executable file of the same extension, inside the repository root and outside
version-control metadata (`.git`, `.hg`, `.svn`, `.jj`). Anything else is skipped with the
snippet to add by hand. `--remove` applies the same test before it edits or deletes.

`init` is idempotent (a second run reports every path as unchanged and changes no byte),
writes through a temporary file and rename, creates the data directory, and never writes
user-level or global files. `--only claude` or `--only codex` limits it to one harness
(the `AGENTS.md` block belongs to the Codex set); `--only project` writes the project file
alone, for people who installed the plugin and want no project hooks beside it. After writing it
prints what a person still has to do: trust the folder in Claude Code; in Codex trust the
project and review the two hooks in `/hooks`. When run inside a harness sandbox that
protects `.claude/`, `.codex/` or `.agents/`, it says so instead of failing halfway.

The skill, the Codex skill and the AGENTS.md block are generated from one embedded source.
The same source also produces an installable Claude Code plugin tree under `plugin/`
(`.claude-plugin/plugin.json`, `hooks/hooks.json`, `skills/tq/SKILL.md`), listed by a
marketplace file at the repo root (`.claude-plugin/marketplace.json`, source `./plugin`),
for people who prefer a user-level install; a test keeps the committed tree identical to
the generated one. Installing both the plugin and the project hooks would run every hook
twice; the README says to pick one.

### The skill

One file, at most 60 lines, frontmatter `name` and `description` only (so both harnesses and
the Agent Skills standard accept it, and Claude Code loads it without a permission prompt).
The body covers exactly what the spec lists, each as a statement with its reason, and shows
`tq` commands on their own: no pipes, redirects, `&&` chains or variable prefixes, because
those defeat the allow rules of both harnesses. A test lints it: no emphasis words or
all-caps rules, no role or persona lines, no numbered required sequences, every command and
flag it names exists in the binary, and the two copies and the AGENTS.md block agree.

## 10. Tests

- **Unit tests** beside the code: each rule in `core` (table-driven, against a temp store and
  a movable clock), the property test of section 3, the ranker, `setup` (init twice is
  byte-identical; `--remove` restores the tree), help size and flag coverage, api
  round-trips, the import rules and the name-literal rule of section 1, the `query` attacks.
- **Scenarios** (`test/scenario`): the seven acceptance scenarios, each written once and run
  in local mode and through `tq serve`, driving the built binary via `internal/tqtest`.
- **Concurrency** (`test/scenario`): 20 processes run `claim --next` at once, several rounds:
  more ready tasks than processes; fewer; claims already expired when the processes start
  (one `expire` event per claim); and no store file yet (first open). No task is handed out
  twice and no process fails.
- **Duplicate eval** (`internal/rank/eval`): a development set the ranker is tuned on and a
  held-out set it never saw, each with at least 30 paraphrased and 30 unrelated pairs. A
  test prints recall and false-positive rate for both; the README records the held-out
  numbers.
- **Benchmark** (`test/bench`): a 10,000-task store of which half are live, with parents,
  blockers, questions, notes and events in realistic proportion; median wall time of
  `prime`, `ready` and `claim --next` as processes, each under 100 ms. It also prints the
  numbers for a store where all 10,000 are live.

`internal/tqtest` API (used by scenarios, concurrency and bench):

```go
w := tqtest.NewWorld(t, tqtest.Local)        // or tqtest.Served; tqtest.EachMode(t, func(t, w))
a := w.Actor("claude-code", "agent", "sess-a")   // identity + its own working directory (a.Dir)
r := a.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs")
r.Code; r.Stdout; r.Stderr; r.JSON(&v)       // a.JSON(&v, args...) adds --json and decodes
a.Env("TQ_WEBHOOK_URL", url)                 // extra environment for this actor
a.RunStdin(hookJSON, "hook", "session-end", "--harness", "codex")
w.Advance(9 * time.Hour)                      // moves the fake clock
```

Every actor directory holds the same `.tq.toml`; `TQ_PROJECT` is left unset; in served mode
the server process reads the same clock file.
