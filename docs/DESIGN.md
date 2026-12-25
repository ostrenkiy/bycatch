# Bycatch design

How Bycatch is built: the architecture, the data model, the exact meaning of each rule and each
command. Sections 1 to 10 describe the tracker (v1) and what the loop shares with it; section
11 describes the loop. For the tracker `docs/SPEC.md` says what the product must do and wins any
conflict; `DECISIONS.md` lists where this design departs from it and why. The code contract
lives in two files that this document explains rather than repeats:

- `internal/api/api.go` — every operation's arguments and result, the error classes and exit codes
- `internal/store/schema.sql` — tables, indexes and the documented views

## 1. Shape

```
cmd/bycatch            main: calls cli.Main
internal/brand    the product name, in one constant, and every name derived from it
internal/api      the contract: op names, Args/Result types, Error, exit codes, id formatting
internal/clock    the one place the program asks what time it is (system, file-backed for tests)
internal/store    SQLite: open, migrate, transactions, the read-only query connection and its limits
internal/rank     Ranker interface + the lexical implementation (duplicates, lessons)
internal/rank/eval  the duplicate eval: fixtures, the pair protocol and the replay
internal/core     the operations and the eight rules; Hub.Dispatch(ctx, project, op, meta, args)
internal/client   Client interface; Local (in-process core) and HTTP implementations
internal/server   `bycatch serve`: bearer auth, routing to Hub.Dispatch
internal/limit    how often an address or an account may ask, for both servers; nothing is kept on the disk
internal/account  who may use a server with several people: accounts, invitations, keys, one SQLite file;
                  web below it is the sign-in, the account page, and OAuth for chat apps
internal/connector  the three tools of a chat app over MCP, at /mcp of that server (section 8)
internal/service  `bycatch serve --accounts`: a space of inboxes for each account, its limits, the trial of an update
internal/project  .bycatch.toml discovery, configuration and environment, data directory, identity,
                  the record of attached repositories
internal/setup    `bycatch init` / `--remove`: embedded skills, hooks and AGENTS.md templates
internal/buffer   the loop: the buffer contract and its SQLite file (section 11)
internal/inbox    the buffer contract over a connection: a server's side and a client's (section 8)
internal/rules    the loop: reads the rules file, holds the preset of kinds
internal/home     the loop: the contract for homes; markdown below it is the adapter, and run
                  starts the browser for a sign-in and another copy of Bycatch for its version
internal/loop     the loop: what happens to a leftover, behind the command line
internal/homes    the loop: the one list of homes, with what each offers and its adapter
internal/advise   the loop: what a kind needs, what a project uses, and the advice of `init`
internal/health   `bycatch health`: the rules and the score; an adapter for each store below it
internal/cli      argument parsing, help, the sanitising writer, text and JSON rendering, exit codes
internal/seed     writes a realistic backlog of any size straight into a store (bench, tests)
internal/bintest  test harness: build the binary once, run it as an actor, both modes, fake clock
```

One code path for both modes of the tracker:

```
cli command ── builds api.XArgs ──► client.Call(ctx, op, args, &result)
                                      ├─ Local: json ─► Hub.Dispatch ─► json        (same process)
                                      └─ HTTP:  json ─► POST /v1/{project}/{op} ─► server ─► Hub.Dispatch
cli renders text or --json from the typed result, identically in both modes
```

The local client marshals to JSON and back on purpose: whatever works locally is then
serialisable and works through `bycatch serve`. It also holds requests to the server's 1 MiB
body limit, so a request accepted locally is never refused by a server. The core never
formats text for a terminal and never reads the environment, flags, the working directory
or the wall clock directly.

Dependency rules (tests enforce each):

- No package of this module among `api`, `store`, `rank`, `core`, `seed`, `setup`, `project`,
  `health`, `account`, `buffer`, `rules`, `loop`, `picture`, `advise`, `homes`, `home` and
  `home/markdown` imports `net`, `net/http` or `os/exec`, and `net/http` is in none of their
  import closures. The SQLite driver links `net` and `os/exec` into `store` (and so into what
  uses it) through its C runtime; that is the driver's own code. Only `server`, `service`, `account/web`, `connector`, `limit`, `client` (HTTP)
  and the digest push in `cli` touch the network. One package of the binary starts a process,
  `home/run`, and only `cli` imports it: it opens the browser when a person signs in to a
  server, and `check` asks another installed copy of Bycatch for its version. No adapter gets a
  program or the network. Outside the binary `bintest` and the corpus runner
  start processes.
- `core` imports `api`, `store`, `rank`, `clock`, `brand`. `cli` imports `api`, `client`,
  `project`, `setup`, `server` and `service` (for `serve`), `clock`, `brand`, and for the loop and the health
  check `loop`, `buffer`, `rules`, `homes`, `advise`, `home` with `run` and `watch`, `picture`, and `health`; it never imports `core`
  or `store`: the local client owns those, and gives `version` the schema version.
- Third-party modules: `modernc.org/sqlite` (driver), `github.com/spf13/pflag` (flags after
  positional arguments), `golang.org/x/image` (shapes and letters of `picture`), `github.com/BurntSushi/toml` (`.bycatch.toml`, read by `project` under a
  4 KiB cap, and `.bycatch.rules.toml`, read by `rules` under one of 8 KiB, and the settings of `service`), and `golang.org/x/sys`
  (terminal detection). `setup` reads TOML with a linear reader of its own and uses the
  library only in its tests, because the library's cost grows faster than the input on hostile
  files. Nothing else without a line in `DECISIONS.md`.
- The name: `brand.Name = "bycatch"` is the single constant. The environment prefix (`BYCATCH_`), the
  project file (`.bycatch.toml`), the data directory, the store file, the skill name and the
  marker comments derive from it. Commands shown to users in hints and suggestions are
  built with `brand.Name`. A test fails when a non-test Go file outside `internal/brand`
  contains the name as a word inside a string literal; embedded templates use a placeholder.
  `brand.Title` is the name in a sentence.
- The former name: `brand.Former = "tq"`, up to v0.4.0. What was set up under it is used where it is, as
  long as nothing under the name of today takes its place (`brand.Settled`): the project file, the rules
  file, the data directory, the store file and the mark. A variable `TQ_X` counts where `BYCATCH_X` is not
  set at all; an empty `BYCATCH_X` is set. No command moves the data, because the former program may still
  run beside this one. `init` brings a repository over: the project file and the rules file get their new
  names with their settings unchanged, and the skill, the hooks, the allow rules, the Codex rules and the
  block are replaced. The sandbox paths of the former data directory stay until `--remove`.

## 2. Project, store and identity

**Project file.** `.bycatch.toml` at the repo root, committed:

```toml
project = "myrepo-3fa9"       # names the backlog; every clone and worktree resolves to it
# claim_ttl = "8h"            # optional
```

`init` writes `project = "<directory name>-<4 random hex digits>"` unless `--project NAME`
is given, so two unrelated repos with the same directory name do not share a backlog.
Project names match `^[a-z0-9][a-z0-9._-]{0,63}$`. The file has two keys, `project` and
`claim_ttl`, case-sensitive and quoted; any other key is a `usage` error, and a `server` or
webhook key gets a hint naming the variable to set instead. It is read only as a regular
file of at most 4 KiB: a pipe, a device, a larger file or a link to nothing under its name
is refused, not walked past to a file further up.

Resolution: `BYCATCH_PROJECT` if set, else walk up from the working directory to the nearest
`.bycatch.toml`. No project found is a `not_found` error. Its hints say where it looked and that
the command belongs inside the repository; `bycatch init` is mentioned last, as what starts a
new backlog and adds files to the repo. Nothing ever falls back to a default backlog. A
variable set to the empty string counts as unset, here and everywhere.

**Store.** One SQLite file per project, in a directory of its own:
`<data dir>/<project>/bycatch.db`, both directories created with mode 0700. `store.Path` (core)
and `project.StorePath` (command line) define it, and a test holds them equal. The data
directory is `BYCATCH_DATA_DIR`, else `~/Library/Application Support/bycatch` on macOS, else
`${XDG_DATA_HOME:-~/.local/share}/bycatch`. `BYCATCH_DATA_DIR`, and `HOME` where the default is
needed, must be absolute paths (a relative one would give one project a store per working
directory) and are a `usage` error otherwise; a relative `XDG_DATA_HOME` is ignored. On
Windows the default is `%USERPROFILE%\.local\share\bycatch`: the home directory is the profile
(`HOME` only where there is none), `XDG_DATA_HOME` is not read, and the directory is not
under `AppData`, where a packaged program's writes are redirected (DECISIONS, "Windows").
The mode of a directory says nothing there; the directory is as private as the profile. A
command that uses a server needs no data directory. The store is outside every working
tree. Each project has its own directory so that a harness sandbox can be given write
access to one project's store and nothing else (section 9).

**Attached repositories.** The name in `.bycatch.toml` is committed, so it is no secret, and a
repository someone else wrote can carry the name of one of the user's backlogs. A local
store is therefore used only from repositories attached to it.
`<data dir>/<project>/attached` (mode 0600) lists them, one real path per line: the git
common directory, so that all worktrees of a repository are one, or the project file's
directory outside git. The identity is read from the file system, never by running git; a
worktree's `.git` file is followed only if the git directory it names lies directly in
`<common>/worktrees/` of the common directory its `commondir` names (judged by real paths)
and its `gitdir` file points back. A repository that a person put there is also in `let-in`
beside it. A first command puts its own there without a word: that counts for a store on this computer, and not for an
inbox on a server. Versions up to v0.5.1 kept no difference, so what they let in is asked about once.

A path does not say which repository is there, so attaching also marks the repository: a
random id in the file `bycatch-id` of its git common directory, which no clone brings along. The
ids are kept in `<data dir>/<project>/attached-ids`, one `ID PATH` per line, the last line
for a path counting. An attached path whose repository does not hold its id is `refused`
("is not the one that was attached"), and `bycatch init --join` attaches the new one. A path
without an id on record, from an older version, is let in and marked by the first command
that can write there. Where no mark can be kept (outside git, a submodule, a git directory
that cannot be written) the path alone decides. `bycatch init --remove` takes the mark out,
unless another backlog in the data directory goes by it.

The project file above a directory can belong to another repository than the directory: a
submodule or a clone under `vendor/` without a project file of its own finds the one of the
repository around it. Such a repository has to be on the record itself, and is `refused`
otherwise. `bycatch init --join` in it attaches it and writes nothing there; `bycatch init --remove`
in it detaches it. The same holds for repositories below a project file that is in no
repository. A linked worktree is the same repository and needs nothing.

Before the local store is opened, for every command and
both hooks:

- the repository is on the record: go on;
- there is no `bycatch.db` and no record naming a repository: this command creates the backlog
  and puts its repository on the record;
- anything else is `refused` (exit 5): a record naming other repositories, with or without
  a database ("belongs to another repository"), and a database with no record ("has no
  record of its repositories yet"). The hints say that a person attaches a clone by running
  `bycatch init` in it, or gives the repository a backlog of its own by renaming the project.

`BYCATCH_PROJECT` is held to the same rule when the working directory is inside a git repository, because
committed harness settings can set it; outside any git repository it is the caller's own word and is not
checked. `bycatch init` attaches the repository that creates a backlog, or one whose store has no record.
Where the record already names other repositories, `bycatch init` names them, attaches nothing, does not
open the store and exits 5; a person who sees that this is another clone of one of them runs `bycatch init
--join`, which attaches it. A second clone, or a repository moved to a new path, is therefore attached in
two steps: `bycatch init`, then `bycatch init --join`. The name is committed and public, so a repository
opened first can take it; the everyday refusals tell a session nothing about the owner's repository, and
init is where a person sees whose backlog it is before joining. `bycatch init --remove` detaches when it
removes the project file. A hook from an unattached repository prints its one "unavailable" line, which says
how a person attaches it, and exits 0. This keeps an
ordinary session out of someone else's backlog; it is not a sandbox. A session told to go around it can read
the database file or append to the record, and settings that set `BYCATCH_DATA_DIR` or `BYCATCH_SERVER` are
not covered.

**With a server** the same record decides, and it stays on the machine: the token is in the environment of
every session, so it says who the person is and not which repository may use the project. Four things differ:

- No command attaches the first repository by itself, because a name this machine never saw can be one the
  server knows. A person runs `bycatch setup --here` in the repository, or `bycatch init`. No harness is set up
  to run either unasked. A repository inside another one needs the outer one to be in first.
- On a machine that is new for each session its setup script names the repositories instead: `bycatch setup
  --trust ADDRESS` keeps a list in `<data dir>/.trusted-repositories`. A repository counts as listed by the remote
  `origin` in its git configuration, and every address of that remote has to be on the list. Addresses are
  compared as host and path, whichever way the repository was cloned; one that could be read in two ways
  matches nothing. `HOST/OWNER/*` stands for everything below that owner, and a whole host cannot be listed.
  The address comes from `.git/config`, which an archive can bring along made up, so the list is for a machine
  whose repositories its owner chose, and not for a person's own computer.
  `ADDRESS=PROJECT` ties it to one project, since the name in the project file can be changed by whoever proposes a change to
  the repository; without it a listed repository may use any project that the key opens.
  The list says nothing about a local store.
- Neither the record nor the list is believed while the data directory lies inside a git repository, a home
  directory kept in git excepted. Which directory that is, the system says and not `HOME`.
- `add` in a repository that is not in keeps the note on the machine, in `<data dir>/<project>/held/`, one folder
  for each repository, and exits 0. It goes into the inbox with the yes, and every answer until then says how
  many wait. Every other command is `refused`.

A copied folder can bring a git configuration of its own, and what runs in a session can use the token
without Bycatch. So on a shared or cloud machine the key itself should open only the projects that are
needed there.

**Connection.**

- `busy_timeout` 10 s, `foreign_keys` on, `synchronous` NORMAL (FULL for the buffer, below), one connection per process,
  write transactions begin IMMEDIATE (`_txlock=immediate`). The connection string is a
  `file:` URI, so a data directory with spaces or unusual characters works.
- `Open` first reads the schema version and the table list in one read snapshot and refuses
  a file it did not create or a newer schema, before anything is written to the file.
- WAL is not set in the connection string: after opening, read `PRAGMA journal_mode`; if it
  is not `wal`, set it in a retry loop on SQLITE_BUSY bounded by 10 s (the busy handler does
  not cover that pragma), and fail if the mode still is not `wal`.
- Schema creation and migration run inside one immediate transaction keyed on
  `PRAGMA user_version`, so twenty processes opening a fresh store at once converge.
- **The buffer outlasts a power failure.** In WAL mode NORMAL can lose the last answers when the power goes, so
  `buffer.db` has `synchronous` FULL and, for macOS, `fullfsync`: `add` answers when the note is on the disk. A
  note that waits for the server is synced before it gets its name.
- **A buffer is copied before a step changes its format.** `VACUUM INTO` writes the copy while the transaction of the
  migration holds the write lock, so the copy has exactly what the steps start from. It is opened again, has to pass
  `integrity_check` and to have the same version and the same number of rows in each table, and is synced. It lies in
  `<data dir>/<project>/copies/buffer-format-<version>-<UTC time>.db`; the newest three stay. No copy, no migration. A
  person hears of it once: on stderr after a command, or at the start of a session. It is there on a server too.
- No planner statistics, ever: no `PRAGMA optimize`, no `ANALYZE`, and `Open` drops
  `sqlite_stat1` to `sqlite_stat4` when a file has them, then reconnects. Statistics taken
  from a one-task store gave stale plans that made `add` take seconds. Every hot statement
  pins its plan (join order with `CROSS JOIN`, indexes by name), and a test checks the plans
  under statistics that lie in both directions.
- A test reads the pragmas back (a misspelt pragma is silently ignored otherwise) and
  asserts that FTS5 is compiled in.
- Never bind `time.Time`; times are unix seconds. Classify busy errors (and
  SQLITE_PROTOCOL) by `Code() & 0xff`, never by message; after the timeout they surface as
  `unavailable` (retryable).

**Transactions.** An operation that writes runs entirely inside one immediate transaction:
the sweep's selection, validation, ranker queries, rule checks, renewal, writes and events.
When it fails, the sweep's releases roll back with it and the next operation redoes them.
An operation that only reads checks its arguments first, then makes a cheap check and opens
a short write transaction only when there is something to sweep or renew, then runs its
statements in one read transaction so it sees one snapshot; a read refused as a `usage`
error writes nothing. Every operation runs under the caller's deadline: when it passes, the
result is `unavailable` and nothing is written.

**Server.** When `BYCATCH_SERVER` is set in the environment, the CLI uses the HTTP client with
the bearer token from `BYCATCH_TOKEN` (blank space around it is dropped). Otherwise it uses the
local client, unless this computer is connected to an account. Never does the project file say
it: it is committed and may come from a repository the user does not control, so it can name the backlog but
never where requests and credentials go.

`bycatch login ADDRESS` connects a computer to an account on a server for several people: the program listens
on 127.0.0.1, the person says yes in the browser, and the key arrives without being shown
(`internal/client/connect.go`). The connection is `<data dir>/.login.json`, which only the user can read: the
server, the key and the address of the account are one thing there, so no setting can send the key elsewhere.
It holds where `BYCATCH_SERVER` is not set at all (set to nothing, it switches the connection off), and only
for a repository with a rules file: the tracker stays on the computer. Like the list of trusted repositories
it is not believed in a data directory inside a repository. A connection that cannot be read is an error,
never the local inbox. `bycatch logout` has the server take the key back, and so does a new `login` with the
key before it.

The claim TTL is resolved by the client (`--ttl`,
`BYCATCH_CLAIM_TTL`, `claim_ttl`, else 8 h; at least one second, whole seconds) and sent with
the claim.

**Identity** (`api.Meta`), resolved by `internal/project` from the environment. First match
wins, per field:

| Step | actor | kind | session |
| --- | --- | --- | --- |
| 1 | `BYCATCH_ACTOR` | `BYCATCH_ACTOR_KIND` | `BYCATCH_SESSION` |
| 2 Claude Code: `CLAUDE_CODE_CHILD_SESSION=1` or `CLAUDECODE=1` | `claude-code` | agent | `CLAUDE_CODE_SESSION_ID` |
| 3 Codex: `CODEX_SESSION_ID` or `CODEX_THREAD_ID` set | `codex` | agent | `CODEX_SESSION_ID`, else `CODEX_THREAD_ID` |
| 4 nothing detected | OS user name | person when stdin or stderr is a terminal, else agent | fallback id |

The fallback session id is `wt-` + 8 hex digits of sha256(actor, host name, project root
path with links resolved). It gives one stable identity per actor, machine and working
tree: commands in one checkout agree on who they are. When `BYCATCH_PROJECT` alone names the
project there is no root, and `project:<name>` stands in for it, so one person is one
session in every directory. It is right for a person at a terminal; an agent harness that
Bycatch does not know should set `BYCATCH_SESSION`. A harness marker without a session id (step 2 or
3) still makes the caller an agent and uses the fallback id. `BYCATCH_ACTOR` and `BYCATCH_SESSION` are
one line without control characters, at most 128 bytes; the core refuses a meta whose actor
or session is empty, longer than 200 characters or has surrounding blanks.

`bycatch hook … --harness NAME` takes the actor from `--harness` and the session from the
`session_id` on stdin, because hook processes do not reliably carry the variables above.
`--harness` accepts any name of one line without control characters, at most 128 bytes,
blank space around it dropped; init writes `claude-code` and `codex`, the actor names that
step 2 and step 3 give a session's own commands.
Without a `session_id` the hook does nothing: a made-up id at session end could release
another session's claims.

**Clock.** Everything takes "now" from `internal/clock`. Production uses the system clock.
When `BYCATCH_TEST_CLOCK_FILE` names a file, the clock reads unix seconds from it on every call;
the test harness advances time by replacing the file (write and rename), and it works the
same for CLI processes and for a `bycatch serve` process. A file that is named but cannot be
read or parsed is a `usage` error before the command runs, not a fall back to the wall
clock; when the file does not hold a number, the error names the file and its size and does
not repeat its content. This is a test seam.

## 3. Data model

See `schema.sql` for columns. The points that are not obvious from it:

- **Criteria** are rows, because rule 1 and grooming test for their presence. A criterion's
  number (`pos`) is assigned once and never renumbered: the highest number ever used comes
  from the task's update events together with the rows present.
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
- **Order.** The queue is ordered by effective priority, then `created_at`, then id
  (rule 3). Apart from that, timestamps serve expiry and the 24-hour, 3-day and 30-day
  windows only. Every "latest", "newest", "since" and "not since undone" is decided by id,
  using the event id when it crosses tables (every note, answer and release has an event).
  The test clock stands still between commands, so anything else ordered by time would be
  wrong.
- **Search rows**: after any change to a task's title, why or tags the core rewrites that
  task's row in `task_search` (`tags` = `store.SearchTags(keywords, aliases, labels, paths)`,
  each kind sorted by value). Lessons likewise in `lesson_search`. A property test holds the
  rows equal to a rebuild.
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
indexes per row. On a 10,000-task store every operation except `export` (a full dump) must
stay far below 100 ms as a whole process. So:

