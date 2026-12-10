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
internal/store    SQLite: open, migrate, transactions, the clock
internal/rank     Ranker interface + the lexical implementation (duplicates, lessons)
internal/core     the operations and the eight rules; Dispatch(op, meta, args JSON) -> result
internal/client   Client interface; Local (in-process core) and HTTP implementations
internal/server   `tq serve`: bearer auth, routing to core.Dispatch
internal/project  .tq.toml discovery, config and environment, data directory, identity
internal/setup    `tq init` / `--remove`: embedded skill, hooks and AGENTS.md templates
internal/cli      argument parsing, help, text and JSON rendering, exit codes
internal/tqtest   test harness: build the binary once, run it as an actor, both modes, fake clock
```

One code path for both modes:

```
cli command ── builds api.XArgs ──► client.Call(op, args, &result)
                                      ├─ Local: json ─► core.Dispatch ─► json      (same process)
                                      └─ HTTP:  json ─► POST /v1/{project}/{op} ─► server ─► core.Dispatch
cli renders text or --json from the typed result, identically in both modes
```

The local client marshals to JSON and back on purpose: whatever works locally is then
serialisable and works through `tq serve`. The core never formats text for a terminal and
never reads the environment, flags, the working directory or the wall clock directly.

Dependency rules (a test enforces the first):

- `api`, `store`, `rank`, `core` import nothing from `net/http` or `net`. Only `server`,
  `client` (HTTP) and the digest push in `cli` touch the network.
- `core` depends on `api`, `store`, `rank`. `cli` depends on `api`, `client`, `project`,
  `setup`, `brand` and never on `core` or `store` directly (the local client owns that).
- Third-party modules: `modernc.org/sqlite` (driver), `github.com/spf13/pflag` (flags after
  positional arguments), `github.com/BurntSushi/toml` (`.tq.toml`). Nothing else without a
  line in `DECISIONS.md`.

The name: `brand.Name = "tq"` is the single constant. The environment prefix (`TQ_`), the
project file (`.tq.toml`), the data directory, the skill name and the marker comments all
derive from it. Nothing else may spell the name as a literal except the module path, the
`cmd/tq` directory, documentation and test expectations.

## 2. Project, store and identity

**Project file.** `.tq.toml` at the repo root, committed:

```toml
project = "myrepo"            # names the backlog; every clone and worktree resolves to it
# server = "https://tq.example.com"   # optional: use a tq server instead of the local store
# claim_ttl = "8h"                    # optional
```

Resolution: `TQ_PROJECT` if set, else walk up from the working directory to the nearest
`.tq.toml`. No project found is a `not_found` error whose hint is `tq init`.
Project names match `^[a-z0-9][a-z0-9._-]{0,63}$`.

**Store.** One SQLite file per project: `<data dir>/<project>.db`. The data directory is
`TQ_DATA_DIR`, else `~/Library/Application Support/tq` on macOS, else
`${XDG_DATA_HOME:-~/.local/share}/tq`. It is outside every working tree. The store is
created on first use. Connection settings: WAL, `busy_timeout` 10 s, `foreign_keys` on,
`synchronous` NORMAL; write transactions are `BEGIN IMMEDIATE`; one connection per process.
Schema creation and migration run inside one immediate transaction keyed on
`PRAGMA user_version`, so twenty processes opening a fresh store at once is safe.

**Server.** When `TQ_SERVER` or `server` in `.tq.toml` is set, the CLI uses the HTTP client
with the bearer token from `TQ_TOKEN`. Otherwise it uses the local client.

**Identity** (`api.Meta`), resolved by `internal/project` from the environment:

| Field | Order of resolution |
| --- | --- |
| actor | `TQ_ACTOR`, else the harness name when one is detected (`claude-code`, `codex`), else the OS user name |
| kind | `TQ_ACTOR_KIND` (`person` or `agent`), else `agent` when a harness is detected, else `person` |
| session | `TQ_SESSION`, else the harness's own session id (section 9), else `wt-` + 8 hex of sha256(actor, project root path) |

The last fallback gives one stable identity per actor and working tree, which is the best
available when a harness exposes no session id: commands in one checkout agree on who they
are, and a later session there resumes the earlier one's claims.

**Clock.** The core takes "now" from `store.Clock`. Production uses the system clock. When
`TQ_TEST_CLOCK_FILE` names a file, the clock reads unix seconds from it on every call; the
test harness advances time by rewriting the file, and it works the same for CLI processes
and for a `tq serve` process. This is a test seam, documented as such.

## 3. Data model

See `schema.sql` for columns. The points that are not obvious from it:

- **Criteria** are rows (`criterion`), not a text blob, because rule 1 and grooming test for
  their presence.
- **Tags** are `label` (routing), `path` (files or areas), `keyword` (synonyms the filer
  adds) and `alias` (the title of a report merged into this task, kept so the next
  paraphrase still matches).
- **Notes** are append-only. Kinds: progress, handoff, decision, problem, lesson. A lesson is
  a note of kind `lesson` with a `lesson_kind` (decision, gotcha, howto), its own tags and an
  `L-n` id; it may stand without a task. Lessons are superseded (`superseded_by`), never edited.
- **Filed by a person** means `origin_kind = 'person'` or `origin_for` is set (an agent filing
  on a person's behalf). Rule 7 guards these.
- **Events** record every change with actor, kind, session and time. `data` is a JSON object.
  For `cancel` and `merge` it holds exactly what `reopen` needs to undo them.
- **Search rows**: after any change to a task's title, why or tags the core rewrites that
  task's row in `task_search` (`tags` column = keywords, aliases, labels and paths joined by
  spaces). Lessons likewise in `lesson_search`.
- **Ids**: `T-41`, `Q-7`, `L-3`. `AUTOINCREMENT`, never reused. Commands accept `T-41`,
  `t-41`, `T41` and, where the kind is known, `41`.

### Derived state

Never stored; computed by the `tasks` view. In order of precedence for an open task:
`stuck` (open retry-cap problem) → `waiting` (any open question) → `blocked` (a blocker not
closed) → `goal` (children not closed) → `no-criteria` → `ready`. Closed means done or
canceled. Every command begins with the sweep (rule 2), so a stored `active` always means
claimed and unexpired, and the views need no notion of "now".

## 4. The eight rules, exactly

**1. Ready.** `state = 'ready'` as above: open, has at least one criterion, no blocker that is
open or active, no open question, no child that is open or active, unclaimed.

**2. Claims.**
- `claim` runs in one immediate transaction: check, then set `status='active'`,
  `claim_session`, `claim_actor`, `claimed_at`, `claim_ttl`, `claim_expires = now + ttl`.
- Default TTL: **8 hours** (`--ttl`, `TQ_CLAIM_TTL`, `claim_ttl` in `.tq.toml`; the client
  resolves these and sends seconds). Reason in `DECISIONS.md`.
- Renewal: every write operation by a session sets `claim_expires = now + claim_ttl` on all
  tasks that session holds. The session-start hook does the same.
- Sweep: at the start of every operation, if any `claim_expires < now` exists, one immediate
  transaction releases each such task: status open, claim cleared, event `expire` whose
  summary says why ("claim by session a3 expired after 8h without a write"), bounce counted
  (rule 6). The sweep is attributed to actor `tq`, kind `agent`, session of the old holder.
- Release (`update --release`, `note --handoff`, session end): status open, claim cleared,
  event `release` with `reason` in data: `handoff`, `released`, `session_end`.
  A release without a handoff note from the holder since `claimed_at` also appends an
  automatic handoff note: "released without a handoff note" or, at session end,
  "ended without handoff".
- Only the holder releases. Another agent is refused with `conflict`; a person may release
  anyone's claim (logged with `admin: true`).
- Parking (`ask` on a task you hold) clears the claim with event `park`. It is not a bounce.

**3. Order.** The `ready` view: `effective_priority`, then `created_at`, then `id`.
Effective priority is the minimum of the task's own priority and the priority of every live
(open or active) task that waits on it: its ancestors and the tasks it blocks, transitively
and in any mix. `claim --next` takes the first row that passes the independent-check filter.

**4. Unblocking.** Nothing to do: state is derived. A canceled blocker frees its dependents
as a done one does. A merge moves the duplicate's outgoing `blocks` links to the survivor.

**5. Independent check.** A task that has children is a goal. Claiming or closing a goal is
its completion check. Let W be the set of sessions that ran `done` on any descendant of the
goal (`closed_by` of descendants with status done).
- `claim T` and `done T` by a session in W are refused (`refused`) unless `--self-check`.
- `claim --next` skips such goals and reports their ids in `Skipped`.
- The `claim` and `done` events record `check: "independent"` or `check: "self"`.
- A failed check is the checker reopening a child (`reopen`) or adding a child (`add
  --parent`) while holding the goal: the goal's claim is released with event `check_failed`
  (data: the failure text), which counts as a bounce on the goal. Releasing the goal
  unclosed also counts, as any release does.

**6. Retry cap.** Bounce events on a task are `release`, `expire`, `reopen` and
`check_failed`. When the number of bounce events since the last answered retry-cap question
for that task (or since creation) reaches **3** and no retry-cap question is open, the tool
creates a question (kind problem, source `retry_cap`, asked by actor `tq`) whose text names
the counts and the last reason, e.g. `T-52 bounced 3 times (released 2, reopened 1). Last:
"…". Rewrite it, split it, cancel it, or say how to proceed.` The open question makes the
task `stuck` until a person answers. Answering resets the count.

**7. Reversible grooming.**
- `cancel T --reason "…"`: status canceled, claim cleared, `closed_at`, event `cancel` with
  the prior status and claim in data. Refused with `conflict` when another session holds it
  (a person may override).
- `cancel T --dup-of S` (merge): as cancel, plus `dup_of = S`; S gains an alias tag with T's
  title, T's keywords, labels and paths it lacks, T's outgoing `blocks` links, T's children
  (reparented), and an automatic progress note "merged T-87: <title> — <why>". Event `merge`
  records every row added or changed. S may be open, active or done; not canceled; not T.
- `reopen T` on a canceled task undoes it from that event: status and links restored, added
  tags and moved children put back where they still are as the merge left them; a note on S
  says the merge was undone. Event `undo`.
- Guard: when the actor is an agent and the task was filed by a person, `cancel` (with or
  without `--dup-of`) is refused (`refused`) unless `--for <person>` or `--confirmed Q-n`,
  where Q-n is an answered, not withdrawn question that is task-less or attached to T or S.
  Both are recorded on the event. A person acting directly needs neither. Hints tell the
  agent how to ask: `tq ask T-5 --approval "Cancel T-5 as a duplicate of T-41?"`.

**8. Duplicates.** Before creating, `add` asks the ranker for candidates among open and
active tasks and tasks closed in the last 30 days, plus siblings (same parent) and tasks
sharing a path. If any candidate is strong and none of `--new`, `--dup-of`, `--related` is
given, nothing is created and the error is `candidates` (exit 4), listing up to 3 with
status, filing time and session, and for closed ones the outcome and a `reopen` hint.
- `--dup-of S`: nothing is created; S gets a progress note with the report (title, why,
  who) and an alias tag with the title; if S is done the hints include
  `tq reopen S --because "…"`.
- `--related S`: created and linked `related`.
- `--new`: created; each strong candidate is recorded in `suspect` so grooming can report
  the pair until it is merged, linked related, or one of the two closes.

## 5. Operations

Arguments and results are the structs in `api.go`. Behaviour beyond the rules above:

**add** — title required, one line. Infers `origin_task` from `While`, else from the one task
the session holds (the most recently claimed if several). Validates links exist and would
not create a cycle (parent chain; blocks graph). A task added under a goal the session holds
is a failed check (rule 5). Hints mention missing criteria ("not ready until it has
done-when criteria").

**claim** — `Task` xor `Next`. Explicit claim of a task that is not ready fails with
`conflict` and says why and what to do (blocker id, question id, missing criteria, open
children, holder and expiry). Same session again: `Already`, renews, nothing else changes.
Returns the brief (same as `show`). `Next` with nothing to hand out: `Claimed=false`, no
error, `Queue` counts.

**show** — `T-n` returns a `Brief`; `Q-n` a question; `L-n` a lesson. The brief is cut to
`MaxTokens` (default 1500; 1 token ≈ 4 characters of the rendered text) by dropping, in
order: history beyond 3, lessons beyond 3, notes beyond the latest handoff plus the 3
newest, then long note bodies (truncated with "…"), and counts what was dropped in `Omitted`.
Lessons: unsuperseded, ranked by the ranker against the task (shared paths and labels first,
then keyword and text overlap), at most 3.

**note** — default kind progress. `Task` empty means the one task this session holds
(`usage` error listing them if there are several or none; lessons need no task). Kind handoff
releases the caller's claim in the same transaction (rule 2). Lessons take `LessonKind`,
tags, and `Supersedes L-n` (sets `superseded_by` on the old one; error if already superseded).

**update** — edits fields, criteria, links and tags as named in `UpdateArgs`; refuses cycles;
`Parent "none"` clears. `Release` as rule 2. Anyone may update; the event records who.
Changing title, why or tags rewrites the search row.

**done** — `Outcome` (one line, required) and `Evidence` (required). Allowed on a task the
session holds, or on an open unclaimed task (a direct close; logged as such). Held by another
session: `conflict`. Open or active children: `conflict` listing them. Goals: rule 5. Open
questions on the task are closed with resolution `closed`. `NowReady` lists tasks this made
ready (dependents, the parent goal). Same session repeating `done` on a task it closed:
`Already`, nothing changes. A different session on a done task: `conflict` with the outcome.

**reopen** — done → open: `Because` required; appends a problem note with it; clears
outcome, evidence, `closed_at`, `closed_by` (the event keeps them); bounce (rule 6); failed
check when the caller holds the parent goal (rule 5). canceled → open: undo (rule 7).
Already open: `Already`.

**cancel** — rule 7. `Reason` or `DupOf` required. Already canceled: `Already`. `Orphans`
lists open children left behind; `Undo` is the command that reverses it.

**ask** — creates a question. With `Task`: the task becomes `waiting`; if the caller holds
it, the claim is parked. Kinds: question (default), problem, approval.

**answer** — sets the answer. An agent needs `For` (the person whose answer it relays) or
`Withdraw` (the question is moot; refused for retry-cap questions). A person needs neither.
Already answered: `conflict` showing the existing answer, unless the text is identical
(`Already`). Returns the parked task with its new state.

**ready** — the ready view, `Limit` default 10, optional label filter (any of).

**groom** — findings, most actionable first, `Limit` default 20:

| Kind | Condition | Suggested commands |
| --- | --- | --- |
| duplicates | a `suspect` pair, both live, not linked related | `tq cancel B --dup-of A` · `tq update B --related A` |
| no-criteria | open task with no criterion | `tq update T --done-when "…"` |
| stuck | state stuck | `tq show T` · `tq answer Q "…" --for <person>` |
| orphaned | live task whose parent is canceled | `tq update T --parent none` · `tq cancel T --reason "…"` |
| old-question | open question older than 3 days (not retry-cap) | `tq answer Q "…" --for <person>` |

The command exits 7 when there are findings and 0 when there are none.

**digest** — window `SinceSeconds` (default 24 h) ending now. `NeedsYou`: all open questions,
most blocking first (current state, not windowed). `Done`: tasks closed as done in the
window, newest first, with outcomes. `Stuck`: current. `NewByAgents`: tasks created in the
window with origin kind agent and no `--for`; `NewUrgent` of those have priority 0.
`Merged` / `Canceled`: merge and cancel events in the window not since undone. The CLI
renders the text; `--push` POSTs `{"project","since","until","text","digest":{…}}` as JSON to
`TQ_WEBHOOK_URL` (or `digest_webhook` in `.tq.toml`) from the client side.

**prime** — claims of this session with the latest handoff or progress note; top of the
ready queue (default 5); open questions (default 3, most blocking first) and their count;
grooming count; up to 3 lessons matching the claimed tasks; queue counts. Default budget
600 tokens.

**query** — runs on a separate read-only connection (`mode=ro`, `query_only`), 5 s timeout,
`Limit` default 50 rows (`Truncated` when cut). Any write fails in the engine.

**export** — everything, as `ExportResult`.

**session_start / session_end** — the hooks (section 9). `session_end` releases every claim
of the session (rule 2). Neither ever fails a harness session: the CLI wrapper prints nothing
and exits 0 on any error.

**info** — project name, schema version, task count, binary version.

### Question impact ("blocks N")

For a question on task T: the number of live tasks that cannot be ready until it is
answered — T, every task T blocks transitively, and every ancestor of those. Task-less
questions block 0.

## 6. Events

`op` values: `add`, `add_dup` (report folded into an existing task), `claim`, `release`,
`expire`, `park`, `note`, `lesson`, `supersede`, `update`, `done`, `reopen`, `cancel`,
`merge`, `undo`, `ask`, `answer`, `withdraw`, `question_closed`, `retry_cap`,
`check_failed`, `renew` is **not** logged (too noisy), `digest_push`. Each event carries a
readable `summary` computed when it is read, from `op` and `data`, by one function in core
so that `show`'s history, `export` and the `events` view agree.

## 7. Command line

Syntax: `tq <command> [arguments] [flags]`, flags anywhere. Global flags on every command:
`--json`, `--help`. List commands also take `--limit N`; `show`, `claim`, `prime`, `digest`
take `--max-tokens N`.

| Command | Arguments and flags |
| --- | --- |
| `init` | `[--project NAME] [--server URL] [--only claude\|codex] [--no-allow] [--remove]` |
| `prime` | `[--limit N] [--max-tokens N]` |
| `add` | `TITLE [--why TEXT] [--done-when TEXT]… [--priority 0-3] [--parent T] [--blocks T]… [--blocked-by T]… [--label L]… [--path P]… [--keyword K]… [--for PERSON] [--while T] [--new \| --dup-of T \| --related T…]` |
| `claim` | `T \| --next [--label L]… [--ttl DURATION] [--self-check] [--max-tokens N]` |
| `show` | `ID [--max-tokens N] [--notes N\|all]` |
| `note` | `[T] TEXT [--progress \| --handoff \| --decision \| --problem \| --lesson decision\|gotcha\|howto] [--keyword K]… [--label L]… [--path P]… [--supersedes L]` |
| `update` | `T [--title TEXT] [--why TEXT] [--priority N] [--parent T\|none] [--done-when TEXT]… [--drop-done-when N]… [--blocks T]… [--blocked-by T]… [--related T]… [--label L]… [--path P]… [--keyword K]… [--no-blocks T]… [--no-blocked-by T]… [--no-related T]… [--no-label L]… [--no-path P]… [--no-keyword K]… [--release]` |
| `done` | `T --outcome TEXT --evidence TEXT [--self-check]` |
| `reopen` | `T [--because TEXT]` |
| `cancel` | `T (--reason TEXT \| --dup-of T) [--for PERSON \| --confirmed Q]` |
| `ask` | `[T] TEXT [--problem \| --approval]` |
| `answer` | `Q TEXT [--for PERSON] [--withdraw]` |
| `ready` | `[--limit N] [--label L]…` |
| `groom` | `[--limit N]` |
| `digest` | `[--since DURATION] [--limit N] [--push]` |
| `query` | `SQL [--limit N]` |
| `export` | (no arguments) |
| `serve` | `[--addr HOST:PORT] [--token T]… [--token-file FILE] [--data DIR]` |
| `hook` | `session-start \| session-end` (reads the harness's hook JSON on stdin) |
| `version` | |

Durations accept Go syntax plus `d` for days (`36h`, `3d`).

**Output.**
- Text is compact, stable and uncoloured. Ids come first on a line so they can be cut.
- `--json`: stdout carries exactly one JSON document, the operation's Result or
  `{"error":{…}}`, and nothing else.
- Without `--json`: results on stdout; any non-zero outcome explains itself on stderr as
  `error: <message>` followed by one `  try: <hint>` line per hint. Candidates (exit 4) are
  listed in the shape of the spec's transcript.
- Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 4 candidates, nothing created ·
  5 refused, needs confirmation · 6 conflict · 7 groom findings.
- Every error has at least one hint that is a runnable command or a plain next step.
- `--help` for every command fits 24 lines of 80 columns. A test checks it.
- Relative times in text ("2h ago", "expires in 7h52m") are computed against the same clock
  as the core (the result carries absolute times; the CLI uses the clock seam).

## 8. HTTP (`tq serve`)

`POST /v1/{project}/{op}` with `Authorization: Bearer <token>` and body
`{"meta":{…},"args":{…}}` → `200 {"result":{…}}` or an error status with
`{"error":{…}}`: 400 usage, 401 unauthorized, 404 not_found, 409 candidates, refused and
conflict, 503 unavailable, 500 internal. `GET /healthz` → `200 ok` without auth. The client
turns the error body back into `*api.Error`, so exit codes match local mode.

- Tokens: `--token` (repeatable), `--token-file` (one per line), or `TQ_SERVE_TOKENS`
  (comma separated). With none configured the server generates one and prints it once.
  Comparison is constant-time. Tokens are never logged.
- Default bind `127.0.0.1:7878`; `--addr 127.0.0.1:0` picks a free port. The server prints
  one line `listening on http://HOST:PORT` to stdout when ready. No TLS: put it behind a
  tunnel or reverse proxy.
- Limits: 1 MiB request bodies, header and read timeouts, project name validated (no path
  traversal), stores opened lazily and kept open, one write connection per store.
- Identity in `meta` is self-declared, as in local mode. Tokens gate access to the server;
  they are not per-user access control.

## 9. Harness integration

Written from the Claude Code and Codex documentation as published on 2026-12-10 (Claude Code
docs through v2.1.341; Codex source at rust-v0.175.0). `DECISIONS.md` lists the sources and
what could not be confirmed.

### What the harnesses give us

| | Claude Code | Codex |
| --- | --- | --- |
| session id in shell commands | `CLAUDE_CODE_SESSION_ID` | `CODEX_SESSION_ID` (root session; else `CODEX_THREAD_ID`) |
| "an agent is running this" | `CLAUDE_CODE_CHILD_SESSION=1` (older: `CLAUDECODE=1` with a session id) | either variable above is set |
| session id in hooks | stdin JSON `session_id` (and the env var) | stdin JSON `session_id` only |
| session start hook | `SessionStart`; stdin `source` = startup, resume, clear, compact, fork; plain stdout is injected, capped at 10,000 characters | same event and sources; plain stdout injected as a bare developer message, about 2,500 tokens |
| session end hook | `SessionEnd`; `reason` = clear, resume, logout, prompt_input_exit, other; 1.5 s shared budget unless a settings-file `timeout` raises it; best effort | `SessionEnd`; `reason` = other; 1 s default, 3 s maximum; best effort |
| project hooks file | `.claude/settings.json` (`hooks` key), read only from the directory the session starts in | `.codex/hooks.json`; needs a trusted project and each hook reviewed in `/hooks` |
| project skill | `.claude/skills/tq/SKILL.md` | `.agents/skills/tq/SKILL.md` |
| instructions file | reads `AGENTS.md` only when the repo has no `CLAUDE.md` | `AGENTS.md` |
| letting `tq` run freely | `permissions.allow: ["Bash(tq *)"]`; with the Bash sandbox on, `sandbox.filesystem.allowWrite` for the data directory | default sandbox cannot write outside the workspace or reach localhost: `.codex/rules/tq.rules` with `prefix_rule(pattern=["tq"], decision="allow")` |