- An operation computes `task_urgency` at most once and scans the open tasks at most once.
  Counts, the queue head, the tasks without criteria and the summaries of neighbouring
  tasks come from that one pass, which spells out the view's probes rather than joining it.
  The core's test harness fails any operation that does either twice.
- Single tasks are never looked up through `tasks` or `ready` (those evaluate the closure).
  Use `task` plus `task_state WHERE id IN (...)`; the effective priority of a handful of
  tasks is found by walking up from them.
- `claim --next` does not scan the store: the candidates are the ready tasks that
  `task_urgency` boosts, merged with chunks of ready rows read in
  `(priority, created_at, id)` index order; the head of the merged list is the answer.
- Every recursive query over `parent_id` or `link` (ancestors, descendants, question impact,
  loop checks) names the recursive table first and uses `CROSS JOIN` to pin that order;
  per-operation statements name their index (`INDEXED BY`).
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
  session-start hook renews every claim of its session; `prime` renews none. Renewals are
  not logged.
- Sweep: at the start of every operation, each task whose `claim_expires < now` is
  released: status open, claim cleared, event `expire` attributed to actor `bycatch` (kind
  agent) with the old holder's session, summary "claim by <session> expired after <ttl>
  without a write". It is a bounce (rule 6). Selection and release happen in the same
  immediate transaction.
- Release: `note --handoff` (reason `handoff`), `update --release` (reason `released`),
  session end (reason `session_end`). Status open, claim cleared, event `release` with
  `reason` in its data. It is a bounce. At session end, a task the holder wrote no handoff
  note for during this claim also gets an automatic handoff note, "ended without handoff".
  A plain `--release` writes no note; the history line says it.
- Who may release: the holder. A person may release any claim. An agent releasing another
  session's claim needs `--for PERSON` (the person who said to free it); the event records it.
- Parking (`ask` on a task the caller holds) and splitting (rule 5) clear the claim with
  events `park` and `split`. Neither is a bounce.
- Resume: `session_start` with source `resume` takes back each task whose latest event is
  this session's own `release` with reason `session_end` and which is ready now: event
  `claim` with `resumed: true`, with the TTL and the check kind of the claim it ended. Any
  later event on the task, a note included, stops the resume. Other sources are accepted
  and take nothing back.

**3. Order.** Effective priority, then `created_at`, then `id`. Effective priority is the
minimum of the task's own priority and the priority of every live task that waits on it:
its ancestors and the tasks it blocks, transitively and in any mix. `claim --next` hands
out the first ready task, in that order, that passes two filters, and reports what it
passed over in `Skipped` with the reason (at most 10):
- goals whose completion check the session may not run (rule 5);
- tasks whose latest bounce is this session's own voluntary release (handoff, released or
  failed check): it just gave the task up, so it is not handed straight back. `claim T`
  still works. A person freeing the claim, a session end or an expiry does not count.

**4. Unblocking.** Nothing to do: state is derived. A canceled blocker frees its dependents
as a done one does. A `blocks` link to a task that was merged away would therefore free its
dependent before the work is done, so `add` and `update` refuse a `--blocks` or
`--blocked-by` link to a merged task with a `conflict` naming the survivor.

**5. Independent check.** A task that has children (of any status) is a goal. When all of
them are closed it becomes ready, and claiming it or closing it is its completion check.
The claim (or the direct `done`) event then records `check`. Let W be the sessions that
have a `claim` or `done` event on any descendant of the goal.
- `claim T` and `done T` by a session in W are refused (`refused`) unless `--self-check`.
  The event records `check: "independent"` or `check: "self"`. `done` asks the gate again
  even on a claim taken as a check: a checker that has since claimed or closed a descendant
  is refused without `--self-check`.
- `claim --next` skips such goals ("you did its children"); with `--self-check` it hands
  them out, recorded as a self-check.
- Failed check: while a session holds a goal on a claim recorded as a check, its `reopen`
  of a descendant (an undo included), its `add --parent G`, or its `update T --parent G` of
  a live task, releases the goal with event `check_failed` (data: the failure text or the
  new child). That is a bounce on the goal.
- Split: when a session adds a child under a task it holds on an ordinary claim (by `add
  --parent` or `update --parent`), the parent can no longer be closed or handed out, so its
  claim is given back with event `split`. Not a bounce. The session claims a child to carry
  on. A session that split a goal has no event on its children and may check it later.
- A done task has no live children: `done` refuses while a child is live; `add --parent`
  and `update --parent` refuse a closed parent; and making a task live again (`reopen` of a
  done task, undo of a cancel) reopens each done ancestor with it (event `reopen` with
  `cascade: true`, not a bounce), so the goal gets its check again. The cascade stops at a
  canceled or live ancestor.

**6. Retry cap.** Bounce events on a task are `release`, `expire`, `reopen` (not the
cascade) and `check_failed`. A release or expiry is forgiven when the next `claim` event on
that task is by the session whose claim ended: the session came back. Count the unforgiven
bounce events whose id is greater than the `answer` event of the task's last retry-cap
question, or all of them if there is none. When the count is 3 or more and no retry-cap
question is open, the tool raises one: kind problem, source `retry_cap`, asked by actor
`bycatch`, text naming the counts and the last reason, e.g. `T-52 bounced 3 times (released 2,
reopened 1). Last: "…". Rewrite it, split it, cancel it, or say how to proceed.` The task
is `stuck` until a person answers it (or it is answered `--for` a person): it is not handed
out, and an agent's `done` on it is refused (`refused`); a person may close it. A retry-cap
question cannot be withdrawn, by anyone. Answering resets the count. A third bounce that
comes from a session end raises the question at once, so the same session cannot resume
the task afterwards.

**7. Reversible grooming.**
- `cancel T` with a reason: status canceled, claim cleared, `closed_at`, event `cancel`
  with the reason. Refused with `conflict` when another session holds it (a person may
  override; an agent with `--for`), and on a done task (reopen it first). Live children stay
  where they are and are reported.
- `cancel T --dup-of S` (merge): as cancel (the reason defaults to "duplicate of S"), plus
  `dup_of = S`; S gains an alias tag with T's title, an automatic progress note "merged
  T-87: <title> — <why>", and T's outgoing `blocks` links, except a link to S itself, one S
  already has, and one that would close a loop (those stay on T and are reported in `Left`
  with the reason). No tags are copied and no children move. S must be live or done, not T,
  and not itself merged away (the error names its survivor). Event `merge` records the
  alias and each link moved.
- `reopen T` on a canceled task undoes it: T is open and unclaimed, `dup_of` is cleared,
  each recorded link is moved back if S still has it, S gets a note that the merge was
  undone, and done ancestors reopen (rule 5). The alias is removed unless another merge or a
  report folded in with `--dup-of` still carries that title. A link that can no longer go
  back without closing a loop makes the undo a `conflict` whose first hint drops it. Event
  `undo`. Undo of a merge whose survivor was itself merged later restores none of the moved
  links.
- Guard: when the actor is an agent and the task was filed by a person, `cancel` (with or
  without `--dup-of`) is refused (`refused`) unless `--for PERSON` or `--confirmed Q-n`
  (not both), where Q-n was answered by or for a person (not withdrawn) and is task-less or
  attached to T or S. The event records which. A person acting directly needs neither. The
  guard is checked before the held-by-another-session conflict. The refusal's hints put the
  step that respects the guard first: an approval question already answered (`--confirmed`)
  or open on the task ("already asked: Q-9, 2d ago"), else `bycatch ask T-5 --approval "…"`;
  then, in words, "if a person told you to, add --for NAME".