Neither end hook runs on a crash or a kill, which is why claims expire (rule 2).

### Identity

`internal/project` resolves `api.Meta` in this order (first match wins per field):

1. `TQ_ACTOR`, `TQ_ACTOR_KIND`, `TQ_SESSION` when set.
2. Claude Code: `CLAUDE_CODE_CHILD_SESSION=1`, or `CLAUDECODE=1` together with
   `CLAUDE_CODE_SESSION_ID` → actor `claude-code`, kind agent, session `CLAUDE_CODE_SESSION_ID`.
3. Codex: `CODEX_SESSION_ID` or `CODEX_THREAD_ID` set → actor `codex`, kind agent, session that value.
4. Otherwise: actor = OS user, kind person, session = the working-tree fallback of section 2.

`tq hook … --harness NAME` overrides 2–4 with the harness name and the `session_id` from
stdin, because hook processes do not reliably carry the variables above.

### `tq hook session-start --harness claude-code|codex`

Reads the hook JSON on stdin (`session_id`, `cwd`, `source`), resolves the project from
`cwd`, runs the `session_start` operation (renews this session's claims, returns the prime
data) and prints the prime text. Rules for this command: plain text that never starts with
`{` or `[`; under 2,000 characters by default; exit 0 always; prints nothing when no project
file resolves; on a store failure prints one factual line naming the reason; never `--json`.

### `tq hook session-end --harness claude-code|codex`

Reads the hook JSON (`session_id`, `reason`), runs `session_end`, prints nothing, exits 0
always. Every reason releases the session's claims: the session id changes on Claude Code's
`/clear`, and a claim held by an id nobody will use again would sit until expiry.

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
| `.tq.toml` | `project = "<dir>-<4 hex>"` unless `--project` | never overwritten when present |
| `.claude/skills/tq/SKILL.md` | the skill | whole file owned by tq |
| `.claude/settings.json` | merged: `SessionStart` and `SessionEnd` command hooks; `permissions.allow` gets `Bash(tq *)`; `sandbox.filesystem.allowWrite` gets both data directories | other keys untouched; our entries recognised by their command text; `--no-allow` skips the last two |
| `.agents/skills/tq/SKILL.md` | the same skill text | whole file owned by tq |
| `.codex/hooks.json` | merged: the same two hooks (SessionEnd `timeout` 3) | skipped, with a printed snippet, when `.codex/config.toml` has inline `[hooks]` |
| `.codex/rules/tq.rules` | the prefix rule above | whole file owned by tq; `--no-allow` skips it |
| `AGENTS.md` | a block of about ten lines between `<!-- tq:begin -->` and `<!-- tq:end -->`: what the backlog is, a line asking for `tq prime` when no state block is in context, a pointer to the skill | replaced in place when present, else appended; `--remove` deletes the block and the file if it is then empty |