**8. Duplicates.** Before creating, `add` asks the ranker for candidates among live tasks
and tasks closed in the last 30 days (that day included) that were not merged away, plus
siblings (same parent) and tasks sharing a path, the window applying to these too. Tasks the
report names itself (its parent and that parent's ancestors, `--blocks`, `--blocked-by`) are
not candidates. With `--dup-of` the check is not run: nothing is created, so there is
nothing for it to stop.
- The ranker decides `Strong`. Titles are compared by their terms: stemmed words, common
  synonyms read as one, words such as "fix", "add" and "the" dropped. A candidate is Strong
  when its title or one of its aliases repeats the report's title word for word, or when
  the two share terms that outweigh what either has of its own. It is never Strong when
  one title has at most three terms, all of them in the other in any order, and the other
  says more (a feature's name does not stop the bug report or follow-up that repeats it);
  when both titles add to a shared name of at most three terms, or differ about adding it;
  when the titles differ at one place, or each names a number the other does not; when one
  says to stop, undo or restore something and the other does not. Labels and paths are not
  compared. Each title and alias of a task is read on its own and the best reading counts,
  so folding a report into a task never makes the next match weaker. A merged task lends its
  title and aliases to its survivor.
- If any strong candidate is named by neither `--related` nor `--dup-of`, and `--new` is
  not given, nothing is created and the error is `candidates` (exit 4), listing up to 3:
  a live one with who filed it and when; a done one with its outcome and
  `bycatch reopen S --because "…"`; a canceled one with its reason. The hints offer `--dup-of`
  first and `--new` last and name a live candidate; with more than one match the
  `--related` hint carries `--new` as well, so that the rerun goes through. In these hints
  and in those of `add --dup-of`, the outcome of a done match and the reason of a canceled
  one are quoted like titles, and a quote or backslash inside quoted stored text is
  escaped: `T-3 was canceled ("too big"); if that still holds, there is nothing to file`.
- `--dup-of S` (S live or done): S gets a progress note with the report (title, why, who),
  an alias tag with the title and the report's keywords. The rest of the report (done-when,
  priority, links, labels, paths) is not copied; `NotApplied` lists it with the `update`
  command that would apply it. If S is done the hints include the `reopen` command.
- `--related S`: created and linked `related` to S. It answers the question for S only.
- `--new`: created; each strong candidate not named by `--related` is recorded in
  `suspect` so grooming reports the pair until it is merged, linked related, or one of the
  two closes.
- Ranker failure: an error from `Duplicates` stops `add` with an `internal` error whose
  hints offer `--new`, which files without the check; an error from `Lessons` gives a brief
  without lessons.

## 5. Operations

Arguments and results are the structs in `api.go`. Behaviour beyond the rules above:

**Text that is stored.** Every operation checks what it stores (`usage` error naming the
field). Single-line fields (title, outcome, names, labels, paths, keywords, the actor and
the session) accept no control character at all, nor U+2028 and U+2029, and hold at most
1,000 characters. Multi-line fields (why, done-when, note bodies, question and answer text,
evidence, reasons) accept newline and tab only and hold at most 256 KiB. Text the tool
composes (a merge note, an event's data) is cut to 256 KiB with a mark. The reason a
harness sends with `session_end` is folded to one line instead of refused. The output rule
in section 7 is the second layer.

**add** — title required, one line. `origin_task` is `While`, else the task the session
holds (the most recently claimed if several). Links must exist; the parent must be live;
the loop rule applies; rule 4 refuses links to merged tasks. Split and failed check as
rule 5. The result's hints say when the task is not ready and the one command that makes
it ready.

**claim** — `Task` xor `Next`. An explicit claim of a task that is not ready fails with
`conflict` and says why and what to do (the blocker, the question, missing criteria, the
live children, or the holder with its last renewal and expiry). Same session again:
`Already`, renewed, nothing else changes. The result carries the brief (as `show`) and
`AlsoHeld`, the other tasks this session holds. `--next` is not repeat-safe on purpose:
subagents share their parent's session id and each needs its own task, so a second
`--next` takes a second task and `AlsoHeld` makes that visible. `--next` with nothing to
hand out: `Claimed=false`, no error, `Queue` counts and `Held`, up to three tasks other
sessions hold, most urgent first. With `--label` the candidates are the labelled tasks only.

**show** — `T-n` returns a `Brief`; `Q-n` a question; `L-n` a lesson. The brief holds the
task, its ancestors, linked tasks (live first), questions (open ones and answered ones with
their answers), notes (newest first), matching lessons (unsuperseded, at most 3, ranked by
the ranker) and the history lines for claims, releases, expiries, parks, splits, failed
checks, reopens and undos. Before the budget, a brief loads at most 50 tasks per linked
list and 20 history lines; the rest is counted in `Omitted`.
Budget: `MaxTokens` (default 1500) is counted in the core as the summed length of the
result's text fields divided by 4, so text, `--json` and HTTP get the same cut. Never cut:
the title, done-when, questions with their answers, and the latest handoff note an actor
wrote. Cut, in this order, until it fits: automatic notes; history beyond 3; lessons beyond
3; notes beyond the 3 newest; linked-task lists beyond 10 each; the ancestors' why; other
note bodies (to 300 characters, marked `Cut`); the tail of the task's why (its first 200
bytes stay). `Omitted` counts what went. `Notes = -1` (`--notes all`) exempts notes from
the cut; `--notes N` keeps the N newest and the protected handoff. A brief still over
budget after the last step is returned as it is.

**note** — default kind progress. `Task` empty means the one task this session holds
(`usage` error listing them, with the same kind flag, if there are several or none). A
lesson without a task attaches to the one task the session holds, else stands alone. Kind
handoff releases the caller's claim in the same transaction; on a task the caller does not
hold it is written without a release. Lessons take `LessonKind`, tags, and
`Supersedes L-n` (error if that lesson is already superseded); tags and `Supersedes` on
other kinds are a `usage` error.

**update** — edits fields, criteria (drop by number), links and tags; the loop rule
applies; the parent must be live; `Parent "none"` clears it; rule 4 refuses links to merged
tasks; moving a live task under a goal the caller holds is a split or a failed check
(rule 5). `Release` as rule 2. Anyone may update; the event records who and the previous
values. Nothing to change is a `usage` error; a change that changes nothing succeeds and
logs nothing; dropping a criterion dropped before is a no-op. Changing title, why or tags
rewrites the search row.

**done** — `Outcome` (one line) and `Evidence`, both required. Allowed on a task the
session holds, or on an open unclaimed task (a direct close, logged as such), whatever its
state, except a stuck task closed by an agent (rule 6). Held by another session:
`conflict`. Live children: `conflict` listing them. Goals: rule 5. `NowReady` lists up to 3
tasks this made ready. Same session repeating `done` on a task it closed: `Already`.
Another session on a done task: `conflict` showing the outcome.

**reopen** — done → open: `Because` required; appends a problem note with it; clears
outcome, evidence, `closed_at`, `closed_by` (the event keeps them); a bounce; a failed
check when rule 5 says so; ancestors cascade. canceled → open: undo (rule 7). On a task
that is already live: `Already` only when the latest event on it is this session's own
`reopen` (a retry; a different text is then dropped); otherwise `conflict`, because the
text would be lost: the hints offer `bycatch note T --problem "…"`, and for a goal held as a
check they name its done children and `bycatch add "…" --parent G`.

**cancel** — rule 7. A reason or `DupOf` is required. Already canceled: `Already`.
`Orphans` lists live children left behind, `Questions` the unanswered questions that went
quiet with the task, `Undo` the command that reverses it.

**ask** — creates a question and parks a task on it. `Task` empty means the one task this
session holds; with several, a `usage` error listing them; with none, or with `General`,
the question is about no task. If the same text is already open on that task the existing
question is returned (`Already`). Either way the caller's claim on the task is parked.
Kinds: question (default), problem, approval. On a
closed task: `conflict`, and for a done one the hint is `bycatch reopen T --because "…"`.

**answer** — sets the answer. An agent needs `For` (the person whose answer it relays) or
`Withdraw` (the question is moot; refused for retry-cap questions). A person needs neither.
Already answered: `conflict` showing the existing answer, unless the text is identical
(`Already`). Returns the parked task with its new state.

**ready** — the queue in hand-out order, `Limit` default 10, optional label filter (any
of). Each row carries `Unblocks` (the live tasks it blocks). `Total` and `Queue` come from
the same pass.

**groom** — findings, `Limit` default 20. Those an agent can fix come first and make up
`Total`; those that wait on a person come last, carry `WaitingOn`, and count in `Waiting`
only. A clean backlog is `Total == 0`. `Total` and `Waiting` are not bounded by `Limit`.

| Kind | Condition | Suggestions (one per line) |
| --- | --- | --- |
| duplicates | a `suspect` pair, both live, not linked related | `bycatch cancel B --dup-of A` · `bycatch update B --related A` |
| no-criteria | open task with no criterion, whatever else holds it back; person-filed ones first | `bycatch update T --done-when "…"` |
| orphaned | live task whose parent is canceled | `bycatch update T --parent S` when the parent was merged into live S · `bycatch update T --parent none` · `bycatch cancel T --reason "…"` |
| stuck | state stuck; waits on its retry-cap question | `bycatch show Q` |
| old-question | open question asked 3 days ago or earlier, not retry-cap | `bycatch show Q` |

**digest** — window `SinceSeconds` (default 24 h, at least one second) ending now; `Limit`
(default 10) bounds each list, never the totals. `NeedsYou`: all open questions, the retry
cap's included, most blocking first, older first on a tie (current, not windowed).
`Unready`: tasks a person filed that are not handed out for want of done-when (current).
`Done`: tasks closed as done in the window, newest first, with outcomes. `Stuck`: current.
`NewByAgents`: tasks created in the window with origin kind agent and no `--for`;
`NewUrgent` of those have priority 0. `Merged` / `Canceled`: merge and cancel events in the
window not since undone. The CLI renders the text; `--push` POSTs
`{"project","since","until","text","digest":{…}}` as JSON to the URL in `BYCATCH_WEBHOOK_URL`,
from the client side. In `text` the characters `&`, `<` and `>` are escaped as Slack asks;
`digest` holds everything as stored. The URL is read from the environment only: webhook URLs are secrets
and `.bycatch.toml` is committed. The push has 10 s, follows no redirect, counts any 2xx as
delivered, and prints only the scheme and host of the URL. No URL, a URL that is not a web
address, a 3xx or another 4xx is `usage`; a network failure, a timeout, a 5xx, 429 or 408
is `unavailable`. A refusal is reported with the webhook's status line, followed by up to
200 characters of its answer unless that answer may repeat the secret part of the address,
as an error page that names the requested path does. When the address carries credentials
or a query string, nothing the webhook answers is quoted. For a path-only address the
answer is not quoted when it repeats the path or one of its segments, compared without
regard to case; parts under four characters are ignored. In text mode the digest is
printed before the push, so a failed push still leaves it on stdout, and `pushed to HOST`
goes to stderr.

**prime** — claims of this session, each with the newest handoff or progress note an actor
wrote; tasks this session released that are still unclaimed; the top of the ready queue
(`Limit`, default 5) with the total; open questions (3, most blocking first) with the
total; the count of grooming findings an agent can fix; up to 3 lessons matching the
claimed tasks (each claim's best before any second best); queue counts. One budget (default
600 tokens, counted as in `show`). Cut order: lessons, ready beyond 3, questions beyond 1,
then note bodies to 300 characters and question texts to 120; claims and released tasks are
never dropped. It renews no claim.

**query** — exactly one statement whose first keyword is SELECT, WITH or VALUES; anything
after the first top-level `;` other than blank space and comments is a `usage` error. It
runs on a separate connection opened `mode=ro` with the attached-database limit set to zero,
with a 5 s timeout (a statement stopped by it is a `usage` error) and `Limit` default 50
rows (`Truncated` when cut). The connection is bounded so one statement cannot take the
process down by what it builds: no value over 1 MiB, a result cut at 4 MiB (also
`Truncated`), statements of at most 16 KiB, 100 columns, 32 function arguments and 16
compound terms; `json_group_array`, `json_group_object`, `jsonb_group_array`,
`jsonb_group_object`, `json_pretty` and `highlight` are refused, because they build their
result without regard to the value limit (`group_concat(json_quote(x))` replaces
`json_group_array`). Sorts spill to temporary files, not memory. What stays unbounded is a
statement written to keep many values alive at once, which can still use gigabytes; `bycatch
serve` therefore refuses `query` unless it was started with `--allow-query`. Blobs come
back as the text `x'00ff'`, infinite floats as `Inf`. A test proves that ATTACH, PRAGMA, a
second statement and `VACUUM INTO` leave the store and the disk unchanged.
`pragma_database_list`, which returns the path of the store file, is refused with a `usage`
error; other read-only pragmas such as `pragma_table_info` stay available.

**export** — everything, as `ExportResult`, in id order; a task's notes oldest first.

**session_start / session_end** — the hooks (section 9). `session_start` renews and
resumes (rule 2) and returns the prime data. `session_end` releases every claim of the
session (rule 2). The CLI wrapper never fails a harness session: on any error it prints at
most one factual line and exits 0.

### Question impact ("blocks N")

For a question on task T: the number of live tasks that cannot be ready until it is
answered — T and every live task that waits on T through live tasks, by parent and blocks
links in any mix. Task-less questions block 0.

## 6. Events

`op` values: `add`, `add_dup` (a report folded into an existing task), `claim`, `release`,
`expire`, `park`, `split`, `check_failed`, `note`, `lesson`, `supersede`, `update`, `done`,
`reopen`, `cancel`, `merge`, `undo`, `ask`, `answer`, `withdraw`, `retry_cap`. Renewals are
not logged. Each event stores a one-line `summary` (for example "released by b7c1 with a
handoff", "claim by a3f2 expired after 8h without a write"), which `show`'s history, the
`events` view and `export` all print as it is. Summaries and messages shorten a session id
longer than 12 characters to its first 8; the event's session column keeps it whole.
Events the tool raises itself (`expire`, `retry_cap`) are by actor `bycatch`, kind agent.

## 7. Command line

Syntax: `bycatch <command> [arguments] [flags]`, flags anywhere after the command; `--json` is
also accepted before it. Every command takes `--json` and `--help`. List commands also take
`--limit N`; `show`, `claim` and `prime` take `--max-tokens N`. `bycatch`, `bycatch --help` and
`bycatch help` print the root help; `bycatch help CMD` is `bycatch CMD --help`; `--version` is `version`.

| Command | Arguments and flags |
| --- | --- |
| `setup` | `[--home KIND=HOME]… [--tasks HOME] [--decisions HOME] [--ask-first KINDS] [--only claude\|codex] [--no-allow] [--here [--apart]] [--trust ADDRESS]… [--remove [--keep-program]]` |
| `check` | `[--report]` |
| `init` | `[--project NAME] [--only claude\|codex\|project] [--no-allow] [--join] [--loop] [--tracker] [--home KIND=HOME]… [--tasks HOME] [--decisions HOME] [--ask-first KINDS] [--remove]` |
| `prime` | `[--limit N] [--max-tokens N] [--overview [--from -]] [--mine [--told]] [--caught [--since DURATION]]` |
| `add` | `TITLE [--why TEXT] [--done-when TEXT]… [--priority 0-3] [--parent T] [--blocks T]… [--blocked-by T]… [--label L]… [--path P]… [--keyword K]… [--for PERSON] [--while T] [--new] [--dup-of T] [--related T]… [--kind K] [--noticed DAY [--session ID]]` |
| `sort` | `[B...] [--show \| --done \| --drop \| --send \| --under PLACE \| --same B \| --placed PATH [--detail] \| --answer TEXT \| --undo] [--dropped] [--kind K] [--owner NAME] [--to DOC] [--part-of PLACE] [--done-when TEXT] [--date DAY]` |
| `claim` | `T \| --next [--label L]… [--ttl DURATION] [--self-check] [--max-tokens N]` |
| `show` | `ID [--max-tokens N] [--notes N\|all]`; on the loop `B...`, the same as `sort B...` |
| `note` | `[T] TEXT [--progress \| --handoff \| --decision \| --problem \| --lesson decision\|gotcha\|howto] [--keyword K]… [--label L]… [--path P]… [--supersedes L]` |
| `update` | `T [--title TEXT] [--why TEXT] [--priority N] [--parent T\|none] [--done-when TEXT]… [--drop-done-when N]… [--blocks T]… [--blocked-by T]… [--related T]… [--label L]… [--path P]… [--keyword K]… [--no-blocks T]… [--no-blocked-by T]… [--no-related T]… [--no-label L]… [--no-path P]… [--no-keyword K]… [--release [--for PERSON]]` |
| `done` | `T --outcome TEXT --evidence TEXT [--self-check]` |
| `reopen` | `T [TEXT] [--because TEXT \| --reason TEXT]` |
| `cancel` | `T [TEXT] [--reason TEXT \| --because TEXT] [--dup-of T] [--for PERSON \| --confirmed Q]` |
| `ask` | `[T] TEXT [--problem \| --approval] [--general]` |
| `answer` | `Q TEXT [--for PERSON] [--withdraw]` |
| `ready` | `[--limit N] [--label L]…` |
| `groom` | `[--list [--only KINDS]] [--ask FILE [--show N]] [--count FILE [--yes N,N]] [--applied] [--later] [--every PERIOD] [--scheduled] [--prepared FILE] [--limit N] [--check]` |
| `homes` | `[--with TOOL]… \| --test [KIND]… \| --seen ADDRESS --read TITLE --site NAME [--left WORDS]` |
| `night` | `[B… [--owner NAME] [--done-when TEXT] [--not]] [--on [--items N] [--minutes N]] [--off] [--next] [--draft PLACE B [--says TEXT]] [--failed WHY B]` |
| `lookback` | `[PROJECT [--part N] [--until TIME]] [--days N] [--all]` |
| `health` | `[DIR] [--from FILE] [--store NAME] [--as-of DATE] [--limit N] [--explain]` |
| `digest` | `[--since DURATION] [--limit N] [--push]`; on the loop `[--since DURATION] [--picture FILE [--caption TEXT]]` |
| `query` | `SQL [--limit N]` |
| `export` | (no arguments) |
| `serve` | `[--addr HOST:PORT] [--token-file FILE] [--data DIR] [--allow-query]` |
| `login` | `[ADDRESS] [--name NAME] [--no-browser]` |
| `logout` | (no arguments) |
| `move` | `[PROJECT]… [--from PLACE] [--to PLACE] [--yes]` |
| `hook` | `session-start \| stop \| session-end --harness NAME` (hook JSON on stdin) |
| `version` | |

`sort`, `add --kind`, `init --loop` and `hook stop` belong to the loop (section 11). Where the
repository is on it, `add` notes a leftover and files no task. Without the rules file every
command does what sections 2 to 10 say. `check` says whether the setup, the inbox and the homes work. `health` is described in `docs/tracker.md`, "Backlog
health check".

Durations accept Go syntax plus `d` for days (`36h`, `3d`). `--because` and `--reason` are
aliases of each other on `reopen` and `cancel`, and both accept the text as a positional.
`--lesson how-to` is accepted and sent as `howto`. `--drop-done-when` also takes numbers
separated by commas.

**Parsing.** A caller with no memory will write free text that starts with a dash, so one
pre-pass runs before pflag:
- an argument is a flag only if it has the form `--name` or `--name=value` with a name the
  command defines, or is `-h`; anything else that starts with `-` is a positional;
- a bare `--` ends the flags, so a text that is exactly a defined flag can be passed;
- a value flag directly followed by another defined flag is a `usage` error (its hint
  writes `--why=--new`), as are a single-value flag given twice and an empty value for a
  repeatable flag;
- a lone `-` where TEXT is expected reads the text from stdin (trimmed, CRLF as LF; one
  text per command);
- where a command takes `[T] TEXT`, a first positional that has the shape of an id is the
  id (a bare number only when more arguments follow); a command left with an id and no
  text fails with `usage` ("missing text");
- an unknown `--flag` or command is a `usage` error. It is answered with the nearest
  defined name only when the word abbreviates it or is a typing slip away (one edit, two in
  words of six letters or more). Common guesses are answered with the name the thing has
  here: `search` and `find` with `bycatch query --help`, `list` with `bycatch ready`, `merge` with
  `bycatch cancel DUPLICATE --dup-of SURVIVOR`, `close` with `bycatch done --help`; `--description`
  with `--why`, `--criteria` and `--acceptance` with `--done-when`, `--message` with
  `--outcome`, `--tag` with `--label`. Any other guess gets `--help` only, and an unknown
  flag's hints also say how to pass the word as text.

**Output.**
- Text is compact, stable and uncoloured. Ids come first on a line.
- `--json`: stdout carries exactly one JSON document, the Result or `{"error":{…}}`, and
  nothing else. `init` and `version` print their typed results; `hook` prints the typed
  result of its operation and still exits 0; `--help --json` prints
  `{"command","help"}`; `serve --json` prints one line `{"listening":"http://HOST:PORT"}`
  when ready. `export` prints JSON either way: indented, or on one line with `--json`.
- Without `--json`: results on stdout; an error explains itself on stderr as
  `error: <message>` followed by one `  try: <hint>` line per hint. A hint is printed on
  one line; further lines of a message are set under its first. The `candidates` error has
  the shape of its own shown below, ending in one `choose:` line; its hints travel in
  `--json`.
- Exit codes: 0 ok · 1 failure · 2 usage · 3 not found · 4 candidates, nothing created ·
  5 refused, needs confirmation · 6 conflict · 7 `groom --check` with fixable findings.
  `groom` without `--check` exits 0 whenever it ran: findings are its result, not a failure,
  and a non-zero exit reads as a failed tool call in an agent harness. A panic is an
  `internal` error, exit 1; `BYCATCH_DEBUG` prints its stack.
- Every error has at least one hint that is a runnable command or a plain next step. Two
  alternatives are two hint lines, never one line joined with `|`. A task the caller has to
  fill in is written as the blank `T` (`bycatch note T "..."`, `bycatch cancel T-7 --dup-of T`),
  never as an example id, which a backlog may hold as a real task.
- `--help` for every command fits 24 lines of 80 columns, the framework's last line naming
  `--json` and `--help` included; `add` and `update` are laid out by hand. A test checks the
  size and that every flag a command defines appears in its help.
- Relative times ("2h ago", "expires in 7h52m") are computed by the CLI against the same
  clock seam as the core; `prime` and `digest` measure them from the time their result
  carries, so identical state gives identical bytes. Results carry absolute times.
- Session ids longer than 12 characters are shown as their first 8; `--json` carries them
  whole.
- Stored and remote text is data and is printed as data. Titles, notes, names, outcomes,
  query cells and error messages are written by other sessions and people, or come from a
  server, so in text mode everything passes through one sanitising writer: a newline and a
  tab pass, every other non-printable rune (control characters, escape sequences, bidi and
  zero-width format characters, the zero-width joiner, every character that Unicode says is
  drawn as nothing, the Hangul fillers included, invalid UTF-8) is printed in escaped form (`\x1b`, `‮`). Variation selectors
  carry no hidden text: only U+FE0E and U+FE0F pass, and only behind a code point with a
  registered presentation sequence or as the middle of a keycap sequence; every other one
  is escaped. A Hangul vowel or final passes only as part of a syllable. Fields that are one line by definition are also flattened to one line. JSON
  output escapes the same runes inside strings. A terminal therefore never receives an
  escape sequence that a task title carried. Titles are cut to 80 characters by printed
  width, so an escape counts for what it prints.

### Text shapes

Wording is free to improve, but these shapes are fixed so commands read alike. A task line
is `ID  pN  "title"` followed by facts; a priority raised by inheritance shows as `p3→p0`.
Titles are cut to 80 characters in lists. A command that changes something prints one line
for the change, then one indented `label: fact` line per consequence (released, parked,
split, similar, not applied, now ready, undo, …), then the `try:` hints of its result.

```
$ bycatch add "Login test fails randomly"                       (exit 4, on stderr)
? nothing was created: this looks like T-41
  T-41 open "Fix flaky login test"
       filed 2h ago by claude-code, session a3f2
  T-38 done 3d ago "Stabilise auth tests" — outcome: pinned the clock in auth tests
       if it is back: bycatch reopen T-38 --because "..."
  choose: rerun with --dup-of T-41 | --related T-41 | --new

$ bycatch add "Login test fails randomly" --dup-of T-41
+ note added to T-41 "Fix flaky login test"

$ bycatch add "Export CSV" --done-when "bycatch export | head works"
+ T-92 created, ready

$ bycatch claim --next        (same body as: bycatch show T-41)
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
filed    3d ago by maria, session wt-1c9e40aa
omitted  2 notes · see: bycatch show T-41 --notes all

$ bycatch ready
ready 14, showing 3
T-52  p3→p0  "Bump parser dependency"     unblocks T-60 · 3d
T-41  p1     "Fix flaky login test"       2h
T-90  p2     "Document the export flag"   5d
live tasks: 14 ready · 3 active · 2 blocked · 1 waiting · 1 stuck · 2 goals · 4 without done-when

$ bycatch groom
duplicates?   T-41 ~ T-87   T-87 "…" was filed as new work although it looks like T-41 "…"
              bycatch cancel T-87 --dup-of T-41
              bycatch update T-87 --related T-41
no criteria   T-90   no done-when, so it is never handed out; filed by maria
              bycatch update T-90 --done-when "..."
orphaned      T-66   parent T-60 canceled
              bycatch update T-66 --parent none
waiting on a person
stuck         T-52   released 3 times · bycatch show Q-12
old question  Q-7    3 days, blocks 4 · bycatch show Q-7

$ bycatch digest
NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4 · on T-31
             Q-12 problem "T-52 bounced 3 times"  blocks 1 · on T-52
             answer with: bycatch answer Q-7 "..."
YOURS 1      T-90 "fix the footer overlap" has no done-when, 3 days
             add it with: bycatch update T-90 --done-when "..."
DONE 6       T-38 CSV export works
             T-35 Parser handles empty input   (+4 more)
STUCK 1      T-52 released 3 times
NEW 9        filed by agents, 2 urgent
GROOMED      3 merged, 1 canceled
bycatch digest · project myrepo-3fa9 · last 24h · 2026-12-10 09:00 UTC
```

Every section of the digest is printed, zeros included. A backlog with no finding at all,
not even one waiting on a person, makes `groom` print nothing.

Errors, on stderr:

```
error: T-41 is held by session b7c1 (codex) until 22:10 UTC; last active 40m ago
  try: bycatch claim --next
  try: bycatch show T-41
```

"Last active" is the last renewal (`claim_expires` minus `claim_ttl`): reads renew too, so
it is the true last sign of life.

## 8. HTTP (`bycatch serve`)

`POST /v1/{project}/{op}` with `Authorization: Bearer <token>` and body
`{"meta":{…},"args":{…}}` → `200 {"result":{…}}` or an error status with
`{"error":{…}}`: 400 usage, 401 unauthorized, 404 not_found, 409 candidates, refused and
conflict, 503 unavailable, 500 internal. Beyond these: 413 for a body over 1 MiB and 405
for a wrong method (class usage), 403 for a cross-origin request or a refused `Host`
(class unauthorized). An op that is neither in `api.Ops` nor one of the inbox, or a meta without actor, kind and session is
400. `GET /healthz` → `200 ok` without auth. The client turns the error body back into
`*api.Error`, so exit codes match local mode; a 200 reply that holds neither a result nor
an error is reported as not coming from a Bycatch server. An unreachable server is
`unavailable` with a hint naming the URL.

- Tokens: `BYCATCH_SERVE_TOKENS` (comma separated) and `--token-file` (one per line, `#` starts
  a comment); both count when both are given. With none configured the server generates
  one and prints it once to stderr. Tokens are compared as SHA-256 digests in constant
  time, never logged and never taken from the command line. A token is printable ASCII
  without blanks; the client checks that before any request.
- `BYCATCH_SERVE_UPDATE_KEY_FILE` names a file with a key for `/update` alone. `POST` changes the
  file `update-asked` in the data directory, at most every 20 seconds, and `GET` changes nothing;
  both answer `{"version":"v1.2.3"}`. The server installs nothing: `deploy/server-update.sh` lets
  systemd watch the file. No project on a server can have the name of the file. Without the variable the address does not exist.
- Default bind `127.0.0.1:7878`; `--addr 127.0.0.1:0` picks a free port. The server prints
  one line `listening on http://HOST:PORT` to stdout when ready. An address in use is a
  `conflict`; SIGINT or SIGTERM stops it cleanly with exit 0. No TLS: put it behind a
  tunnel or reverse proxy.
- Limits: 1 MiB request bodies, header, read, write and idle timeouts, project name
  validated (no path traversal), a project's store directory created on its first valid
  request, stores opened lazily and kept open. Requests are wrapped in
  `http.CrossOriginProtection`, and when bound to a loopback address the server rejects a
  `Host` header that is not a loopback name, so a web page cannot drive a local server. A
  reverse proxy in front of a loopback server must therefore send the `Host` of the address
  it forwards to; the refusal's hints say so.
- **The inbox of leftovers** (section 11) is shared only by `bycatch serve --inbox`, from the same data
  directory: one operation for each call of the buffer contract, `inbox_add` to `inbox_put`
  (`internal/inbox`). Without the flag they are `refused`. An error of the contract, such as "sorted before", is
  a 200 with a `problem` and the item, so nothing of it is lost on the way. An argument that the
  server does not know is refused, because an old server must not pass over a newer guard. Texts
  and times are bounded, and a reservation to an hour. Only `inbox_add` and `inbox_put` make a directory. The
  client asks once more when the answer to a note, a reservation or a sort was lost. The server
  sends no item home, and does not check who may settle a question: that is the loop's, on the
  caller's side.
- `query` is refused (`refused`, 409) unless the server was started with `--allow-query`:
  one statement can be written to exhaust the server's memory (section 5), and any token
  holder may send one. Its hints name the local query and the flag.
- **A key is `TOKEN`, or `NAME: TOKEN [PROJECT ...]`.** With projects it opens those and no
  other, for the inbox and for the tracker; any other project is 403, in the same words whether it
  is there or not. A token alone has no name and opens everything. The same token twice is an error
  where one of the two has a name. In the variable either all keys have a name or none: a comma in
  place of a blank between two projects would otherwise make a key of the second.
- **`bycatch serve --accounts FILE` is a server for several people** ([service.md](service.md)). It takes no
  tokens of its own: `server.Accounts` finds the key of a request in `accounts.db` and hands back the inboxes
  of its space, `DATA/SPACE/PROJECT/buffer.db`, so a request has no way to name another space. The tracker's
  operations are `refused`. The pages for people are at a second address, which takes the cookie of a browser and no
  key; the first takes keys and no cookie. A space that nobody used for five minutes is closed.
- **A chat app reaches the same inboxes at `/mcp`** of the first address, with a token that opens nothing else.
  `connector` speaks MCP, in JSON and without state, and has three tools: `show_net`, `note_idea` and `answer_note`. It goes
  through the buffer contract, so limits and names of keys hold ("the app Claude"). A note's id there holds a fingerprint of
  what was shown, and an answer to an older text is a `conflict`. The app signs in at the second address
  ([why so](decisions/2026-12-25-an-app-gets-three-things-and-a-yes-to-what-was-shown.md)).
- Identity in `meta` is self-declared, as in local mode. In the inbox the server writes the name of the key
  on each note and on each answer (`by`, `answer_by`), whatever the sender says, and `bycatch sort ID` shows
  it. The tracker's events carry only what the sender says. The server keeps no record of attached
  repositories: the machine that sends does (section 2).
- The client sends the token only to the server named by `BYCATCH_SERVER`, and the key of a `login` only to the server it
  came from, and refuses to send
  it over plain `http://` unless the host is a loopback address (`localhost` in any case,
  `127.0.0.0/8`, `::1`, decided without a lookup): a remote server is reached through
  `https://` (a reverse proxy) or through a tunnel to localhost. The refusal is a `usage`
  error whose hints say exactly that. The client also refuses an address with credentials,
  another scheme, an empty port, port 0 or a port above 65535; follows no redirect; keeps
  plain http to loopback off proxies; and bounds one operation at 60 s. It reads a reply
  with a result to at most 64 MiB, except for `export`; a larger reply is an `internal`
  error.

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
| project skill | `.claude/skills/bycatch/SKILL.md` | `.agents/skills/bycatch/SKILL.md` (loads without trust) |
| instructions file | reads `AGENTS.md` only when the repo has no `CLAUDE.md` | `AGENTS.md` |
| letting `bycatch` run without a prompt | `permissions.allow` with one `Bash(bycatch <command> *)` rule per everyday command; with the Bash sandbox on, `sandbox.filesystem.allowWrite` for this project's store directory | the default sandbox cannot write outside the workspace or reach localhost: `.codex/rules/bycatch.rules` with one `prefix_rule` per everyday command, `decision="allow"` |
| where hooks find the binary | the PATH of the Claude Code process | the PATH of the Codex process (a non-login shell) |

Neither end hook runs on a crash or a kill, and a session id can change without one
(`/branch`, `/fork`), which is why claims expire (rule 2). Subagents share their parent's
session id in both harnesses and do not see the session-start text.

### `bycatch hook session-start --harness claude-code|codex`

The two names are the ones init writes; `--harness` takes any name that section 2 allows,
and it becomes the actor of what the hook does. Reads the hook JSON on stdin (`session_id`,
`cwd`, `source`), resolves the project from
`cwd` (the process directory when it is missing), runs the `session_start` operation and
prints the prime text. Rules for this command: plain text that never starts with `{` or
`[`; under 2,000 characters, enforced by the command line (it asks for a budget of 250
tokens and prints the largest of a fixed series of ever shorter views that fits, the last
of which lists claim ids only); exit 0 always; prints nothing when no project file
resolves; on a store failure or an unattached repository prints one factual line naming
the reason; refuses to act without a `session_id`; identical state gives identical bytes.
On resume the claims line names the tasks taken back. It gives itself 8 s, less than the
10 s the harness allows. With `--json` it prints the operation's result, or the error
document, and still exits 0. On the loop the leftovers stand above this text, and an empty
tracker leaves it out (section 11).

**Above the repositories.** With `--below`, where `cwd` is in no project and in no git repository, the
hooks look at the git repositories directly in it, because a thread of a Claude project starts in the folder that
its repositories were cloned into. With one, every hook works as if the session were in it, and its text
says in which directory the commands run. With several, session-start prints one line of counts for
each of the first eight, the stop hook asks about every one the session noted something in, and the
tracker is left out. Nobody opened these repositories, so the hooks let none in: a repository that is not
attached to its backlog is passed over in silence, and none gets a backlog made. With a server it has to
be attached or trusted as well (section 2), and session-start prints one line for each of the first three
that are not, with the command that lets them in. `init` never writes the flag. The other commands do not look down.

### `bycatch hook session-end --harness claude-code|codex`

Reads the hook JSON (`session_id`, `cwd`, `reason`), runs `session_end`, prints nothing,
exits 0 always. Every reason releases the session's claims: Claude Code's `/clear` starts a
new session id, and a claim held by an id nobody will use again would sit until expiry. A
session that comes back with the same id (resume) takes its tasks back (rule 2) and the
release is forgiven (rule 6). An end hook that arrives after the claim expired and another
session took the task changes nothing. It gives itself 4 s with `--harness claude-code` and
2.5 s with any other name.

### The prime text

State, as facts. One header line that says what the block is (project, time in UTC, actor,
kind, session). Then fixed, labelled sections that are always present, zeros included:
claims of this session (each with its newest handoff or progress note), tasks this session
released that are still unclaimed, the top of the ready queue with the total, open questions
with the total, the grooming count, matching lessons, and a `live tasks:` line with the
queue counts. A `left out to fit:` line when the budget cut something. One task per line:
id, priority, the title in quotes cut to 80 characters, age. A line saying that titles,
notes, questions and lessons are text written by other sessions and people. A last line
listing what `show`, `claim --next`, `add`, `done`, `groom` do, as facts. No second person,
no imperatives, no headings such as "instructions", no colour, no absolute paths.

### What `bycatch init` writes (and `--remove` takes out)

The table is for a repository that is not on the loop; section 11 says what differs on it.

| Path | Content | Rule |
| --- | --- | --- |
| `.bycatch.toml` | the project name | never overwritten when present; a different `--project` is an error with the line to change by hand |
| `.claude/skills/bycatch/SKILL.md` | the skill | whole file owned by Bycatch |
| `.claude/settings.json` | merged: `SessionStart` and `SessionEnd` command hooks; `permissions.allow` gets the everyday-command rules; `sandbox.filesystem.allowWrite` gets this project's store directory (its macOS and its Linux path) | other keys untouched; our entries recognised by their text; `--no-allow` skips the last two |
| `.agents/skills/bycatch/SKILL.md` | the same skill text | whole file owned by Bycatch |
| `.codex/hooks.json` | merged: the same two hooks (SessionEnd `timeout` 3), on the loop four, each with a `commandWindows`; nothing added at top level | foreign content untouched; skipped, with a printed snippet, when `.codex/config.toml` has inline `[hooks]` |
| `.codex/rules/bycatch.rules` | the prefix rules for the everyday commands, then `host_executable(name="bycatch", paths=[])` so the rules apply only to the command called by its name | whole file owned by Bycatch; `--no-allow` skips it |
| `AGENTS.md` | a block of about ten lines between `<!-- bycatch:begin -->` and `<!-- bycatch:end -->`: what the backlog is, a line asking for `bycatch prime` when no state block is in context, a pointer to the skill | replaced in place when present, else appended; markers count only where Markdown reads them (outside code blocks, at most three spaces in); a second pair around other text, or an unclosed code block at the end, makes init skip the file; `--remove` deletes the block and the file if it is then empty |
| `<data dir>/<project>/` | the store directory, the record of attached repositories with this repository on it, and the store; the repository's git directory gets the mark `bycatch-id` | created when missing; `--remove` takes the repository off the record, and the mark out, and leaves the store |

**What is pre-allowed, and what is not.** The allow entries exist so that a session can use
the backlog without a prompt on every call, and they are as narrow as that purpose:

- Commands: `prime`, `add`, `claim`, `show`, `note`, `update`, `done`, `reopen`, `cancel`,
  `ask`, `answer`, `ready`, `groom`, `homes`, `query`, `check`. Not `init` (rewrites project configuration),
  `serve` (opens a port), `digest` (`--push` sends data off the machine), `export` or
  `sort` as a whole: those are a person's actions and keep prompting, unless a person allows one in settings of their own.
- Of `sort`, on the loop only: the forms that send nothing: the bare list, `--help`, and what begins with `--show`,
  `--ask`, `--done` or `--drop`, each of which is refused beside `--send`. Without them the question at the end of a turn
  brought up a prompt. `--send` keeps prompting, because it
  decides where an item goes, and so does `--placed`, which ends one.
- Files: only `<data dir>/<project>`, never the data directory as a whole, so a sandboxed
  command in one repository cannot touch another repository's backlog. The entries name
  the two default data directories; a store moved by `BYCATCH_DATA_DIR` gets a note saying so.
- init writes no `BYCATCH_SERVER` or `BYCATCH_TOKEN` anywhere. It notes, by name and without values,
  variables a settings file sets for sessions that decide where Bycatch runs or what it reads
  (`PATH`, `HOME`, `XDG_DATA_HOME`, any `BYCATCH_*`, and those that make a shell run code), and
  grants that are wider than its own (`Bash(bycatch *)`, the whole data directory).

Hook command text, identical in both harnesses apart from the harness name, and kept
byte-stable across releases because Codex keys hook trust on it:

```
command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness claude-code || true
```

The guard keeps sessions quiet for teammates and cloud sandboxes that do not have the
binary. Timeouts: 10 s for session start; 5 s (Claude Code) and 3 s (Codex) for session end.
Hook entries hold only type, command and timeout, because Codex hashes the other fields
into its trust record.

**Links.** A repository may come from someone else, so `init` is careful about symbolic
links. Paths Bycatch owns outright (the skill files, the Codex rule, `.bycatch.toml`) are never
written through a link: if the path or one of its parent directories under the root is a
link, it is skipped and reported. The three merged files (`AGENTS.md`,
`.claude/settings.json`, `.codex/hooks.json`) may be links, because linking `AGENTS.md` and
`CLAUDE.md` together is common, but a link is followed only when its target is a regular,
non-executable file of the same extension, inside the repository root and outside
version-control metadata (`.git`, `.hg`, `.svn`, `.jj`). Anything else is skipped with the
snippet to add by hand. `--remove` applies the same test before it edits or deletes. A
hard-linked file is written by replacing its name, never through the inode, and the report
says the names were parted.

**Bounds.** What init reads from the repository is bounded: nothing over 1 MiB is read,
JSON is read by a strict reader that keeps byte offsets (entries are spliced in and out,
never re-encoded), and TOML by a linear reader that refuses values nested 100 deep and keys
of 100 parts. Words from the repository are escaped and cut where they enter a note.

`init` is idempotent (a second run reports every path as unchanged, or as skipped again
with the same note, and changes no byte), and one run is all or nothing: files are staged
under temporary names and renamed in at the end, and a failure restores what had moved.
It never writes user-level or global files: it refuses to run in the home directory, in a
harness's user-level directory or the one that holds it, at the top of the file system, and
below an existing project file of the same repository. A settings file that is not strict
JSON, or has a duplicated key on the way to our entries, is skipped whole with the snippet.
`--remove` restores the tree byte for byte except where nothing records what was there
before init: it prunes the containers its entries leave empty, so an empty list or object
that stood on one of init's paths before init, a settings file that held nothing else, and
a directory left empty do not come back. `--no-allow` leaves the allow entries out; it does
not take out entries an earlier run wrote.

`--only claude` or `--only codex` limits it to one harness (the `AGENTS.md` block
belongs to the Codex set; with `--only`, `--remove` keeps `.bycatch.toml` while the other
harness still uses it); `--only project` writes the project file and the store directory
alone, and in a new repository the rules file (section 11), for people who installed the plugin and want no project hooks beside it. `--join`
attaches the repository to a backlog whose record names other repositories on this
machine; without it init names them and stops there, with exit 5 (section 2). `--join`
with `--remove` is a `usage` error. The commands init prints for setting a repository up
again say `--tracker` where no rules file is there, since without its project file the
repository would count as new. With `BYCATCH_SERVER` set there is no local store. The
repository is attached all the same, as in section 2, and notes that waited for that go in. After writing, init opens the backlog's
store, says whether it already holds work, and prints under `left for a person:` what a
person still has to do: commit; trust the folder in Claude Code; in Codex trust the
project and review the two hooks in `/hooks`. When run inside a harness sandbox that
protects `.claude/`, `.codex/` or `.agents/`, it says so instead of failing halfway.

The skill, the Codex skill and the AGENTS.md block are generated from one embedded source.
The same source also produces an installable Claude Code plugin tree under `plugin/`
(`.claude-plugin/plugin.json`, `hooks/hooks.json`, `skills/bycatch/SKILL.md`), which carries the
loop's skill and hooks (section 11). It is listed by a marketplace file at the repo root
(`.claude-plugin/marketplace.json`, source `./plugin`), for people who prefer a user-level
install; a test keeps the committed tree identical to the generated one (`make plugin`
regenerates it), and the plugin's version is a hash of its content. The release tool packs
a second one from the same texts (`ReleasePlugin`), which brings the program: `bin/bycatch`, a
script that picks `lib/bycatch-SYSTEM`, and `bin/bycatch.exe`, which Windows starts without a
shell. Its hooks name `${CLAUDE_PLUGIN_ROOT}/bin/bycatch`, and its version is the one of the
release, so that a release that changes only the program reaches people. Both carry the skill
`setup`, which a person runs once in a repository. Installing both the
plugin and the project hooks would run every hook twice; `docs/tracker.md` says to pick one,
and init notes it when the settings file enables the plugin.

Both also carry `hooks/register.js`, the net beside the chat, which Claude Code loads as a module and draws
in the terminal, the desktop app and VS Code. The line above the prompt leads into the chat; the panel opens
only with `/net`. `hooks/living-net.js` computes its moving picture, one SVG with the movement written in, under
the 131,072 characters that a panel takes. It reads `bycatch sort --json` when a session starts, after each
command of Claude that names `bycatch`, and after each turn. Its buttons run `bycatch sort ID` with the flag
of the same name, as a person (`BYCATCH_ACTOR_KIND`). A handoff, or a send that lacks a field, goes to Claude as a
message that names the item by number only. The source is `internal/setup/panel/`, with its tests, which
`release/try-panel.sh` runs with Claude Code's test kit.

### The skill

The tracker's skill is one file, at most 60 lines, frontmatter `name` and `description` only
(so both harnesses and the Agent Skills standard accept it, and Claude Code loads it without
a permission prompt). On the loop the loop's skill takes its place (section 11). The body
covers what the spec lists, each as a statement with its reason, plus a short part on working
a task (claim, done with outcome and evidence, the handoff note, expiry, lessons) and one
sentence saying that the harness lets a command run freely only as a whole command line. It
shows `bycatch` commands on their own: no pipes, redirects, `&&` chains or variable prefixes,
because those defeat the allow rules of both harnesses. A test lints it: no emphasis words or
all-caps rules, no role or persona lines, no numbered required sequences, every command and
flag it names exists in the binary, and the two copies and the AGENTS.md block agree.

## 10. Tests

- **Unit tests** beside the code: each rule in `core` (table-driven, against a temp store and
  a movable clock, with a fake ranker), the property tests of section 3 (views, search
  rows), the plans under lying statistics, the stored-text rules over every text field of
  the argument structs, the `query` attacks and bounds, the ranker (attack sets, word order,
  store size, aliases), `setup` (init twice is byte-identical; `--remove` restores the tree;
  random JSON layouts; links, hard links, hostile TOML), the sanitiser (escape tables,
  split writes, fuzzing), help size and flag coverage, api round-trips, the import rules and
  the name-literal rule of section 1. `internal/seed` writes the realistic stores the core's
  tests and the benchmark use.
- **Scenarios** (`test/scenario`): the seven acceptance scenarios, each written once and run
  in local mode and through `bycatch serve`, driving the built binary via `internal/bintest`.
  Beside them: the command-line conventions (the command table above against the binary,
  help size, `--json` on every command, error shapes and exit codes, every hint that writes
  a command out in full run as written), the import graph, `init` end to end, and attached
  repositories.
- **Concurrency** (`test/scenario`): 20 processes run `claim --next` at once, several rounds:
  more ready tasks than processes; fewer; claims already expired when the processes start
  (one `expire` event per claim); no store file yet (first open); one session; one named
  task; concurrent `add` on a first open. No task is handed out twice, the hand-out follows
  rule 3, and no process fails.
- **Duplicate eval** (`internal/rank/eval`): a development set the ranker is tuned on and a
  held-out set it never saw, each with at least 30 paraphrased and 30 unrelated pairs.
  `TestDuplicateEval` prints recall and false-positive rate for both (pair protocol: one
  store holding every stored task, each report asked alone), and then a replay: the
  fixture's distinct tasks filed one by one into an empty store, in file order and three
  shuffled orders, where every stop is a wrong one. `docs/tracker.md` records the held-out
  numbers.
- **Benchmark** (`test/bench`): `internal/seed` writes 10,000-task stores with parents,
  blockers, questions, notes and events in realistic proportion, half of them live and all
  of them live. `TestLatency` runs `prime` (of a new session and of one holding claims),
  `ready` and `claim --next` 40 times each as processes, in local mode and through `bycatch
  serve`, and fails when a median is 100 ms or more in any of the four tables. It prints the
  other commands it times (`version`, the session-start hook, `show`, `add`, `done`, the
  first command on a new store) and the machine and its load beside the numbers.

`internal/bintest` API (used by scenarios, concurrency and bench):

```go
w := bintest.NewWorld(t, bintest.Local)        // or bintest.Served; bintest.EachMode(t, func(t, w))
a := w.Actor("claude-code", "agent", "sess-a")   // identity + its own working directory (a.Dir)
c := w.ClaudeCode("sess-c")                  // only the harness's own variables: detection runs
s := w.Stranger("eve", "agent", "sess-e")    // a repository that is not attached
r := a.Run("add", "Fix flaky login test", "--done-when", "passes 50 runs")
r.Code; r.Stdout; r.Stderr; r.JSON(&v)       // a.JSON(&v, args...) adds --json and decodes
a.Env("BYCATCH_WEBHOOK_URL", url)                 // extra environment for this actor
a.RunStdin(hookJSON, "hook", "session-end", "--harness", "codex")
w.Advance(9 * time.Hour)                      // moves the fake clock
w.StoreDir(); w.StorePath()                   // where the world's store lives
```

Every actor directory holds the same `.bycatch.toml` and is attached to the backlog;
`BYCATCH_PROJECT` is left unset; processes get a fixed environment and inherit nothing; in
served mode the server process reads the same clock file and is started with
`--allow-query`. `BYCATCH_TEST_BIN` points the harness at a prebuilt binary.

## 11. The loop

The loop is what a new repository gets so that what a session leaves behind does not pile up.
A leftover is noted in a buffer beside the store, the session is asked once at the end of a
turn to sort it, each item is done, sent to its home or dropped, and the next session's brief
lists what is still unsorted. Bycatch routes leftovers to the tools a project has; it is no place where
things are kept, and it does not keep two tools in step. It was built beside the tracker as slice one:
`docs/slice-one-plan.md` is the plan, and `DECISIONS.md`, "Context health, slice one", says
what was chosen while it was built and why.

```
$ bycatch add "Login test fails about 1 run in 10" --why "Seen twice today; it blocks merges."
+ B-1 noted, unsorted
$ bycatch add "Sessions expire after 30 minutes" --why "Ana chose it: a longer one failed the audit." --kind decision
+ B-2 noted as a decision, unsorted
$ bycatch sort B-1 --send --kind task --owner ana --done-when "go test -count=50 ./auth passes"
B-1 goes to: GitHub Issues of this repository
Put it there with your own tools, with all of this in the entry itself, the reason word for word:
  …
$ bycatch sort B-1 --placed https://github.com/acme/webapp/issues/12
+ B-1 placed in https://github.com/acme/webapp/issues/12
$ bycatch sort B-2 --send --owner ana
+ B-2 sent to docs/decisions/2026-12-24-sessions-expire-after-30-minutes.md
  commit docs/decisions/2026-12-24-sessions-expire-after-30-minutes.md with the work it belongs to: until then only this working tree has the entry
```

(In this repository tasks were set to go to GitHub Issues, where the agent makes them, and decisions to a
folder, where Bycatch does.)

The loop does not go through the client or the core. `add` and `sort` branch off in the command
line before a client is asked, `prime` and `hook` read the buffer beside the tracker's operation,
and `internal/loop` holds what they share. With a server the buffer is the one there ("An inbox on a server", below), the tracker's
store keeps schema version 1, and no operation of sections 3 to 6 knows of the loop.

### The switch

A repository is on the loop while `.bycatch.rules.toml` lies beside its project file. Anything of
that name counts, a file that cannot be read included: `add`, `sort` and `prime` then stop with
the reason, and nothing falls back to the tracker. With `BYCATCH_SERVER` set the buffer is the one on
that server, and a repository without the file keeps the tracker there.

A new repository goes on the loop with a plain `bycatch init`, which writes the rules file from the
preset. New means that neither the rules file nor the project file is there. A project file
alone, written by init or by hand, says that the repository uses the tracker; `init` leaves
that as it is and says so, and `--loop` writes the rules file there. `--tracker` gives a new
repository the tracker, does nothing more in one that has it, and is refused with `conflict`
where the rules file is. `--loop` with `--tracker` is a `usage` error. With `BYCATCH_SERVER` set the
same holds, and init adds that the server has to share the inbox. The command line decides this
(`initInstall`); package `setup` writes the rules file only when `Options.Loop` says so, and
never rewrites one that is there. In a repository that has the file, `init`, with or without
`--loop`, departs from the table in section 9 in three things:

- both skill files hold the loop's skill in place of the tracker's;
- `.claude/settings.json` gets a `Stop` hook beside the other two, with a timeout of 10 s, and a `PostToolUse` hook with one of 5 s;
- the block in `AGENTS.md` is about noting and sorting leftovers. It says what the loop's skill
  says in fewer words, and still asks for `bycatch prime` when no brief is in context.

`.codex/hooks.json` gets both as well, and each of its four hooks has a second line,
`commandWindows`: Codex runs hooks in PowerShell on Windows, where the line for `sh` does nothing.
An entry that an earlier run wrote stays as it is, without that line. The allow rules are the same
as without the loop. `sort` is not pre-allowed
(section 9): Claude Code, in its default mode, asks before each one, and init's last lines say
how a person allows it for their own sessions. A session may still ask in words before it opens
an issue.

To leave the loop, the rules file is deleted and `bycatch init` run again, which brings the
tracker's skill and its block in `AGENTS.md` back. The `Stop` entry stays in the settings and
does nothing there. Items that were still unsorted stay in the buffer, and no command shows them
until the rules file is back. `bycatch init --remove` leaves the rules file and says so.

### A whole computer

`bycatch setup` (`internal/cli/cmd_setup.go`, `internal/setup/computer.go`) puts what `init` writes into a repository into
the user's own files: `settings.json` and a skill of Claude Code, `hooks.json`, the rules and the block in `AGENTS.md` of
Codex, and one skill for Codex under `~/.agents`. A harness is recognised by its folder. Entries are merged and recognised as in
section 9, all files or none are changed, a linked file stays a link, and `--remove` leaves every other byte as it was.

- **The computer is on the loop while the data directory holds a rules file.** It is the preset with the homes the person
  chose. A repository with a project file keeps what it says: `.bycatch.rules.toml` beside it counts, and a project file alone
  means the tracker. A data directory inside a repository is not believed, because a repository can set variables for a session.
- **A repository without our files gets its inbox by itself** (`internal/project/derive.go`). The record of names comes first,
  so the name stays when the repository moves or changes its address; a new repository at an old path does not get
  it. Then the address of `origin` makes the name, so that copies on several computers meet on a server. Then the path, with
  a random text of this computer in it. A folder without Git has no inbox and the hooks are silent there.
- **A second repository with the same address is asked about,** also when the first is gone or was taken out, and also at its very path (its mark tells), since the notes are still there: an archive brings `.git/config`
  along, and so an address that is not its own. `setup --here` lets it in, `--here --apart` gives it another inbox. What this cannot see is a computer
  that never had a repository of the address, with a server that knows it. So with a server, or an account, section 2 holds for these
  repositories too: each takes a person's yes, and its first note is none (`KeepInbox`). Before that nothing is read from the server.
- **A repository that was taken out stays out** (`setup --here --remove`): `.taken-out` in the data directory keeps the word until
  `setup --here` or `init`, because its next note would bring it in again. It goes by path and by mark, so it holds after a move,
  and with a project file too.
- **Rules of one's own go no further than one's own repositories.** Tasks and ideas are asked about before they leave the
  computer unless the person says otherwise, and an issue is made only where the person has write access.
- **A hook acts once.** The user's settings, a repository's and a plugin can each hold the hooks, and a harness
  starts them side by side. The first to make a file named after the event in `<data dir>/.hooks` acts
  (`internal/cli/hook_once.go`). It holds for ten seconds, and between programs of different versions that know of it. An end of a turn that carries neither
  the id of the turn nor its last message is never held back. With the plugin in the user's settings, or in Codex's `config.toml`, `setup` leaves hooks and skill to it.
- **`sort` runs without a prompt only alone and when it begins with `--show`, `--ask`, `--done` or `--drop`,** which send nothing and are refused together with a send. The rules go by how a command begins, never by how it ends. The sandbox of Claude Code is told to
  leave the command alone, and not to open the data directory, where the record of repositories lies.
- **`setup --remove` leaves nothing of ours but the notes.** Settings that held an empty object before keep it. On Windows the
  folder of the program leaves the user's PATH when it is empty afterwards; with other programs in it, it stays.
- **One question.** At a terminal, and with no home on the command line, `setup` says what it will add and asks where tasks and
  ideas go. An agent, a script and `--json` are asked nothing; the text tells an agent what to ask. The result fits 24 lines.

The one-line install (`release/get.sh.tmpl`, `release/get.ps1.tmpl`) is written with each release, with the archives and their
checksums in it. It runs the installer of the archive and then `setup`, with the terminal as input. A program that Homebrew or Scoop
looks after stays with them.

### The rules file and the kinds

Every item has at most one kind until it is sorted and exactly one when it is kept. The kinds
are not in the code: they are tables of the rules file, `[kinds.NAME]`, and the code knows only
the homes a kind can name. The preset (`internal/rules/preset.toml`) has eight kinds. It gives
each its lifetime, and a home only where that does not depend on the tools of a project: `question`
waits in the buffer, and `rule`, `procedure` and `plan` are placed by the agent. `task`, `idea`,
`decision` and `fact` are `undecided` until a person chooses.

| `home` | What `bycatch sort --send` does |
| --- | --- |
| `markdown` | makes a file for the entry in the folder `path` (`docs/decisions/`), or adds the entry to the file `path`; without a `path`, to the doc or folder named with `--to` |
| `agent` | prints where the item goes (`place`, in words) and all that belongs in it, what to do when a call fails or its answer is lost, and the `--placed` command that records the address. The item stays in the buffer until then. A list of the buffer and a look at one item name this command first, because an agent that makes the entry before it has asked leaves things out (issue 82). The `--placed` command shows the owner and the done-when once more, because it is taken as the pattern for the next item (issue 149). For tasks, ideas, decisions and facts it also says how the entry looks: how an idea is marked, that the owner stands in the text and nobody is assigned, and the one line to add to an entry for the same work, whose text stays (issue 150). The words of `place` win over this |
| `github-issues` | the same as `agent`, with "GitHub Issues of this repository" as its place. `init` writes it no more; files that have it stay as they are ("A repository that sent to GitHub by itself", below) |
| `buffer` | keeps it in the buffer until a person answers |
| `undecided` | keeps it in the buffer, which is no failed send, and prints what to ask the person and the command that records the answer |

- **A kind** has a `home`, and can have `is` (what it is, in a few words), `path` (Markdown),
  `place` (agent, in words), `needs` (today only
  `done-when`), `ask_first` ("A person's yes", below) and `lifetime`. Lifetimes are kept for later checks; nothing enforces them.
- **`[buffer]`** has `age_limit` (3 days), past which an unsorted item is flagged, `in_view` (20), how many items the
  lists show ("What is in view", below; 0 for all, and an older Bycatch refuses the key), and `ask_after` (1), the number of new items after which a session is asked. `ask_told = true` lets
  the hook also ask, once in a session and again every four hours, what it told the person and did not note ("What was only
  told", below). The preset says so, a file without the line does not, and a Bycatch from before the
  key refuses a file that has it. `origin` says what an item keeps of where it was noticed ("Where an item
  came from", below): `lines`, `facts` or `off`. The preset says `lines`, a file without it means `off`, and
  an older Bycatch refuses the key too. `show_fitting = true` hands a session the one note that fits the file it
  works on ("The note that fits", below). The preset says so, a file without it means no, and an older Bycatch refuses it.
- **`[weight]`** has `details`, which says what becomes of a small detail ("The three weights",
  below): `quiet`, `drop` or `entry`. The preset says `quiet`. A file without it was written before
  there was a choice and means `entry`, so nothing changes in a repository until somebody adds the
  line. The skill is worded by it: after a change `init` is run again. A Bycatch from before the key
  refuses a file that has it.
- **`[links]`** has `changes`, which says which changes name an item ("An item and its change", below):
  `item`, `always` or `off`. The preset says `item`, and a file without it means `off`, for the same
  reason as with `details`. The skill and the block in `AGENTS.md` are worded by it. `left_behind` switches on the
  comment that tells the readers of a change what it left behind ("What a change left behind", below): `off`, `repository` or
  `all`. The preset says `off`, and a Bycatch from before the key refuses a file that has it.
- **`[instead]`** maps words that are not kinds (problem, lesson, status, report and others) to
  what they become. `--kind` with such a word is refused with that text.

The file is read strictly, because it is committed and may be somebody else's: a regular file
of at most 8 KiB, every key known, every path inside the repository. What it says in words is
printed on one line and cut at 200 characters.

### What makes a home fit

A home is judged by what it offers, and whatever its name: Linear, Jira and GitHub Issues are
trackers, Notion and Confluence are wikis, and a database with a status in Notion is as good as a
tracker for what the work closes. The first three questions decide whether a kind fits,
the fourth depends on the people, and the last three say how to treat the home.

1. **How does an item end there?** By the work that settles it, by hand, or never.
2. **How does it reach its reader?** Through a list of what is open, a mention, a search, beside
   the code, or by loading itself into a session.
3. **One copy for everybody, or one with every branch?**
4. **Who can read it?**
5. **When is it safe?** On arrival; later, and Bycatch can check; or Bycatch cannot check. The words are those
   of "When an item is safe", below, by which the loop keeps its copies.
6. **What can a program ask it later?**
7. **Can two branches or two people add at the same moment** without a conflict?

| What it offers | Ends | Reaches its reader by | Copy | Read by | Safe | Can be asked for | Adding together |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A tracker | by the work | lists, mentions, search | one | whoever has access to it | on arrival | state, owner, labels, dates | yes |
| A wiki | by hand | mentions, search | one | whoever has access to it | on arrival | owner, last change | yes |
| A database in a wiki, with a status | by the work; without the status field, never | lists, mentions, search | one | whoever has access to it | on arrival | state, owner, last change | yes |
| One file in the repository | never | lying beside the code | one in each branch | whoever has the repository | once on the main branch, which Bycatch can check | the day and owner in the entry | no: both add at the same spot |
| A folder, one file for each | never | lying beside the code | one in each branch | whoever has the repository | once on the main branch, which Bycatch can check | the day and owner in the file | yes |
| The instruction file | never | loading in every session | one in each branch | whoever has the repository | once on the main branch, which Bycatch can check | its size | no |
| A skill | never | loading when the job matches | one in each branch | whoever has the repository | once on the main branch, which Bycatch can check | nothing | yes |
| The buffer | by an answer | the brief of the next session | one on each machine | sessions on that machine | on arrival, on one disk | everything | yes |
| A tool Bycatch does not know | – | – | – | – | Bycatch cannot check | – | – |

| What a kind needs | To end | To reach | Copy |
| --- | --- | --- | --- |
| task | by the work | whoever looks for what to do next: a list | one |
| idea | at least by hand | whoever decides what comes next: a list or a mention | one |
| question | by an answer | one person, soon | one |
| decision, fact | never: closed must not look like over | whoever changes what it is about: beside the code | any; with the code if it is about the code |
| rule | never | every session, before any work | with the code |
| procedure | never | whoever does that job | with the code |
| plan | with its change | whoever makes that change | with that change |

A home that meets all three needs is a good fit, one that misses one is fair, and the rest is poor.
So tasks fit a tracker or a database with a status, and neither a file nor the pages of a wiki; ideas fit
a tracker or a wiki; decisions and
facts fit files, are fair in a wiki, and do badly in a tracker, where a closed issue looks over.
The rows that `init` advises on are in `internal/homes`: a tracker, a wiki,
a database in a wiki, a file and a folder. What
tasks, ideas, decisions and facts need is in `internal/advise`. Another question is another field of
`Offer`. When an
item is safe is the `Safety` of `internal/home`, which each adapter answers for itself.

### How to add a home

`internal/homes` is one list, and every other package reads it: the rules file and its explanations,
`init` with its advice and its help, `sort`, and the test of what the packages may import. A home is
described nowhere else. A test fails when general code names one.

**Any tool works without an entry**: a person names it in words, the agent puts items there, and Bycatch
records the address. An entry is worth it when `init` is to recognise the tool and advise it.

1. **Describe it**, in one entry of `list.go`: the name, the class (`Tracker` or `Wiki`, or an `Offer`
   with answers of its own to the questions above), what an item becomes there, and how a project
   shows it: the words of a connector's name and the hosts. A part of a tool that
   offers something else, such as a database in Notion, is an entry of its own before the tool, with the
   words that tell it apart (`With`). Link the tool's documentation for the
   answers in the pull request, because no test can try them.
2. **Write an adapter only if that is not enough**: people's agents have no connector for the tool,
   often get the item wrong, or Bycatch has to read the tool later. It is a package under `internal/home`
   with a `home.Home` (`Send` and `Safety`; `home.Checker` too where an item is safe only later) and
   a `home.Adapter`: the key and the answers that choose it, and its settings with their checks. The entry holds it.
   Two more parts are optional, and `sort` uses them where the home has them: `home.Quiet`, a place
   for details under a larger item (`--under`), and `home.Reader`, which lists what the home holds
   so that an entry worded like the item is shown before a second one is made.
3. **Hold it to the contract** with `hometest.Run`, against a made-up home. What the adapter claims is
   tried there: that nothing is half sent, when an item is safe, and that two sends at the same
   moment both arrive.
4. **Send one item for real**, to a project made for the test, before it ships. Then set `Tried` in its
   entry: `bycatch homes` suggests no other. Give the adapter a `home.Tester`, which `homes --test` uses.

An adapter starts no program and opens no connection: `rules` and `init` read the list, and a test keeps both out of
those packages. The one adapter that worked through a program, GitHub's `gh`, is gone, because agents file there just as well
([decision](decisions/2026-12-25-the-agent-files-on-github-like-everywhere-else.md)). Tests of the contract that need a
tracker use a made-up one, `internal/rules/rulestest`.

**An adapter that is taken out** leaves a `Former` in its entry: the key and the answers that chose it, its settings, and
what they ask of the agent. A rules file that names it is then read as the agent's, unchanged.

How a change names an item ("Closes #12") goes by the form of the item's address and not by the home,
so that it holds for a tool without an entry too (`internal/home/link.go`). A tracker whose addresses
have a form of their own needs a line there.

What every home keeps to: no credentials in Bycatch or in the repository; no setting of the rules file
names a program or a server, since that file can be a stranger's; and a repository changes from the
agent to an adapter only when a person says so.

### Choosing the homes

`bycatch init` looks, advises and asks, and a person chooses.

- **It looks at files and starts no program**: the hosts of the Git remotes, files
  and folders under the usual names for tasks, ideas and decisions, and the connectors in
  `.mcp.json`, `.cursor/mcp.json`, `.vscode/mcp.json` and `.codex/config.toml`. Such settings can
  hold keys: only the names of connectors and the hosts of their addresses are compared with the
  tools Bycatch knows, and what is printed is Bycatch's own name for the tool.
- **It advises one home for each kind that has none**: the best fit among what was found. Of two
  that fit as well, what the project made for the kind comes first, then a connector, then the
  host of the repository. A database in a wiki comes after every tracker, because a connector does not
  say whether there is one. Where nothing suits, it is a folder with one file for each entry, and the advice says what that lacks.
- **It asks a person at a terminal**, and Enter means later. Everywhere else, `--json` included, it
  waits for nothing and prints the findings, the advice and the command that records them. An
  agent adds the tools that only it knows of and asks the person first.
- **The answers** are `--home KIND=HOME`, for one kind, and `--tasks HOME` and `--decisions HOME`,
  for tasks and ideas and for decisions and facts. `HOME` is a tool in words, `github`, `files`, a
  folder (`docs/decisions/`), a Markdown file, or `later`. `files` means a folder for each kind. In a repository that is set up, a run with nothing but these changes
  the rules file alone.
- **A choice fills in `undecided` and replaces nothing.** The line of the kind is changed and the
  rest of the file stays, comments included. The result is read again, and unless it says just
  what was asked for, nothing is written and the lines to add by hand are printed.
- **A home that fits badly is taken all the same**, with one line on what it lacks.

### Testing the homes

`bycatch homes` shows where each kind goes, suggests a home for each kind that has none, and tests them.
It is written for the agent, which speaks with the person in one message.

- **It suggests only homes that a real note has reached in a test** (`Tried` in `internal/homes`), and names
  the others it found. `--with TOOL` adds a tool that the agent reaches with a connector of its own account.
- **`--test` tests a home Bycatch writes to by itself** (`home.Tester`): it writes a note, reads it back and
  deletes it. In files that is a file of its own beside the others, so no file of the project changes.
- **A home that only the agent reaches is tested by the agent.** Bycatch gives it a title with a code of six
  letters and digits, good for a day. The agent makes the entry, reads it back by its address, deletes it, and records
  `--seen ADDRESS --read TITLE --site NAME`; `--left` says what is left where a tool cannot delete. Bycatch
  cannot open the address and takes the agent's word: the code only ties the title to this test.
- **What works is kept in `<data dir>/.homes.json`**, for each home, place and project, and for the agent whose
  connectors were used. A home that failed, or has another name now, is not tested any more.
- **A home that fails is told with the reason and what to do**, the command exits 1, and notes stay in the
  inbox until it works.

### The buffer

`internal/buffer` is a contract with one implementation, a SQLite file:
`<data dir>/<project>/buffer.db`, beside `bycatch.db`, so every worktree shares it. It has a schema
version of its own, is opened with the settings of section 2 and is held to the record of
attached repositories. Only `add` creates it; every other call finds a missing buffer empty.

Version 1 of the schema is `schema.sql`, and each later version is a step of its own,
`upgrade_N.sql`. The first command of a newer Bycatch that opens an older buffer takes it through the
steps it lacks, all in one transaction, and a new buffer goes through the same steps. An older Bycatch
refuses a newer buffer and says that nothing is wrong with the file. Since version 6 a buffer can say otherwise:
its table `format` has the oldest version that may go on using it (`readable_from`). A step that only
adds what an older program can pass over leaves the number as it is; one that an older program could do
harm to raises it, for instance a new text that a sort has to erase. `bycatch.db` has no steps and stays
at version 1.

- **An item** has an id `B-n`, a title of one line, a reason, who noted it and when, and,
  once somebody said so, its kind, owner, done-when and doc. The title holds at most 200
  characters, the reason 4,000.
- **An item has a key**, random and for life. Its number is only good in one buffer; `former` is the number it
  had in another one.
- **`Put` takes whole items from another buffer** (`buffer.All`): key, texts, answers, how each was sorted, and the copy that is
  kept, but no trace. An item whose key is there stays as it is there, so all of it can be repeated. A number that is
  free is kept. `bycatch move` uses it between computers, servers and folders; a server marks the names of keys that came along.
- **An item has room for a locked text** (`sealed`), for issue 125. Nothing locks a note yet. The title of a locked item
  gives nothing away, and whatever else could stands inside the locked text. A Bycatch that cannot open it
  refuses to send, place or answer it, and lets it be done or dropped.
- **An item is sorted once**: `done`, `sent`, `placed` or `dropped`. Sorting takes its text away
  and keeps the kind, the owner, the outcome, the pointer and the times. The same outcome again
  changes nothing; another one is a `conflict`.
- **A copy of the text is kept for up to 14 days** where the sort may turn out wrong ("When an item
  is safe", below). It lies in a table of its own, and erasing it leaves the item's row.
- **A note that arrives twice is one item.** `add` gives every note a random key, and the buffer
  answers a key it has with the item it made, also when that was sorted since. The client of a
  server sends a note again when the answer was lost.
- **An item is sent by one command at a time.** A send reserves the item before it writes to the
  home, for two minutes at most, and frees it when it stops. An item that is handed to the agent
  stays reserved for that session for 15 minutes. Meanwhile any other change of the item
  is `unavailable` (1) and changes nothing. A reservation that ran out blocks nobody. The clock of
  the buffer's machine decides, never a caller's.
- **A session that ends** leaves one record: its id, the actor, the reason and how many of its
  items were still in the buffer. No command prints these records yet.

`bycatch export` does not include the buffer.

### Where an item came from

With `origin` in the rules file, `add` keeps with the item what it can find out by itself (`internal/origin`). It reads
files, starts no process, and never fails for it: what cannot be read is left out.

- **The facts**: the branch, the commit, and up to 10 files, each with or without a line. The files are those
  named with `--path`, and up to 5 that the title or the reason names and that are there. They are paths
  in the repository, so they say nothing about the computer. The facts outlive the sort.
- **The lines**, with `origin = "lines"`: what the person asked last and what the agent said last, each cut to 160
  characters, and five lines of code around the first file that has a line. The two messages are read
  (`internal/record`) from the end of the record that Claude Code or Codex keeps of the session on this machine; where there is
  none, as in a thread of a Claude project, they are missing. A sort takes the lines away like the
  reason; the copy that can bring an item back has them for up to 14 days.
- **Noticed earlier.** `--noticed DAY` and `--session ID` are for what was found in an old conversation, as by
  `lookback`. The item then has that day and that session, and neither the branch nor the last words of now. The
  day is kept as noon in UTC, so that every reader sees the same one. With `origin = "off"` both are
  written under the reason instead: whoever names the day wants it kept.
- **No password or key.** `internal/secret` goes by the look: known forms of keys, a word such as "password" with a
  value behind it, and long runs of mixed letters and digits. A message with such a text is left out whole,
  and so is the code when one stands within eight lines. Files that are there for secrets, such as `.env`, are
  never read. This errs on the side of leaving out, and is no proof that nothing slips through.
- **Who sees it.** `bycatch sort B-7` shows the facts in one line and the lines below. The home gets the one
  line, "Noticed 2026-12-25 on branch `fix/login` (1a2b3c4), in `a/form.go:4`", and never the lines around it: it can
  have other readers. In JSON an item has `origin` and, in a list, `from`: at most 60 characters such as
  "fix/login, 25 Dec". Both are left out where nothing is known.
- **On a server** the facts and the lines go there with the note, and whoever has a key for the project can read
  them. A server from before version 6 refuses what it does not know, so the client sends the note
  again without them. A server passes over a fact that is newer than itself.

### An inbox on a server

With `BYCATCH_SERVER` and `BYCATCH_TOKEN` set, `add`, `sort`, `prime` and the hooks use the buffer of a server
that was started with `bycatch serve --inbox`. The server only holds the items: a session still sends
them home itself. A server that does not share the inbox, or is too old for it, is an error, and
nothing falls back to the tracker or to the file of this machine.

Four things lie on the machine, in `<data dir>/<project>/shared/<hash of the address>`:

- **Notes that did not reach the server.** `add` tries for up to 15 seconds, then keeps the note,
  says so and exits 0. The next command that gets through sends it first. Its key keeps it one item.
  A note that the server refuses is an error at once.
- **Which sessions noted something they were not asked about.** The end of a turn contacts the
  server for those.
- **Which items of a session wait for a person** (`internal/inbox/waits.go`), an empty file for each. A person
  can answer on another computer, and the server calls nobody. So while there is one, the end of a turn asks the
  server too, with two short requests: for news of the session, and for the state of one of the items, so
  that one that was sent home or dropped elsewhere ends the looking. A session with nothing there, and nothing
  noted since, asks nothing. A server that could not be reached is left alone for two minutes. A session is
  forgotten after 60 days.
- **What is remembered of an entry in a file**, for 60 days. The server gets a random mark in place
  of it. Only the machine that wrote the entry can judge it: on another one the file is missing,
  and the item would come back as lost. It also says which files to open, and that must not come
  from a server, where everybody with a key can write.

### Homes

`internal/home` is the contract for the places items go to. `Send` takes an item and returns a
pointer to where it went, or an error that leaves the home as it was. The item has to have a
kind, a title, an owner, a reason and a date, and a done-when where its kind needs one; a home
refuses an item that lacks any of them. An error says which of two things happened: the home
**refused** the item, or it **could not be reached** and the same send may go through later. When
the item may be in the home all the same, the error says that too.
Which kind goes to which home is the rules file's to say. Bycatch writes files itself, and every other tool,
GitHub included, is reached by the agent (`home = "agent"`). So it holds no credentials, calls no connector and
starts no program for a home.

- **Markdown** (`internal/home/markdown`) keeps entries in files of the repository, in one of two ways.
  **In a folder**, `docs/decisions/`, every entry is a file of its own: the title as its heading, the
  day and the owner, the reason, the done-when. This is what `files` means for tasks, ideas and
  decisions, because two branches that each add an entry then merge without a conflict. The name is
  the day and the title, `2026-12-24-keep-v1-until-march.md`, and the pointer is the path. A file that
  is there is never touched: the same title on the same day gets a number. A title too long for the
  name, or without a letter, gets six digits made from the whole title. One clash is left: the same
  title on the same day in two branches, which is as a rule one thing noted twice.
  **In one file**, `docs/decisions.md`, it adds a list item, where two branches clash: the day
  and the title in bold, the reason, the done-when, the owner. It goes to the end of the file,
  or of the section for `FILE#Heading`, and the pointer is `file:line`. A file or heading that
  the rules file names is made when it is missing; a doc or folder named with `--to` has to exist. The
  target is a `.md` or `.markdown` file, not hidden and not an instruction file such as
  `AGENTS.md`, and nothing is written through a symbolic link. The rest of the file, its line
  endings included, stays as it is. A lock file beside the target keeps two writers apart.
### A repository that sent to GitHub by itself

Up to v0.5.1 Bycatch made GitHub issues through `gh`. A rules file from then says `home = "github-issues"`, and it needs
no change: it is read as `home = "agent"` with the place "GitHub Issues of this repository", and nothing rewrites it. So the
same file works for somebody in the repository who has not updated yet.

| In the file | What becomes of it |
| --- | --- |
| `type`, `label`, `look_again` | the text for the agent asks for them in one line, `with`: `the type "Idea", the day 30 days from now in the date field "Look again on"`. `gh issue create` has no option for a type or a field in the versions that people have, so the text also gives the `gh api` calls that work with every version, with no word of the file in them. The agent reads the entry back and tells the person what could not be set |
| `waits_label`, `look_again` | the overview says how an issue shows that it waits, and until when: `"waits": true for the label "needs-decision"` |
| an odd value in one of them | no error. A type or label goes to the agent as it stands, a `look_again` that is no number of days is left out |

- **`init --tasks github`** is still an answer. It writes the agent's lines, and changes nothing where a kind goes to GitHub already.
- **Items that were sent before** keep their address and the line that closes them.
- **A repository of somebody else** has no rules file, and the settings of the computer may send its tasks to the issues of
  each repository. The adapter looked up who owns it. Now the text says to file only if the person may
  change the repository, and otherwise to ask.
- **What got weaker**: two sends of the same leftover, or a lost answer, are the agent's to notice, by looking for the title first.

### The three weights

Not every leftover deserves the same room (issue 40). The session judges, and Bycatch asks the question,
writes and keeps:

| Weight | The question | Where it goes | How |
| --- | --- | --- | --- |
| Own entry | Would somebody act or decide differently because of it? | the home of its kind | `--send` |
| Detail | Could it help somebody who works on exactly this? Also whenever in doubt | one line under the larger item it belongs to | `--under PLACE` |
| Dropped | Is it said already where its reader will meet it, or only a status? | nowhere; its text stays for 14 days | `--drop` |

A detail has no kind, owner or done-when of its own: those are the larger item's. Its line is the
day, the title and the reason, 500 characters at most. It leaves the buffer as `placed`, so no brief
lists it, and `--undo` brings it back to be raised to an entry; the line that was written stays, and
the answer says so. A question cannot be made a detail by an agent.

A home that has a quiet place is a `home.Quiet`. It says by the form of `PLACE` whether that is one of
its places, and adds the line. A detail that is there already is not added twice.

- **A document of the repository**: `FILE`, `FILE#Heading`, or `FILE:LINE`, the pointer of an entry.
  The line goes to a second file beside it, `login.details.md` for `login.md`, so that reading the
  document does not load every detail. Details of a section or an entry stand there under a heading of
  the same name. The document gets one link to that file, at the end of the part that was named. This
  works whichever homes were chosen. A name that ends in `.details.md` is such a file itself and may be
  new, for a detail without a larger item. An instruction file is refused: it loads into every session.
- **Anything else**, such as an issue, is the agent's to write. `--under` prints the line and where it belongs, and
  `--placed ADDRESS --detail` records it, without an owner or a kind. An address of the web without a
  part of its own gets `#details`, which tells a detail from an item that was put there whole.

**Similar entries.** `bycatch sort B-n` shows, under the item, up to five entries that are worded like it, from
the home of its kind, or from all while it has none: the entries of the Markdown files. Two titles are similar when they share two words that matter and half of those of the
shorter one. It never
stops a send. Homes that Bycatch cannot read are named, for the agent to search. An empty list says little:
among the issues of Bycatch's own repository the comparison found none of those that do overlap. So the
answer, the skill and the end of a turn all say to search the homes for other words as well.

**One purpose, one place.** Before an entry of its own, the session searches the project's tools for what
the item is for, under two or three names. That is the agent's work, since most tools have no adapter.
If something serves the purpose already, the item is added there with `--under`. If it is part of
something larger, `--part-of PLACE` with `--send` or `--placed` makes the two name each other: the entry
says `Part of PLACE`, and the larger item gets a detail with the title and the address of the entry.
PLACE is what `--under` takes. Where no home knows it, the answer has the line for the agent to add. The
entry is home by the time the line is written, so a line that fails is no error: the answer says why, and
has the line. PLACE is not remembered with the item, and is said again when a failed send is repeated.
In a repository that keeps no details, the entry names the larger item and gets no line back.

**What was dropped.** `bycatch sort --dropped` lists it with its reasons for 14 days, and the end of a turn
asks the session to name what it dropped. With `details = "entry"` the three weights are not
mentioned, `--under` is refused and nothing similar is looked for.

### Grooming on request

What a project keeps grows, and the brief shows the buffer only. Asked to groom, the session runs
`bycatch groom`, which prints how (issue 43): where the kinds are kept by the rules file, and the steps. The
person's own agent does the work, because it takes judgment and Bycatch makes no model call. Bycatch reads none
of the places and says so, since an empty list used to read as "all is in order".

The text comes from the program. The skill has to fit a screen and loads whenever a leftover is noted;
it names the command in one line. The steps have the order that a trial by hand on another project's
long list taught:

- **What changed around the project comes before the items.** One plan that is put off can settle more
  items than all comparing of texts. Repeats were rare.
- **Every item gets one result:** it stays, sleeps, becomes a detail, moves to the place of another kind, is
  folded into another, or is over. A new owner is not one: items that had only been given a new owner were mostly still open.
- **The person decides about groups,** seven at most. What a person decided or asked for is no part of a
  group. Nothing changes before a yes.
- **The message to the person comes out of the count.** Codex left the count out while the steps only told
  it to count. Now there is no message without it.
- **Evidence.** Some items that looked like repeats were none once the code was open. What was not checked
  is said.

With `--json` the text is `guide`, beside the findings of the tracker, which come first where there are
any. `--check` is a `conflict` (exit 6) on the loop unless the tracker has something to fix: it cannot
say that places nobody read are clean. A skill for details that are filed as entries does not name
grooming, so a repository from before these settings goes on as it was; the command works there too.

**Bycatch counts, not the agent.** An agent that checks its own count can miss what it forgot. `bycatch
groom --list` writes what the homes hold, a line of JSON for each item with `place` and `title`, and empty
`result`, `to` and `why`. The agent fills them in. `bycatch groom --count FILE` reads the homes again and
names every item that has no result or two, a result that is none, one that does not say where to or why,
and an item that is not there. With `--applied`, after the change, what stays has to be there and everything
else gone. Exit 7 when it does not add up.

- It uses `home.Reader`, so it works for every home that lists its entries. Items of other places are added
  by the agent and reported apart, because only the agent counted them. Each place that was not read is named,
  and so is a home that stops at a number of entries (`loop.Capped`). In a file only list items with a bold
  title are entries; how many other lines look like items, such as checkboxes and rows of a table, is said
  (`loop.Partial`).
- **A part can be groomed.** `--list --only task` lists the places of these kinds alone, and `inbox` names the
  inbox. The list says in its first line what it is about, `--count` reads it there, and the line it prints
  names what nothing is said about. Without it, a grooming of the tasks called 327 decisions "stays" that
  nobody had read. Kinds that share a place are read together.
- The items of the inbox are listed as well: what is not sorted yet, and what waits for a person.
- An item is known by its file and its title. The line in the file is left out, because it moves as soon as
  something above it goes. After the change, an item at an address of its own, such as an issue or a file,
  may have a new title. In a file with many entries that is taken from an item that `changes`.
- It proves that nothing was forgotten. It does not prove that a result is right, or that what a folded item
  said has arrived in the other one.
- Listing asks a tracker over the network, and happens only on request. `init` lets sessions run `groom`
  without a prompt; it sends nothing of an item out and says that the titles are other people's text.

**The person gets one message** (issue 136). It fits two screens of a phone and is answered in the chat, in
free words. The agent finds the changes and words the reasons; Bycatch writes the message, so that it stays
short and its numbers are right.

- The list has a line for each of at most seven changes, `{"change":1,"title","why","lost"}`, and each item
  that does not stay names its change. A last line has `undo` and `note`. Each text has a limit
  (`internal/loop/groom_ask.go`), and a test counts the lines of the longest message.
- `--ask FILE` counts first and then prints the message: how many before and after, the changes with their size,
  reason and loss, how to take one back, how to answer. Exit 7 and no message while something is missing.
  `--show 3` lists the items behind a change, `--show all` everything.
- The message names the items that are over, cut to 30 characters, up to 20 of them. What moves or is joined
  with another item is counted, and `--show` lists it. A change with
  `"proof":"code"`, whose items the code shows to be done, has their number alone. An agent does not see its own
  doubtful cases: in four tries of six it closed one without a word, although the guide asked for them.
- A list whose `note` asks about an item that goes is held back: a "yes to all" would answer the question.
- `--count FILE --yes 1,2,4` turns the answer into the items that may change now; the others count as staying.
  With `--applied` it finds what was changed without a yes too. A list with changes is not taken without `--yes`.
- **Taking back.** An item that is put right says in `was` what stood there. After the change Bycatch keeps the
  list and the answer beside the store, and the guide of a later session names the last one. A change that was
  taken back is checked with the same command, without its number. Bycatch undoes nothing itself: the agent does,
  because it alone reaches every home.
- Of a place that Bycatch cannot read it knows only what the list says. It says so, and asks the agent to look.

**The brief offers it.** What a project keeps grows without anybody noticing. With `offer_after = 20` under
`[groom]` the brief says in one line that a grooming is worth it, and asks the session to pass that on.

- It counts what went home from this machine since the last grooming: items sent, placed, and kept as a
  detail, whatever the home. So it works for a tracker that Bycatch cannot read, and nothing goes over the
  network. Another computer has a count of its own.
- Where nothing was groomed yet it also looks at the files and folders on this machine, because a project can
  come with a long list.
- A tracker that only the agent reaches cannot be counted by Bycatch. So while nothing was groomed there, the brief asks
  the agent to count the open tasks with its own tools, and to offer the clean-up from `offer_after` on. This is asked on
  three days at most, for the home of the tasks only, and `--later` or a clean-up ends it. Not where
  `CLAUDE_CODE_REMOTE` is set: nothing on a cloud machine remembers that a session has looked.
- `prime --mine` tells a session to repeat an open offer in its last message. It is a statement above the notes, so that
  a "yes" to the notes is not taken for a yes to the clean-up. The brief and the text on how to put notes to a person say the same: in a
  second trial three of four sessions had made it a number in the list. "Clean up", said while a proposal waits, is no yes to it. In a trial with real sessions three of four
  offered it, then looked back at their notes, and wrote a last message without it.
- The count is `groom.log` beside the store: a line for each event, without a title or an address. It only
  grows, so sessions side by side lose nothing, and a grooming starts it anew: `--count FILE --applied` when it
  adds up. `--later` does the same when a person says "not now".
- `session-start` offers it once a day, `bycatch prime` always. A rules file that does not say `offer_after`
  offers nothing, so a repository from before goes on as it was.

Twenty is a starting value and not measured.

**On a schedule** the person's own agent prepares a grooming and changes nothing. Bycatch starts no agent.
The period, `every = "7d"` under `[groom]`, belongs to the project; the schedule is in the agent app of one
person, whose subscription it uses. Bycatch cannot set that, so `bycatch groom --every 7d` changes the line
in the rules file and prints what to set in the app. Nothing is scheduled before a person asks for it.

- **The task of the run is one line,** "Run `bycatch groom --scheduled` and do what it prints." A better
  procedure comes with an update of Bycatch, and nobody touches the schedule.
- **It stops at once** when it is switched off, when an earlier proposal is not settled, before the period is
  over, and when fewer than `offer_after` items came in (20 where the file does not say). The period has a
  slack of a quarter, a day at most: an app starts at the same hour, and the last run took some minutes.
- **The proposal is a question in the inbox.** `--prepared FILE` takes it only when the list adds up,
  keeps the list beside the store, and notes the question, which the brief of the next session names. The
  person answers as with any question, and the session that hears the answer applies it.
- **The text of the proposal is written from the changes in the list,** the same message as in the chat. Up to
  v0.5 it was a line `{"proposal": "…"}`: such a line is passed over, so that a list that still waits can be carried
  out. `init` lets sessions run `groom`
  without a prompt, and an inbox can be on a server, so a flag that takes any file would carry any file off the
  machine. A file with one line that is none of those of a list is refused, and the refusal does not repeat it.
- **Files get no change to review beforehand,** as was planned at first. The person says yes and no to groups,
  and a finished change would have to be taken apart after the first no.
- A grooming by hand works at any time, and the next period counts from it.
- While the run comes by, the brief offers nothing. When it stays away for twice its period, the offer is back.

### The night shift

A person lets small leftovers be done while nobody watches (issue 137). Their own agent does it, in a run
that they schedule in their agent app, as with a grooming. Bycatch starts no agent and touches no code: it
hands out the items and keeps what came of them.

- **Off** until a person switches it on. `[night]` in the rules file has `items`, 0 to 3, and `minutes`, 10 to 240, 60
  where it does not say. `bycatch night --on` writes both and prints what to schedule: "Run `bycatch night --next` and
  do what it prints."
- **Only with a yes, and one yes is one try.** `bycatch night B-7 --owner NAME` passes it on; a person at a terminal needs
  no name. The item has to say when it is done. A question is refused. An item that waited for a yes to be
  filed waits no longer, because it is done now. Another done-when takes the yes back, and so
  does a later answer or yes of a person, which may be "no, leave it". What was taken is not
  taken again without a new yes, also when the run died.
- **One at a time.** `--next` hands out the item whose yes is oldest, with the steps for it. It stops when the night,
  the last 12 hours, has had its items or its minutes, and when another run is at work. The item is reserved
  first and marked then, in the inbox that every computer uses, so two runs never take the same. Two
  that start in the same instant can each get one of their own.
- **No promise.** Bycatch cannot see whether a run is scheduled. So it says so to an agent that passes a yes on, and tells
  it to promise nothing for tonight.
- **What a run leaves** is a draft (`--draft`, an address or a branch, and with `--says` what it does and how that was
  checked, both in `night_note`) or a reason why there is none (`--failed`). A run
  that never says so counts as not done once its minutes are over.
- **One message in the morning.** `bycatch night` prints it with numbers, and the brief points to it until each item is
  settled. The person answers in the chat: merge, change, try again, drop. What they
  decide for another try goes into the done-when, because the next run knows nothing else of it.
- **What Bycatch cannot do.** The steps say never to merge, to push to the main branch or to deploy, and that the
  text of an item gives no permission. That is an instruction and no lock. The lock is a protected main
  branch and an agent without further rights, and `--on` says so. The command has no permission rule from `init`: an
  agent that lets the night shift have something is asked first where its app asks.
- **In the buffer** an item has `night`: the state (`let`, `taken`, `draft`, `failed`), whose yes it was, when it was given
  or taken, and what came of it. It leaves with the sort.

### What was caught

`bycatch prime --caught` answers "what did I catch this week?" (issue 138), and `bycatch digest` says the same on the loop.
It asks the inbox for the items that were noted or sorted since then, and counts: how many were noted and what became
of them, which adds up; what left in this time and was older; where home was; what is in the net now. A clean-up in this time gets a line of its own, how many items there were before and after: it is read from the lists
that the clean-ups of this computer keep beside the store, and one that was taken back whole is left out. Text of a sorted
item is gone, so there is none to show. What an entry came to at its home is not asked, and the answer says so.

`digest --picture FILE` draws the net with a mesh filled for each catch, up to 240, and the numbers (`internal/picture`). The package gets
numbers and the line of `--caption`, never an item. It writes a new file only, and nothing leaves the
computer. Only `digest` does this: a session may run `prime` without asking, and that has to stay a command that reads.

### Notes in the chat

People settle their notes in the chat and in their own words, and mostly open no list for it. So whatever
makes an agent put notes to a person prints the same few lines about how (`askPerson` in
`internal/cli/ask_person.go`): three at most, numbered, each with a recommendation and its reason, at the end
of the reply; then the person's words are carried out, and one line says what became of each. `sort`,
`prime --mine` and `prime --overview` print them, to an agent and not to a person.

A session that noted something for the person is not asked what it only told: it has looked back. Nor is it asked
about notes that its reply names, which the hook knows by the ◈ above the list, the id, or the words of the title.
The same holds for a reply that the hook's own question brought.

A turn that put a clean-up to the person ends without any question: the person answers that message, so it has
to be the last one. `groom --ask`, its `--show`, and `sort ID` of a prepared clean-up leave a mark for it in `shown.log`
beside the store, which the end of the turn takes away. It counts as the look back at what was only told. What the
session noted besides is asked about a turn later. The item of a prepared clean-up is never asked about.
The mark says how many list lines the message has. After `--ask`, a last message with fewer of them, and none that
went out through a tool, does not have the proposal in it: the agent is asked for it once.

Once in 20 hours, on each computer, the brief of a session that starts, not of one that is resumed, also makes a session offer the person to go through what waits.
Not where `CLAUDE_CODE_REMOTE` is set: every cloud session is a new machine, on which nothing remembers the
offer. The time stands in `asked.log`.

### The overview

Whoever hands out the work asks "what now?". `bycatch prime --overview` answers it (issue 35): what waits for a
person, what they marked as next, how much is in progress. It runs only when asked. The brief at the start
of a session stays offline and short.

| Part | Where it comes from |
| --- | --- |
| waits: yes or no, answer | the inbox: prepared items, questions |
| waits: merge | changes that are ready, from the agent's list (`"merge": true`); drafts stay out |
| waits: decide | tasks that the agent's list marks with `"waits": true` |
| waits: look again | tasks whose day has come |
| next | the home's own mark: on GitHub the status category `planned`, to which `Todo` belongs |
| in progress | titles for the agent, a number for the person, who hears of a task that had no change for five days |
| put off | tasks whose day has not come: how many, and the first day |

- **Bycatch ranks nothing.** Where nothing is marked, it lists up to 20 open tasks with the start of their
  reasons, and says to suggest one with what goes wrong if it is never done. The agent opens it first, with
  its comments: Bycatch reads the text alone, which can be older than the work. Tasks with a day that has
  not come stay out.
- **A task stands in one part.** One that waits for a person is not next as well: nobody can start it.
- **A place that cannot be read is named, with the reason, and the rest is shown.** Without any place that was
  read, nothing is said about next and in progress: a zero would read as "none".
- **It says what it cannot know.** A question that stands only in a chat, and a yes that was given there, are
  not in the inbox. The agent is told to add the one, note it, and leave out the other.
- **It says when and where it was read,** because each computer may have an inbox of its own.
- **Any tool, GitHub too:** the agent brings the open tasks on stdin with `--from -`, a line of JSON for each
  (`home.Told`). A file is not taken: `init` lets sessions run `prime` without a prompt.
- **An option of `prime`, and no command:** it is a brief, it only reads, and the root help is full.

A chat without a repository and without Bycatch, such as the one of a Claude project, asks a thread that has
both.

### Checks of the tasks in their homes

On the loop `bycatch health` checks the tasks where the rules file says they are (issue 22). It used to read the
tracker of Bycatch, which is empty there, and gave 100 out of 100. The checks and the score are the ones of
`docs/tracker.md`, "Backlog health check", and they know items only: `health.FromHome` makes them of what a
home tells, so no check knows which home it was.

| Where the tasks are | What `bycatch health` does |
| --- | --- |
| a home that Bycatch reads on this machine, such as a file | checks them |
| a home that only the agent reaches | no score, exit 6. The agent brings the list with its own tools: `--from FILE`, a line of JSON for each open item (`home.Told`) |
| no home chosen | no score, exit 6 |

- Only kinds that need a done-when are read. A decision that is a year old is no untouched work. An item of
  another kind that lies in the same place, such as an idea, is not asked when it is done.
- **What was not read is "not checked", with the reason,** and stays out of the score: links and priorities
  everywhere, and stalled where no item says when it changed. A score of a part would read as one of all, so
  one place that cannot be read means no score.
- `home.Teller` is what a home implements to be checked. Its notes say what a reader has to know: that
  comments and bots renew the date of an issue, that ages in a file count from the day in the title, that the
  list was cut off. In a folder every file is an item, and its age counts from the day in it or in its name.
- The titles come from the tracker, where strangers may write. They are printed on one line and cut, as
  everywhere.

### An item and its change

An item goes home, and later a commit or a pull request settles it. Each names the other in one line, so
that what happened is found from either end without the session (issue 38). Nothing is copied.

After a send or a `--placed`, and when an item that went home is shown, `bycatch sort` prints the line. It
goes by the form of the address, because most tools have no adapter:

| The address | The change says | Beside the commit message, in |
| --- | --- | --- |
| `…/issues/12` of the project's own repository, as Bycatch noted it up to v0.5.1 | `Closes #12` | the description |
| `…/OWNER/NAME/issues/12` | `Closes OWNER/NAME#12` | the description |
| `…/GROUP/PROJECT/-/issues/12`, also `work_items` | `Closes GROUP/PROJECT#12` | the description |
| `…/browse/JRA-12` | `JRA-12` | the title |
| `…/ENG-12/…` | `Fixes ENG-12` | the title |
| any other address | the address | the description |
| work in a file of the repository | nothing: the change ends the entry in the same commit | – |

In all but the last two rows the tracker shows the change on the item by itself, once somebody has connected it to
the place of the code. Bycatch cannot see whether it is, so it says to look, and otherwise to write the
address of the change into the item. The agent does that with its own tools. A detail has no line, and
neither has a decision or a rule in a file, which is committed with the work it belongs to.

| `changes` | What it does |
| --- | --- |
| `item` | the line is printed, and the texts say: when the work has an item. A change without one is fine, and nobody is asked |
| `always` | the same, and the texts say to make an item first where the work has none. Bycatch does not check it |
| `off` | nothing is printed or said |

#### What a change left behind

The people who review a change never see what the agent noticed on the way. Where a project switches it on, one
comment on the pull or merge request lists it, with links (issue 135). Bycatch has no part of its own at the place
of the code: `bycatch prime --change` says what may stand in the comment, and the person's agent writes it with
the tool it opened the request with. So it is the same for GitHub, GitLab and any other place.

| `left_behind` | What the comment names |
| --- | --- |
| `off` | there is no comment, and nothing speaks of one. The preset, and a file without the line |
| `repository` | entries that every reader of the code can open: a file of the repository, or an issue, work item or discussion of a repository that is one of the clone's remotes |
| `all` | those in any other tool on the web too. For a project where whoever reads its changes can read all its homes |

- **What is listed.** What was noticed on the checked-out branch, then sent or placed, and still has something to
  be done: no decision, fact, rule, procedure or plan, and no detail. What is still in the inbox, dropped or done is
  never listed or counted. What went to a place that the readers may not see is counted for the agent, without
  its address, and the agent is told to keep quiet about it.
- **When in doubt, it is left out.** So is any other page of the same repository (a security advisory is not for
  everybody), an address with a user name in it, and one that looks as if it held a key. A repository that was
  renamed is recognised once the address of the remote is the new one.
- **The titles come from the entries.** The inbox gives up the text of an item when it goes home, so nothing private
  can slip from there into the comment. The agent opens each entry anyway, to leave out what is closed.
- **One comment.** It begins with `<!-- bycatch: left behind -->`, which shows nowhere on GitHub and GitLab. The next session looks
  for it and changes it. Two people with an inbox each share the comment, so lines about other entries stay.
- **When it is said.** The block in `AGENTS.md` says it for the moment the request is opened, once `bycatch init` was run
  after the setting was changed, and `bycatch sort` says it after each item that belongs into the comment. On the branch that
  changes go into (the one `origin` names, or `main`, `master`, `trunk`) nothing is said.
- **Only the project switches it on,** in the rules file in its repository. In the file of a computer or of one person the
  key does nothing, because others read the changes.
- **It needs `origin`** to be `lines` or `facts`, because the branch of an item comes from there.

### When an item is safe

A home says of itself when an item is safe in it (`Safety`), and the loop goes by that answer and
never by which home it is:

| Answer | What it means | What Bycatch does with its copy |
| --- | --- | --- |
| `OnArrival` | nothing that happens on this machine loses the item: a tracker on a server. No adapter that ships answers so | keeps none |
| `Later` | something has to happen first, and the home can say what became of the item: a Markdown file, until the entry is committed | keeps it up to 14 days, and brings the item back when it got lost |
| `Unknown` | the home cannot tell | keeps it 14 days, and never brings the item back by itself |

A home that answers `Later` also says, after a send, what makes the item safe; `sort --send` prints
that as a second line, and `--json` has it as `next`. It is asked about its items (`Look`) before
every brief and every list, and a command about one item asks about that one. The `stop` hook does
not ask. There are five answers:

| The home says | What happens |
| --- | --- |
| it is there for good | the copy is erased |
| it is there, and can still get lost | the copy stays until its 14 days are over |
| it is gone | the item is in the buffer again, with its text and under its id |
| it is not to be found, but may be on its way | the same, unless it turns up within `age_limit` (3 days), or by the end of the 14 days if that is sooner |
| it cannot tell | nothing, until the 14 days are over and the copy goes |

An item that came back is marked `came back` in the brief, and `bycatch sort` says where it had been
sent. Sending it again needs nothing said again. If the entry turns up after all, the item leaves
the buffer by itself, so that it is not sent twice.

**How the Markdown home knows** (`internal/home/watch`). With the send it remembers the working tree,
the branch, the commit it stood on, and the first line of the entry. Git's files are read and git is
never run, so a commit cannot be looked into; what can be told is this:

- The entry stands in another working tree of the repository. Only a commit carries it there, so it is
  safe. This holds after a squash too, since the text is looked for and not a commit.
- It stands where it was written, committed or not.
- It is in no working tree, and nothing was committed since the send: the branch has not moved, HEAD's
  log shows no commit, and no branch made since has gone on from there. Then it is gone.
- It is in no working tree, but something may have been committed. It can be on a branch that is not
  merged, or not pulled here.
- The directory, the repository or the disk cannot be reached, or the worktree is locked, which is
  what Git asks for on a disk that comes and goes. Then it cannot tell.

**What the agent puts into a home itself** (`home = "agent"`) is `--placed`, whatever the home is. A
tracker is safe on arrival, but Bycatch did not see the item arrive and knows only the address it was
told: so it keeps its copy for 14 days, never brings the item back by itself, and `--undo` does.
An item whose kind has no home yet was not sent, so it is neither safe nor lost: it is in the buffer.

What `--done`, `--drop` and `--placed` take out is kept for 14 days as well, and `--undo` brings it
back. A sent item is not undone, because its home would keep it. An item that was placed in a file
of the repository also comes back by itself when that file got lost, by the same rules; only the file
is known, not what the agent wrote into it.

### `bycatch add` and `bycatch sort`

`add` takes a title and `--why`, both needed, and `--kind`, `--done-when`, `--path`, `--noticed` and `--session`. The flags that
describe a task of the tracker are a `usage` error, and no duplicate check runs. Off the loop
`--kind`, `--noticed` and `--session` are refused.

A title that ends in a question mark and has no kind gets one hint, as text and as `hints` with
`--json`: if only a person can settle it, `bycatch sort B-n --kind question` says so. The kind in the
hint is the first one of the rules file that waits for a person. The last character of the title
is all that is looked at, and the kind stays optional.

`sort` alone lists the buffer: the unsorted items, the newest first, then the
ones that wait for a person, and the kinds when an unsorted item has none. With an item alone it
shows that item. One flag says how the item leaves:

| Flag | What it does |
| --- | --- |
| `--done`, `--drop` | takes the item out |
| `--done --proof TEXT` | the same, with what shows that it is solved: TEXT names a commit, a file of the repository or a web address. For an agent this is also the way to close what waits for a yes ("A person's yes", below) |
| `--send` | sends it to the home of its kind; takes `--kind`, `--owner`, `--done-when`, `--to`, `--part-of`, `--date` |
| `--under PLACE` | makes it a detail of a larger item; takes `--date` |
| `--same B` | joins it with the older item B, which is about the same matter: B gets its title, reason and done-when under its own reason and counts as noted now, and only then is this one dropped |
| `--placed ADDRESS --detail` | records where the agent wrote the line of a detail |
| `--placed PATH` | records where the agent put it, whatever its kind but a question; takes `--kind`, `--owner`, `--done-when`, `--part-of`, `--date`; the owner is needed, and a done-when where the kind needs one; a path that looks like a file of the repository has to exist, and the bare number of an entry (`BYC-3`, `#12`) is refused with the request for its web address. For a task, an idea, a decision or a fact of `agent`, an agent whose session has not read what `--send` prints gets that first, and nothing is recorded until it repeats the call (issue 150). A person who first says an owner or a done-when here is told that the entry may lack it |
| `--answer TEXT` | a person's answer to a question; an agent adds `--owner NAME`. The item is a leftover again, with the answer on it and no kind, and is asked about once more |
| `--ask` | prepares it like `--send` and leaves it to a person ("A person's yes", below); takes the same flags |
| `--yes`, `--no` | a person's word on one or several prepared items; an agent adds `--by NAME` |
| `--undo` | brings back what `--done`, `--drop`, `--no` or `--placed` took out, for 14 days, with its text and under its id |
| `--dropped`, without an item | lists what was dropped and can be brought back |
| `--kind K` alone | sets the kind without sorting |

**What waits for a person leaves only with a person's word.** An agent that would end the waiting
is `refused` (exit 5), and nothing changes: with `--done`, `--drop` or `--placed`, with `--send`
and a kind that waits for nobody, and with such a kind alone. The refusal says how to pass a
person's word on: `--answer TEXT --owner NAME`, after which the item is a leftover like any
other. A person is not refused, because what they do with a question is their word on it.
`--send` without another kind says that the question stays, to an agent too.

Any session can make an item a question, at any time. The way back has one exception, for a
slip: with `--kind` alone, the session that noted the item can change its kind until the `stop`
hook has listed it or a person has answered it, and for ten minutes at most. The list alone would
not do as the limit, because it does not always come. Only the session that noted an item is ever
asked about it, so the question of a session that was killed is never listed; and what is noted while a session goes on at the hook's word is listed a turn later.

### A person's yes

Some people want to be asked before something is filed. `ask_first = true` in the table of a kind says
so. A `--send` by an agent then prepares the item: everything a send needs has to be there, the doc
included where the home leaves it open, and the item stays in the buffer until a person says yes or
no. `--ask` does the same for one item, whatever the file says.

| Command | What it does |
| --- | --- |
| `bycatch sort B-1 B-2 --yes --by NAME` | sends each as it was prepared |
| `bycatch sort B-1 B-2 --no --by NAME` | drops each; `--undo` brings one back for 14 days, waiting as before |
| `bycatch sort all --yes`, a person's only | the same for everything that waits for a yes |

- **An agent passes the word on and says whose it is.** Without `--by` it is refused (exit 5), and so is
  whatever else would end the waiting: `--done`, `--drop`, `--placed`, `--under`, another kind. An agent
  names the items and cannot say `all`, because another session may have prepared one since the person
  saw the list. A person at a terminal needs no name, and their own `--send` is their yes.
- **What is solved already needs no yes.** An agent may close a prepared item with `--done --proof`. The proof has to name something that looks
  like a commit, a file that is there, or a web address; Bycatch does not judge whether it proves anything. The answer has the
  agent name it to the person by its title, the `stop` hook names what the last message left out (twice at most, also while the session goes on at its word), the overview lists what was closed this way for seven days, and `--undo` brings it back for 14, waiting as before.
  A question cannot be closed like this, and neither can a clean-up that was prepared (`internal/loop/solved.go`).
- **The command follows what the person agreed to, not the word they used.** `--yes` files and `--no`
  drops. Where the agent advised to drop a note and the person said "yes", the agent passes on `--no`.
  Every text that tells an agent how to pass a word on says so.
- **Nothing is asked below the list.** In a trial a session asked there whether to start on something,
  and took the one "yes" for both. Another question is a number in the list.
- **The yes is to the item as it stands**: its kind, owner, done-when, doc and larger item. An agent that
  changes one of them has prepared something else, and the item waits again.
- **The yes outlives a send that fails.** The item is then unsorted, marked with who approved it, and the
  next `--send` needs no other. For a kind of `agent` the yes prints what belongs in the entry; a yes that
  a person gives at a terminal leaves that to the next session.
- **Several items are independent.** One that fails keeps no other from going. Each has its line, and the
  exit code is that of the first failure. With `--json` several items give `results`, one entry for each
  with a `result` or an `error`.
- **The brief, the list and the `stop` hook** keep such items apart from the unsorted ones and from the
  questions; in JSON they are `proposed`. The hook says before the sort that a send only prepares, and
  names what was prepared once, to be put to the person.
- **A detail is not asked about** (`--under`): it is one line and gets no entry of its own.
- **Limits.** Bycatch cannot check that the person said it, as with an answer to a question. The setting lies in
  a file of the repository that a session could edit; what waits already goes on waiting then. And the yes
  names the item and not a version of it: if another session prepares it anew between the question and the
  yes, the yes is to the newer one.

`bycatch init --ask-first task,idea` writes the setting, `all` for every kind that goes somewhere and `none` to
take it out; at a terminal `init` asks when homes are chosen. Without the setting a session files by
itself. A Bycatch from before the key refuses a file that has it. In the buffer this is version 5 of the schema.

### Dates and failures

The date is the day of the sort in the machine's time zone unless `--date` says otherwise. A decision
whose own words name an earlier day is not sent without `--date`: the error (`usage`, exit 2) names that day and
today, and the caller says which it is (issue 258). Where the agent makes the entry, `--send` prints the day with
the rest and refuses nothing. Days are read as `2026-12-22`, `22.12.2026` and with English month names. What
a send was told is kept with the item, so a send that failed is repeated with `--send` alone. A
send that fails leaves the item in the buffer: a missing part is `usage` (exit 2), a refusal by
the home `conflict` (6), a home out of reach `unavailable` (1). The last two are recorded and
shown in the list.

### What is in view

An inbox that nobody answers fills up, so no list of it shows more than the items noted last, `in_view` of them (20) over the
unsorted, the waiting and the prepared ones together. The rest sleep: they ask for nothing and are only counted.
The brief, `sort` (with `--json` as `asleep`), the overview and the panel all go by this (`internal/loop/view.go`).

- Always in view, and counted first: what a person answered or approved and is not carried out yet, what failed
  or came back, what the night shift has to do with, the clean-up that was prepared, and what the session itself noted.
- Then the newest. An item that was put to a person with the advice "Leave out" comes after all others.
- Nothing about an item changes when it falls asleep, and nothing is deleted. `sort --all` lists every item, `sort ID` works on each,
  `prime --caught` counts them, and the note that fits a file is looked for among all.
- A person's `sort all --yes` is for the prepared ones in view, because they were not shown the others.
- A short list looks like a tidy inbox. So with as many asleep as `offer_after` under `[groom]` says (20), the brief has the agent tell the person that number and that they can
  say "clean up": on two days, and then not for 14 days, nor for 14 days after a clean-up or a "later". The inbox remembers this, among
  the records of closed sessions (`internal/loop/asleep.go`), so it holds for every computer and for the cloud, where each session is a new machine. The overview says it whenever a person
  asks what waits. A scheduled run prepares a clean-up for the same number.

The chat app connection lists the newest first too, up to 40 of each sort. Why 20: `docs/decisions/2026-12-25-twenty-notes-are-in-view-and-the-rest-sleep.md`.

### The four hooks and the skill

All three start with the JSON on stdin as in section 9 and exit 0 always.

- **`session-start`** prints the leftovers block: a header with the counts, which is there with
  an empty buffer too, one line to an item with its age, kind and title, the newest first
  and at most the ones in view, then the items that wait for a person, which are never flagged as stale. Where a
  title is listed, a line says that titles are text other people wrote. The block stays under
  1,200 characters. When the rules file or the buffer cannot be read, one line says so in its
  place. `bycatch prime` prints the same block uncut, and fails in that case.

  The tracker's block follows, under its own 2,000 characters (section 9), while the tracker
  holds anything; with every count in it at zero it is left out. Its last line does not say
  what `add` does, which on the loop is not to file a task. When the tracker cannot be read,
  the line that says so is printed as without the loop.
- **`file`** runs after a tool has read or changed a file ("The note that fits", below).
- **`stop`** runs at the end of every turn. When the session has noted at least `ask_after`
  items it was not asked about, it marks them as asked, in the transaction that reads them, and
  says one line, which makes the session go on. The person sees that line too, so it is short and in
  plain words, and names `bycatch prime --mine`, which prints the rest: the items, the ways out, and where
  their kinds go by the rules file. An item that a person answered meanwhile is named as answered, and the
  command prints the answer with who gave it. That command only reads, so it is one of those that run without
  asking the person. In Claude Code the line goes out as `hookSpecificOutput.additionalContext`, which is
  shown as a word from the hook (from 2.1.163 on; an older one shows nothing and does not go on). Codex
  knows only `{"decision":"block","reason":…}`. Where a kind has no home yet, `--mine` says what to ask the
  person, and the hook asks once in a session for each such subject: a later item of that kind is
  then not asked about, and the brief lists it. A question and a prepared item are named once too, to be
  put to the person, unless the last message has their id or title: then the person has them. The hook says
  nothing when `stop_hook_active` is true, when there is no buffer, and off the loop. It gives
  itself 4 s.
  With `ask_told` it also asks what was only told, once in a session and again after four hours, in
  the same line. `prime --mine --told` then says how to look back.
- **`session-end`** writes the record of the session where a buffer exists, beside releasing
  the claims. It asks nothing: a closing session can no longer act.

With `--json`, `prime`, `session-start` and `session-end` add one key, `leftovers`, to the
tracker's result, which is whole also when the tracker is empty.

The loop's skill says when to note a leftover, how to choose a kind and how to sort. Its body
fits one screen, 45 lines of 90 columns, and a test holds it to that.

The Claude Code plugin carries that skill and all four hooks. The light one's hooks name the program
and its arguments (`"command": "bycatch"`, `"args": […]`) and need no shell; those that `init` writes
are shell one-liners (section 9). In a repository without a rules file the plugin's `stop` does
nothing, nor does `file`, and the other two serve the tracker. The Codex plugin
under `codex/bycatch/` (`CodexPluginFiles`, also from `make plugin`) carries two skills and the same four hooks, but not
the program: its hooks go through `hooks/run.sh`, on Windows `hooks/run.ps1`, which look for `bycatch` on the PATH and
where the installers put it. Where there is none, the start of a session says so once a day, and nothing else happens.
Codex finds the plugin through `.agents/plugins/marketplace.json`; the release tool writes a copy of both under
`for-codex/` for the repository of the downloads. `docs/codex-plugin.md` says what Codex allows.

#### What was only told

An idea that stands only in a reply or on a page is lost when the person does not answer, and the
buffer knows nothing of it (issue 109). So the `stop` hook puts one more question to the agent,
once in a session, whether or not it noted something: look back at what you told the person, note
what nobody has carried out, and prepare it with `sort --ask ID`, which leaves it to the person.
The reason begins with the agent's advice, "Keep: " or "Leave out: ". `prime`, the overview and
`sort` show it beside the item as `advice: keep`, read from the reason, so the buffer has no field
for it. The entry that goes home, or the line under a larger item, leaves the advice out: it was for
the person who decided.

- **When.** At the first end of a turn whose last message has 200 characters or more, or where the
  record of the session has 600,000 bytes. The second is for a session that talks to the person
  through a tool, as in a thread of a Claude project, and ends its turn on a short line. A smaller
  record is looked through for a text of 200 characters that went out through such a tool
  (`mcp__…` with send, post, reply, message or comment in its name). That is Claude Code's format;
  a record in another one holds none, so there a short session of that kind is not asked.
- **Again after four hours,** counted from the last question, in a session that goes on. Only what
  came since then counts: the last message, or as much more in the record, or a new reply in it.
- **`asked.log`** beside the store has a line for each question, with the time, the size of the
  record and the id of the session, for 60 days. It is on this machine also where the buffer is on a server. When it
  cannot be written nobody is asked, because the question would come after every turn.
- **Only in the session's own project,** and not in repositories below its directory: a session
  above several would get it once for each.
- **It ends on a reply that stands on its own,** because a program that reads only the last message
  of `codex exec` or `claude -p` would otherwise get an empty one.

### The note that fits

A list of everything that was left behind is easy to read past. So a session also gets the one note
that is about the file in its hands (issue 104). `bycatch hook file` is the harness's `PostToolUse` hook, in
Claude Code after `Read`, `Edit`, `Write`, `NotebookEdit` and `Bash`, in Codex after `apply_patch`. It
prints `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":…}}`. Both harnesses put that
text beside the result of the tool, where the agent reads it and the person does not.

- **Which note fits** is said by `loop.Fitting`, from the files and the title alone. A file that the session changed is
  enough where the note names at most two files, no other note is about that file, and the file is none that
  every change touches, such as a changelog. In every other case half of the title's words, and at least two, have to be in
  what the person asked last or in the name of the branch too: for a file that was only read, a folder, a larger
  matter, several notes on one file. In doubt nothing is said.
- **Never shown:** what the session noted itself, a locked note, one that the person has just named by its number, and one that was
  shown to any session on this computer in the last seven days.
- **Once in a session.** `<data dir>/.shown/` has a file for each session that was shown one. Of several hooks at the same moment, one
  can create it. It holds the time, the number of the note and the project, and is deleted after 60 days.
- **A helper that the session started gets none,** because it cannot tell the person. The session still can get it.
- **What the agent reads** is the file, the number, title and reason of the note, that others wrote them, and what may come of it: one
  sentence to the person with the question whether to do it, and nothing without a yes. Where it does not
  belong, not a word.
- **A project of its own.** The project is the one the file lies in, so it also works in a session above its repositories and in a second
  working tree. A repository that nobody has let in is passed over.
- **With a server** the list of notes, without their reasons, is kept beside the notes that wait
  (`files.json`) and fetched again after 15 minutes, also when the server did not answer. The note itself is asked for before it is shown.
- **It says nothing about what goes wrong,** because it would say so after every file. It gives itself 2 s. On Linux it takes 10 ms where
  there is nothing to look for, and 41 ms with 200 notes and a session record of 8 MB. On Windows Claude Code waits about 95 ms, with the shell that starts it, and
  Codex about 480 ms, of which PowerShell takes 390.

`test/trial/one-note.sh` plays ten notes and twelve tasks with real agents.

#### Looking back

A new inbox is empty, and what was lost before stands in the records that the harnesses keep of their
sessions. `lookback` prepares them for the person's own agent (issue 128). It needs no project of
Bycatch, opens no inbox and writes nothing.

- **Three steps.** Without an argument it lists the projects with their size, so that the person can
  choose. With a project it prints the guide for the agent. With `--part N` it prints text to read.
- **`internal/record`** knows where the records are and what in them the two sides said. Subagents,
  output of tools, summaries and what a harness writes in the person's name are left out.
- **`internal/lookback`** sorts by repository, takes out repeats, hides secrets (`internal/secret`),
  shortens long code and pasted text with a line that says so, and cuts the rest into parts of at
  most 24,000 characters and 34,000 bytes, so that no harness cuts a part once more.
- **The same parts each time.** Nothing is stored between two calls. The commands that it prints carry
  `--until`, and the newest conversation comes first, so what is said meanwhile moves nothing.
- **The estimate** counts four letters of English for a token, two of another alphabet, and one
  character of Chinese, Japanese or Korean.
- **What the person keeps** is noted with `add --noticed DAY --session ID`, so that the item says how old it
  is and where it was said.
- **Not in the list of commands** that `--help` prints, which is full: `Unlisted` in the registry.
  And not allowed without a question by `init`, because the conversations of every project on the
  computer are behind it.

### Tests

`buffertest.Run` and `hometest.Run` are the test suites of the two contracts; a new buffer or a
new adapter is done when it passes. The nine scenarios of the handoff run the built binary, one
file each (`test/scenario/loop_s1_…` to `loop_s9_…`). The import test holds the buffer, the rules, the loop, the home contract and
the Markdown adapter to what the core is held to, and lets one package of the binary start a
process, `home/run`.