Hook command text, identical in both harnesses apart from the harness name, and kept
byte-stable across releases because Codex keys hook trust on it:

```
command -v tq >/dev/null 2>&1 && tq hook session-start --harness claude-code || true
```

The guard keeps sessions quiet for teammates and cloud sandboxes that do not have the binary.

`init` is idempotent (a second run reports every path as unchanged and changes no byte),
writes through a temporary file and rename, and never writes user-level or global files.
`--only claude` or `--only codex` limits it. After writing it prints what a person still has
to do: trust the folder in Claude Code; in Codex trust the project and review the two hooks
in `/hooks`. When run inside a harness sandbox that protects `.claude/`, `.codex/` or
`.agents/`, it says so instead of failing halfway.

The skill, the Codex skill and the AGENTS.md block are generated from one embedded source.
The same source also produces an installable Claude Code plugin tree under `plugin/`
(`.claude-plugin/plugin.json`, `hooks/hooks.json`, `skills/tq/SKILL.md`) for people who
prefer a user-level install; a test keeps the committed tree identical to the generated one.

### The skill

One file, at most 60 lines, frontmatter `name` and `description` only (so both harnesses and
the Agent Skills standard accept it, and Claude Code loads it without a permission prompt).
The body covers exactly what the spec lists, each as a statement with its reason. A test
lints it: no emphasis words or all-caps rules, no role or persona lines, no numbered
required sequences, every command and flag it names exists in the binary, and the two
copies and the AGENTS.md block agree.

## 10. Tests

- **Unit tests** beside the code: each rule in `core` (table-driven, against a temp store and
  a fake clock), the ranker, `setup` (init twice is byte-identical; `--remove` restores the
  tree), help size, api round-trips, the import rule above.
- **Scenarios** (`test/scenario`): the seven acceptance scenarios, each written once and run
  in local mode and through `tq serve`, driving the built binary via `internal/tqtest`.
- **Concurrency** (`test/scenario`): 20 processes run `claim --next` at once, several rounds,
  with more and with fewer ready tasks than processes; no task is handed out twice.
- **Duplicate eval** (`internal/rank/eval`): fixtures of paraphrased and unrelated pairs; a
  test prints recall and false-positive rate for a development set and a held-out set.
- **Benchmark** (`test/bench`): a 10,000-task store; median wall time of `prime`, `ready` and
  `claim --next` as processes, each under 100 ms.

`internal/tqtest` API (used by scenarios, concurrency and bench):

```go
w := tqtest.NewWorld(t, tqtest.Local)        // or tqtest.Served; tqtest.EachMode(t, func(t, w))
a := w.Actor("claude-code", "agent", "sess-a")   // identity + its own working directory
r := a.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs")
r.Code; r.Stdout; r.Stderr; r.JSON(&v)       // a.JSON(&v, args...) adds --json and decodes
w.Advance(9 * time.Hour)                      // moves the fake clock
```
