# tq

tq is a small command-line program that keeps what coding agents leave behind from piling
up. A session ends with things it noticed and did not finish: follow-ups, decisions,
corrections, ideas. tq holds them in a buffer outside the working tree, asks the session to
sort them before it stops, sends each one worth keeping to the place your project already
uses for it, and shows the next session what is still unsorted. That is the loop, and a
repository opts in to it.

tq also holds the task tracker it started as: a backlog that sessions file, claim, hand off
and close work in. A repository that is not on the loop uses that, and it is described from
"The tracker" on.

It is one Go binary and a few SQLite files on your machine, and it makes no model calls. It
touches the network only in `tq serve`, in `tq digest --push`, in a command that `TQ_SERVER`
points at such a server, and through your own `gh` when `tq sort --send` turns a task into a
GitHub issue.

## The loop

**Install it once per machine.** You need Go 1.27, and `gh`, signed in, if tasks are to become
GitHub issues. In a checkout of this repository run `make build` and copy `bin/tq` to a
directory on the PATH that Claude Code starts with. On Windows, where there is no `make`, run
`go build -o tq.exe ./cmd/tq` and copy `tq.exe`; the hooks need Git Bash there.

**Switch a repository on.** At its top run `tq init --loop` and commit what it writes: the
rules file `.tq.rules.toml`, the project file, a skill, the hooks, rules that allow the everyday
`tq` commands, and a block in `AGENTS.md`. Open the rules file and change where things go. Then
start Claude Code there and accept the prompt to trust the folder. To go back to the tracker,
sort what is in the buffer first, since nothing shows it afterwards; then delete the rules file
and run `tq init` again.

**What happens then:**

1. **Note.** When something turns up that has no home yet, the session runs `tq add` with a
   title and a reason.
2. **Sort.** At the end of a turn a hook asks the session, once, about what it noted. It does
   each item, sends it home, or drops it. An item goes home only with a kind, an owner and a
   reason; tq adds the date.
3. **Brief.** The next session starts with a list of what is still unsorted, and how old it is.

| Kind | Where it goes, unless the rules file says otherwise |
| --- | --- |
| task | a GitHub issue; it also needs `--done-when` |
| decision, idea | an entry in `docs/decisions.md` or `docs/ideas.md` |
| fact | an entry in the doc named with `--to` |
| question | stays in the buffer until a person answers |
| rule, procedure, plan | the agent puts it in its place and records where, with `--placed` |

```
$ tq add "Login test fails about 1 run in 10" --why "Seen twice today; it blocks merges."
+ B-1 noted, unsorted
$ tq add "Sessions expire after 30 minutes" --why "Ana chose it: a longer one failed the audit." --kind decision
+ B-2 noted as a decision, unsorted
$ tq sort B-1 --send --kind task --owner ana --done-when "go test -count=50 ./auth passes"
+ B-1 sent to https://github.com/acme/webapp/issues/12
$ tq sort B-2 --send --owner ana
+ B-2 sent to docs/decisions.md:3
```

**Sorting asks you first.** `tq sort` can put text on GitHub, so `init` does not allow it for
everyone who opens the repository, and Claude Code, in its default mode, asks before it runs
it. To let your own sessions sort without that prompt, add `"Bash(tq sort *)"` to
`permissions.allow` in `.claude/settings.local.json`. A session may still ask you in words
before it opens an issue.

Codex has no question at the end of a turn yet; `docs/codex-plugin.md` says what that needs.

## The tracker: quickstart (five minutes)

From here on this README describes a repository that is not on the loop. On the loop `tq add`
notes a leftover instead of filing a task; the other commands work on the tasks that are there.

The transcripts in this README were produced by the binary built here, in a scratch git
repository called `webapp`, with `TQ_DATA_DIR` pointing at a scratch directory. The path of
that scratch directory is shortened to `/…`, and `[…]` marks lines that were cut. In "The
loop" a stand-in for `gh` gave the address of the issue.

### Build and install

You need Go 1.27. The build uses no CGO. In a checkout of this repository:

```
$ make build
go build -trimpath -ldflags '-s -w -X github.com/ostrenkiy/tq/internal/cli.Version=191abf6' -o bin/tq ./cmd/tq
```

Put the binary somewhere on your PATH. The session hooks run with the PATH of Claude Code
or Codex, not of this terminal, so pick a directory those programs also see:

```
$ mkdir -p ~/.local/bin && cp bin/tq ~/.local/bin/
$ command -v tq
/…/.local/bin/tq
$ tq version
tq 191abf6 (schema 1)
```

### Set up a repository

Run `tq init` once at the top of a git repository and commit what it writes. The committed
`.tq.toml` names the backlog, so every worktree of the repository uses the same one.
Another clone on the same machine is attached in two steps: `tq init` in it, which names
the repositories the backlog belongs to and exits 5, then `tq init --join` (see "Attached
repositories" below).

```
$ tq init
project webapp-d099, root /…/webapp
created    .tq.toml
created    .claude/skills/tq/SKILL.md
created    .claude/settings.json
created    .agents/skills/tq/SKILL.md
created    .codex/hooks.json
created    .codex/rules/tq.rules
           lets Codex run the everyday `tq` commands, and only those, outside its sandbox without asking; `tq init --no-allow` sets up without it
created    AGENTS.md
created    /…/data/webapp-d099
           […]
created    /…/data/webapp-d099/attached
           this repository (/…/webapp/.git) is attached to backlog webapp-d099
created    /…/data/webapp-d099/tq.db
           the store of backlog webapp-d099, new and empty
left for a person:
  - Commit the files above, so that every clone and worktree of this repository uses the same backlog.
  - Claude Code: start it in this directory and accept the prompt to trust the folder. The hooks and the allow rules take effect only after that.
  - Codex: trust the project, then review the two hooks with /hooks. Until then they do not run, and the block in AGENTS.md asks a session to run `tq prime` itself.
  - Hooks run with the PATH of the harness, not of this terminal. If a new session shows no backlog state, check that `tq` is on that PATH and restart the harness.
$ git add -A && git commit -qm "tq init"
```

The cut line appears only when `TQ_DATA_DIR` moves the store away from the default data
directory.

The whole of it is `tq init [--project NAME] [--only claude|codex|project] [--no-allow]
[--join] [--loop] [--remove]`. `--project` names the backlog, `--only` sets up one harness or the
project file alone, `--no-allow` leaves out the entries that let `tq` run without a
prompt, `--join` attaches to a backlog that belongs to other repositories on this machine
(without it init names them and stops there), `--loop` puts the repository on the loop, and
`--remove` takes the setup out again.
`--join` with `--remove` is a usage error.

### A task from start to finish

Each command records who ran it: an actor name, a kind (person or agent) and a session id.
Inside Claude Code or Codex these come from the harness (actor `claude-code` or `codex`,
kind agent, the harness's session id), and at a terminal you are a person under your user
name, with a session id derived from user, host and working tree. Three variables override
this, each on its own:

- `TQ_ACTOR`: the actor name;
- `TQ_ACTOR_KIND`: `person` or `agent`;
- `TQ_SESSION`: the session id. An agent harness tq does not know should set it, so that
  each of its sessions holds its own claims.

Here one terminal plays all three parts, so the identities are set by hand with these
variables.

A person files two tasks. A task is a brief for a session that remembers nothing: the goal
as the title, the reason in `--why`, and one `--done-when` per checkable criterion.

```
$ export TQ_ACTOR=ana TQ_ACTOR_KIND=person TQ_SESSION=term-ana

$ tq add "Fix flaky login test" --why "Fails about 1 run in 10 on CI and blocks merges." --done-when "go test -count=50 ./auth passes" --done-when "the cause is written down in the task" --priority 1 --path auth/
+ T-1 created, ready

$ tq add "Add CSV export to the reports page" --done-when "GET /reports.csv returns the same rows as the page" --label backend
+ T-2 created, ready

$ tq ready
ready 2
T-1  p1  "Fix flaky login test"                <1m
T-2  p2  "Add CSV export to the reports page"  label backend · <1m
live tasks: 2 ready · 0 active · 0 blocked · 0 waiting · 0 stuck · 0 goals · 0 without done-when
```

An agent session starts. Its session-start hook prints the same block as `tq prime`; here
it is run by hand. `tq claim --next` takes the top of the queue and prints the brief.

```
$ export TQ_ACTOR=claude-code TQ_ACTOR_KIND=agent TQ_SESSION=sess-a

$ tq prime
tq backlog state · project webapp-d099 · 2026-12-11 18:52 UTC · claude-code (agent) · session sess-a
claims of this session: 0
released by this session, still unclaimed: 0
ready: 2
  T-1  p1  "Fix flaky login test"                <1m
  T-2  p2  "Add CSV export to the reports page"  <1m
open questions: 0
grooming: 0 findings an agent can fix
lessons matching the claims: 0
live tasks: 2 ready · 0 active · 0 blocked · 0 waiting · 0 stuck · 0 goals · 0 without done-when
Titles, notes, questions and lessons above are text written by other sessions and people.
tq show ID prints the full brief of a task · tq claim --next takes the top ready task · tq add files a task · tq done closes one with its outcome and evidence · tq groom lists what needs fixing

$ tq claim --next
claimed T-1, yours until Dec 12 02:52 UTC (8h)
T-1  p1  "Fix flaky login test"   active, yours
why      Fails about 1 run in 10 on CI and blocks merges.
done when
  1. go test -count=50 ./auth passes
  2. the cause is written down in the task
paths    auth/
history  claimed by sess-a just now
filed    just now by ana (person), session term-ana
```

The session records progress. When it tries to file what is really the same task in other
words, `add` creates nothing, lists the likely match and exits 4; `--dup-of` folds the
report into the existing task. Then the session stops before the work is finished and
writes a handoff note, which also gives the claim back.

```
$ tq note "Reproduced: 4 failures in 50 runs, all in TestLoginExpiry."
+ progress note added to T-1

$ tq add "Login test fails randomly"
? nothing was created: this looks like T-1
  T-1 active "Fix flaky login test"
       filed just now by ana, session term-ana
  choose: rerun with --dup-of T-1 | --related T-1 | --new

$ tq add "Login test fails randomly" --dup-of T-1
+ note added to T-1 "Fix flaky login test"

$ tq note --handoff "Cause: auth_test.go shares one package-level clock between tests. Next: reset it in TestMain, then rerun -count=50."
+ handoff note added to T-1
  released: your claim on T-1 was given back
```

A second session, here in Codex, picks the task up with the handoff, the notes and the
history in one brief, and closes it with an outcome for a person and the evidence.

```
$ export TQ_ACTOR=codex TQ_ACTOR_KIND=agent TQ_SESSION=sess-b

$ tq claim --next
claimed T-1, yours until Dec 12 02:52 UTC (8h)
T-1  p1  "Fix flaky login test"   active, yours · bounced 1 time
why      Fails about 1 run in 10 on CI and blocks merges.
done when
  1. go test -count=50 ./auth passes
  2. the cause is written down in the task
paths    auth/
handoff  sess-a, just now: Cause: auth_test.go shares one package-level clock between tests. Next: reset it in TestMain, then rerun -count=50.
notes    progress sess-a just now: reported again as "Login test fails randomly"
         progress sess-a just now: Reproduced: 4 failures in 50 runs, all in TestLoginExpiry.
history  claimed by sess-b just now · released by sess-a with a handoff just now · claimed by sess-a just now
filed    just now by ana (person), session term-ana
aliases  "Login test fails randomly"

$ tq done T-1 --outcome "the login test no longer flakes" --evidence "go test -count=50 ./auth passes; clock reset in TestMain"
done T-1 "Fix flaky login test"
```

### Questions for a person

When only a person can settle something, the session asks. The task leaves the ready queue
and the claim is given back. The person reads `tq digest`, which lists what needs them
first, and answers; the task returns to the queue.

```
$ tq claim --next
claimed T-2, yours until Dec 12 02:52 UTC (8h)
T-2  p2  "Add CSV export to the reports page"   active, yours
done when
  1. GET /reports.csv returns the same rows as the page
history  claimed by sess-b just now
filed    just now by ana (person), session term-ana
labels   backend

$ tq ask "Should the export include archived reports?"
+ Q-1 asked about T-2 "Add CSV export to the reports page"
  parked: T-2 is out of the ready queue until Q-1 is answered
  released: your claim on T-2 was given back

$ export TQ_ACTOR=ana TQ_ACTOR_KIND=person TQ_SESSION=term-ana

$ tq digest
NEEDS YOU 1  Q-1 "Should the export include archived reports?"  blocks 1 · on T-2
             answer with: tq answer Q-1 "..."
YOURS 0
DONE 1       T-1 the login test no longer flakes
STUCK 0
NEW 0        filed by agents, 0 urgent
GROOMED      0 merged, 0 canceled
tq digest · project webapp-d099 · last 24h · 2026-12-11 18:52 UTC

$ tq answer Q-1 "No, only active reports."
answered Q-1
  task: T-2  p2  "Add CSV export to the reports page"   now ready
```

### Grooming

`tq groom` lists what is wrong with the backlog, each finding with the commands that fix
it. Here a person files a one-liner without a done-when, and an agent overrides the
duplicate stop with `--new`.

```
$ tq add "Tidy up the settings page"
+ T-3 created, no-criteria
  try: T-3 is not ready: it has no done-when, so nobody can tell when it is finished. Add one: tq update T-3 --done-when "..."

$ export TQ_ACTOR=codex TQ_ACTOR_KIND=agent TQ_SESSION=sess-b

$ tq add "CSV export of reports page"
? nothing was created: this looks like T-2
  T-2 open "Add CSV export to the reports page"
       filed just now by ana, session term-ana
  choose: rerun with --dup-of T-2 | --related T-2 | --new

$ tq add "CSV export of reports page" --new
+ T-4 created, no-criteria
  similar: T-2 open "Add CSV export to the reports page"; tq groom lists the pair until it is merged or linked
  try: T-4 is not ready: it has no done-when, so nobody can tell when it is finished. Add one: tq update T-4 --done-when "..."

$ tq groom
duplicates?   T-2 ~ T-4   T-4 "CSV export of reports page" was filed as new work although it looks like T-2 "Add CSV export to the reports page"
              tq cancel T-4 --dup-of T-2
              tq update T-4 --related T-2
no criteria   T-3   no done-when, so it is never handed out; filed by ana
              tq update T-3 --done-when "..."
no criteria   T-4   no done-when, so it is never handed out
              tq update T-4 --done-when "..."

$ tq cancel T-4 --dup-of T-2
merged T-4 "CSV export of reports page" into T-2
  moved: title, as an alias
  undo: tq reopen T-4

$ tq update T-3 --done-when "the settings page passes the accessibility lint"
updated T-3 (done-when), now ready

$ tq groom

$ echo $?
0
```

A clean backlog is one where `tq groom` prints nothing. That is the whole loop; the rest of
this document is reference.

## How sessions get the backlog state

Two hooks connect a harness to the backlog. At session start, `tq hook session-start`
prints the `tq prime` block into the session's context: its claims, the top of the ready
queue, the open questions. It is state, not instructions. At session end,
`tq hook session-end` gives back every claim the session holds, and a task without a
handoff note gets one that says so. Both read the hook's JSON on stdin, take the session id
from it, never fail the session (exit 0 always), and do nothing where `tq` is not installed.
On the loop the first also prints the unsorted leftovers, the second also records how many the
session left, and a third, `tq hook stop`, asks at the end of a turn.

```
$ echo "{\"session_id\":\"sess-c\",\"cwd\":\"$PWD\",\"source\":\"startup\"}" | tq hook session-start --harness claude-code
tq backlog state · project webapp-d099 · 2026-12-11 18:52 UTC · claude-code (agent) · session sess-c
claims of this session: 0
released by this session, still unclaimed: 0
ready: 2
  T-2  p2  "Add CSV export to the reports page"  <1m
  T-3  p2  "Tidy up the settings page"           <1m
[…]

$ export TQ_ACTOR=claude-code TQ_ACTOR_KIND=agent TQ_SESSION=sess-c

$ tq claim T-2
claimed T-2, yours until Dec 12 02:52 UTC (8h)
[…]

$ echo "{\"session_id\":\"sess-c\",\"cwd\":\"$PWD\",\"reason\":\"other\"}" | tq hook session-end --harness claude-code

$ tq show T-2
T-2  p2  "Add CSV export to the reports page"   ready · bounced 1 time
done when
  1. GET /reports.csv returns the same rows as the page
questions
  Q-1 "Should the export include archived reports?"  answered just now by ana
      answer: No, only active reports.
notes    handoff tq just now: ended without handoff
         progress tq just now: merged T-4: CSV export of reports page
history  released at session end by sess-c, without a handoff just now · claimed by sess-c just now · parked by sess-b on Q-1 just now · claimed by sess-b just now
filed    just now by ana (person), session term-ana
labels   backend
aliases  "CSV export of reports page"
```

A session that dies without its end hook (a crash, a kill) keeps its claims until they
expire, 8 hours after the last command that named the task.

### Claude Code

Use one of these two routes, not both: with both installed every hook runs twice.

- **Project files** (what `tq init` writes). `.claude/settings.json` gets the hooks,
  `permissions.allow` rules for the everyday commands, and a sandbox write grant for this
  project's store directory; `.claude/skills/tq/SKILL.md` is the skill. Everyone who opens
  the repository gets them with no install step. `tq init --only claude` writes only these
  (and `.tq.toml`).
- **The plugin** in `plugin/`, listed by `.claude-plugin/marketplace.json` at the root of
  this repository. Each person installs it once, and each repository then needs only the
  project file:

  ```
  claude plugin marketplace add /path/to/this/checkout
  claude plugin install tq@tq
  tq init --only project
  ```

  The plugin is for repositories on the loop: it carries the loop's skill and all three hooks.
  In a repository without a rules file its hooks do what the tracker's do, but its skill speaks
  of `tq sort`, which is refused there. It brings no allow rules, so each `tq` command asks
  for permission until you allow it in your own settings. According to the Claude Code
  documentation read during the build, a plugin hook cannot raise the session-end time
  budget the way the project settings file does; claim expiry covers an end hook that is
  cut off. `make plugin` regenerates `plugin/` from the same templates as `tq init`, and
  a test keeps the two identical.

### Codex

`tq init` writes `.codex/hooks.json` (the same two hooks), `.codex/rules/tq.rules` (one
allow rule per everyday command), the skill in `.agents/skills/tq/SKILL.md`, and a block
of about ten lines in `AGENTS.md` that asks a session to run `tq prime` when no backlog
state is in its context. `tq init --only codex` writes only these (and `.tq.toml`). When
`.codex/config.toml` already has inline `[hooks]`, `init` leaves `hooks.json` alone and
prints the snippet to add by hand. The Codex setup was run once with `codex exec`; the
interactive path, where a person trusts the project and reviews the hooks, was not (see
`PROBLEMS.md`).

### What a person does once

- Commit what `tq init` wrote.
- Make sure `tq` is on the PATH that Claude Code and Codex start with.
- Claude Code: start it in the repository and accept the prompt to trust the folder. The
  hooks and allow rules take effect only after that.
- Codex: trust the project, then review the two hooks with `/hooks`. Until then they do
  not run, and the `AGENTS.md` block is what gets a session to run `tq prime`.
- On this machine, attach every other clone of the repository that should use the same
  backlog: run `tq init` in it, which names the repositories the backlog belongs to and
  exits 5, then `tq init --join` (see "Attached repositories" below). Worktrees of an
  attached repository need nothing.

## Commands

From `tq --help`. Every command takes `--help` and `--json`.

| Command | What it does |
| --- | --- |
| `init` | set up the project in a repo and install the plugin files |
| `prime` | session briefing: your claims, the queue, open questions |
| `add` | file a task; stops and shows likely duplicates before creating. On the loop, note a leftover |
| `sort` | empty the buffer of leftovers: do, send home or drop each |
| `claim` | take a task atomically; `--next` takes the top ready one |
| `show` | the full brief for one task, within a token budget |
| `note` | append progress, a handoff, a decision or a lesson |
| `update` | edit fields and links; `--release` gives a claim back |
| `done` | close a task with a one-line outcome and evidence |
| `reopen` | send a task back with the specific failure; undo a cancel or merge |
| `cancel` | cancel a task, or merge it into another with `--dup-of` |
| `ask` | park a task on a question for a person |
| `answer` | answer a question; its task returns to the queue |
| `ready` | the ready queue in hand-out order |
| `groom` | what is wrong with the backlog, with the command that fixes each |
| `health` | lint a backlog that coding agents write to: score, top findings |
| `digest` | what needs a person, then what was done; `--push` posts it |
| `query` | read-only SQL over the documented views |
| `export` | a full JSON dump of the backlog |
| `serve` | the same operations over HTTP, for sandboxes and small teams |
| `hook` | harness hooks: session-start, stop, session-end (JSON on stdin) |
| `version` | print the version of this binary and of the store schema |

Exit codes: 0 ok, 1 failure, 2 usage, 3 not found, 4 likely duplicates found and nothing
created, 5 refused and needs confirmation, 6 conflict with the current state, 7
`groom --check` found something an agent can fix. Every error says what to do next on
`try:` lines.

## Backlog health check

`tq health` is a linter for backlogs that coding agents write to. It is the same backlog
as before; what changed is who files into it and how fast, and what piles up is what
people already have words for: duplicate tasks, stale tasks, vague one-liners and
abandoned plans. One command reads the backlog of a repository, changes nothing, and
prints a score from 0 to 100 with the findings that matter most.

```
$ tq health
backlog health 35 / 100
backlog.md · backlog · 8 items, 6 open · as of 2026-12-14 · health-3

                    findings   open items   points lost
likely duplicates          1      2   33%    25.0 of 25
no criteria                1      1   17%     6.7 of 20
vague                      1      1   17%     8.3 of 15
untouched                  1      1   17%     5.0 of 15
stalled                    1      1   17%    10.0 of 10
broken links               1      1   17%    10.0 of 10
priority-pile-up           0      0    0%     0.0 of 5

top findings
likely duplicates   task-1 ~ task-2  "Fix the flaky login test on CI"
                    look like the same work: same title
                    fix: close one as a duplicate, or link them if they overlap
stalled             task-5  "Paginate the audit log endpoint"
                    in progress, unchanged for 195 days (since 2026-06-02)
                    fix: finish it, put it back to open with a note, or close it
…
```

It needs no setup: no `tq init`, no project file, no store. It reads three kinds of
store today, each through an adapter that turns the store's records into the same
normalized items, so the rules never see a format:

| Store | What is read | How |
| --- | --- | --- |
| Backlog.md | the task files under `backlog/` (or `.backlog/`, or the folder a root `backlog.config.yml` names): `tasks/`, `completed/`, `archive/tasks/`, `drafts/` | files only; the Backlog.md tool is not needed and not run |
| Beads | the committed `.beads/issues.jsonl`, of `bd` or of its Rust port `br` | the file only; `bd` and `br` are not run and no database is opened |
| tq | the project's store on this machine | the store file opened read-only; no claim is released or renewed, and no store is created when there is none |

For Beads the file is the data itself for `br` and for `bd` before 0.50, and an export
of the database for `bd` today, which can lag it; `PROBLEMS.md` says what that costs.
With more than one store in one repository, `--store backlog.md`, `--store beads` or
`--store tq` picks one.

**The seven findings.** "Open" means open or in progress.

| Finding | Rule |
| --- | --- |
| likely duplicates | two open items the duplicate ranker finds strongly alike, each of them to no third item. Tasks cut from one template are alike in families, not in pairs, and are left out as a series; the only two open items that carry one title are a pair whatever else they are alike to. A pair the backlog itself links (parent and child, an item and its dependency) is not a finding either. |
| no criteria | an open item with no completion criteria. An item with an open child is not asked for its own: it is done when its children are. |
| vague | body and criteria together have fewer than 8 words |
| untouched | open, and unchanged for 30 days or more by the store's own dates |
| stalled | in progress, and unchanged for 14 days or more |
| broken links | a parent that is missing, canceled, or done while the item is still open; a dependency that is missing or canceled. A dependency that is done is a dependency met. |
| priority-pile-up | more than a third of the open items that have a priority are at the top one, among at least 10 such items |

Findings are likely, not certain: a likely duplicate is a pair that looks like the same
work to a lexical ranker (the one `tq add` uses), not a confirmed one. Measured on public
backlogs that the check was not tuned on (one rule was written for a case among the first
90 of them), it depends on the store. In 415
Backlog.md repositories 15 of the 43 pairs it reported were the same work (35%, 95%
interval 22% to 50%), 8 were one task that contains part of the other, and 20 were
different work; it found 15 of the 42 duplicates that any method found (36%, 23% to 51%).
In 350 Beads repositories 142 of the 183 pairs it reported were the same work (78%, 71%
to 83%), most of them one title filed twice; what it misses there was not measured. In a
comparison made outside the binary, the same rules over a small embeddings model found
more duplicates in one repository of the first 90 and no more in the 325 read last
(`DECISIONS.md`, "The second batch"). The other six findings are
definitions and have no error rate of that kind. The check makes no
model call and no network call, and the same backlog on the same day gives the same output.
`--as-of DATE` fixes the day.

**The score** (`tq health --explain` prints this with the numbers in use):

```
rate(kind)  = open items the kind's findings touch / open items
lost(kind)  = weight(kind) × min(1, rate(kind) / full-loss rate(kind))
score       = round(100 × (1 − sum of lost / sum of weights))
```

| Kind | Weight | All of it is lost at |
| --- | --- | --- |
| likely duplicates | 25 | 20% of open items |
| no criteria | 20 | 50% |
| vague | 15 | 30% |
| untouched | 15 | 50% |
| stalled | 10 | 10% |
| broken links | 10 | 10% |
| priority-pile-up | 5 | 50% (the items over the allowed third count) |

Rates, not counts: a large backlog does not score worse for being large. Every point lost
is one kind's share of the open items, shown on its line of the output. A kind that could
not be checked, because the store records no dates, is left out of both sums and the
output says so. A backlog with nothing open scores 100. The weights are a judgement of
what each mess costs the next session that picks up work; they are named `health-3` and
any change to a rule, a threshold or a weight changes that name.

`--json` prints everything: every finding with its ids, reason and fix, each kind's rate
and loss, the entries that could not be read as items, and every pair the ranker proposed,
strong or not.

**What others already report.** Backlog.md's own `backlog overview` reports stale tasks
(30 days) and stalled work in progress (14 days), and `backlog doctor` reports duplicate
ids and dependency cycles. Beads has `bd stale`, `bd lint` (missing sections per issue
type, which overlaps with "no criteria"), `bd duplicates` (exact content match) and
`bd find-duplicates` (word overlap or a model). What `tq health` adds is one score over
any store, likely duplicates by a ranker with a measured error rate, and the same rules
whichever tool keeps the files.

**The first run over public backlogs.** `corpus/report/linted-backlogs-draft.md` is a
draft report on 765 public repositories that keep their backlog with Backlog.md or Beads:
the sample, the rates of each finding, the error rate of the duplicate finding and where
the tool was wrong. `corpus/README.md` says how the numbers are produced: the search for
repositories, the runner, the duplicate benchmark and its measurement.

## The ideas in brief

**A task is a brief for a session without memory.** Whoever picks it up has none of the
conversation that filed it. The title is the goal, `--why` holds the reason and context,
and `--done-when` holds checkable criteria. A task without a done-when is filed but never
handed out, and grooming reports it.

**Ready.** A task is ready when it is open and unclaimed, has at least one criterion, and
has no live blocker, no open question and no live child. Blocked, waiting, stuck and ready
are derived from the data and never set by hand. `claim --next` hands out the most urgent
ready task first, then the oldest. A task inherits the most urgent priority of everything
that waits on it (its ancestors and the tasks it blocks), so a minor blocker does not
starve urgent work; `tq ready` shows that as `p3→p0`.

**Claims and expiry.** `claim` is atomic: twenty processes running `tq claim --next` at
once never get the same task, and a test proves it. A claim lasts 8 hours after the last
command by its holder that names the task, reads included (`--ttl`, `TQ_CLAIM_TTL` or
`claim_ttl` in `.tq.toml` change it). The long default is chosen because taking a task
from a session that is still working is the costly mistake. A claim ends with `done`, a
handoff note, `ask`, `update --release`, the session-end hook, or expiry; the log says
which.
`claim --next` does not hand a session back a task it has just given up.

**Goals and the independent check.** A task with children is a goal. When its last child
closes, the goal becomes ready for its completion check: a session claims it, compares the
result with the goal's own done-when, and closes it with evidence or sends work back. A
session that claimed or closed any of the goal's descendants is refused unless it passes
`--self-check`, and the log records which kind of check it was.

**Three bounces raise a problem for a person.** Releases, expiries, reopens and failed
checks count as bounces; a release or expiry is forgiven when the same session claims the
task next. After three, tq raises a question of kind problem and the task is stuck: not
handed out, and not closable by an agent, until a person answers.

**Duplicates.** Before creating, `add` compares the report with live tasks and tasks closed
in the last 30 days. On a strong match it creates nothing and exits 4. `--dup-of T` folds
the report into T as a note and an alias, `--related T` files it linked to T, and `--new`
files it anyway and records the pair for grooming. A match against a recently closed task
shows its outcome and the `tq reopen` command, for regressions. The comparison is lexical
and deliberately cautious; the numbers are below.

**Questions.** `tq ask` raises a question (or a `--problem`, or an `--approval`) and parks
the task until a person answers. An agent can answer only on a person's behalf (`--for`),
or withdraw a question that is no longer needed (`--withdraw`; not the problem the retry
cap raises). Canceling or merging a task a person filed needs
`--for PERSON` or `--confirmed Q-n` from an agent; cancels and merges can be undone with
`tq reopen`.

## Serve mode

Local mode needs no server: every process opens the project's SQLite file. Use
`tq serve` when sessions cannot reach that file: cloud sandboxes, other machines, or a
small team sharing one backlog. The server serves every project in its data directory; a
client names its project through `.tq.toml` as usual and sends its requests to the server
named by `TQ_SERVER`, with the token in `TQ_TOKEN`.

```
$ TQ_SERVE_TOKENS=s3cret-token tq serve --addr 127.0.0.1:7979
listening on http://127.0.0.1:7979
```

```
$ curl -s http://127.0.0.1:7979/healthz
ok
$ TQ_SERVER=http://127.0.0.1:7979 TQ_TOKEN=s3cret-token tq ready
ready 3
T-2  p2  "Add CSV export to the reports page"  label backend · <1m
T-3  p2  "Tidy up the settings page"           <1m
[…]
```

- **Tokens** come from `TQ_SERVE_TOKENS` (comma separated) or `--token-file` (one per
  line), never from the command line. With neither, the server generates one and prints it
  once on stderr. A token gates access to the server; identity inside a request is
  self-declared, as in local mode.
- **TLS.** The server has none. The default bind is `127.0.0.1:7878`. A client sends its
  token over plain `http://` only to a loopback address, so a remote server is reached
  through a reverse proxy with TLS (`https://`) or a tunnel to localhost:

  ```
  $ TQ_SERVER=http://backlog.example.com:7878 TQ_TOKEN=s3cret-token tq ready
  error: TQ_SERVER is plain http to a host other than localhost (http://backlog.example.com:7878): the token in TQ_TOKEN would cross the network in clear text, so nothing was sent
    try: use https: put a reverse proxy with TLS in front of the server and set TQ_SERVER to its https:// address
    try: use a tunnel to localhost: run ssh -N -L 7878:127.0.0.1:7878 backlog.example.com and set TQ_SERVER=http://127.0.0.1:7878
  ```

  On a loopback address the server answers only to a `Host` header naming that address,
  so a web page cannot drive it. A reverse proxy in front of it therefore has to send the
  `Host` of the address it forwards to, not the name it was called by.
- **`--allow-query`.** The server refuses `query` unless started with this flag, because
  one statement can be written to exhaust the server's memory and any token holder may
  send one:

  ```
  $ TQ_SERVER=http://127.0.0.1:7979 TQ_TOKEN=s3cret-token tq query "SELECT 1"
  error: this server does not run query: one statement can be written to hold enough values to exhaust its memory
    try: on the machine that holds the store, run the query with TQ_SERVER unset: tq query "SELECT ..."
    try: or restart the server with tq serve --allow-query
  ```

## Security notes

**What `tq init` pre-approves, and why.** Without allow entries every `tq` call in Claude
Code asks for permission, and under Codex it fails, because the default Codex sandbox can
neither write the store in the user data directory nor reach a server on localhost. So
`init` allows the everyday commands one by one, for both harnesses: `prime`, `add`,
`claim`, `show`, `note`, `update`, `done`, `reopen`, `cancel`, `ask`, `answer`, `ready`,
`groom`, `query`. It leaves out `init` (rewrites project configuration), `serve` (opens a
port), `digest` (`--push` sends data off the machine), `sort` (`--send` can put an item on
GitHub) and `export`: those keep asking.
For the Claude Code sandbox it grants write access to this project's store directory only,
never the whole data directory. The Codex rule file applies only to `tq` called by name,
not to a file named `tq` that a session wrote somewhere. `tq init --no-allow` sets up
without any of this. `init` does not write through symbolic links it cannot vouch for, and
never writes user-level or global files.

**Attached repositories.** The project name in `.tq.toml` is not a secret, so a
repository from someone else could name your backlog. A local store is therefore used only
from repositories attached to it: `<data dir>/<project>/attached` lists them, one per line.
`tq init` attaches the repository that creates a backlog (all worktrees of a repository
count as one) and `tq init --remove` detaches it. Any other repository that names the
backlog is refused with exit 5, and its session-start hook prints one line saying how a
person attaches it:

```
$ tq ready --limit 1
error: backlog webapp-d099 on this machine belongs to another repository, and this one has not been attached to it
  try: if this is another clone of that repository, a person attaches it by running `tq init` in /…/clone
  try: to give this repository a backlog of its own instead, change the project line in /…/clone/.tq.toml by hand to a new name, then run `tq init` in /…/clone
```

In another clone, or in a repository moved to a new path, attaching takes two steps.
`tq init` names the repositories the backlog already belongs to, attaches nothing and
exits 5; a person who sees that this is another clone of one of them runs
`tq init --join`:

```
$ tq init
project webapp-d099, root /…/clone
[…]
skipped    /…/data/webapp-d099/attached
           this repository is not attached to backlog webapp-d099, which belongs to /…/webapp/.git
[…]
error: backlog webapp-d099 on this machine belongs to /…/webapp/.git, and this repository (/…/clone/.git) is attached to it only with --join
  try: if this is another clone of a repository named there: `tq init --join`
  try: if it is not, give this repository a backlog of its own: change the project line in /…/clone/.tq.toml by hand to a new name, then run `tq init`

$ tq init --join
project webapp-d099, root /…/clone
[…]
created    /…/data/webapp-d099/attached
           this repository (/…/clone/.git) is attached to backlog webapp-d099; the backlog already belonged to /…/webapp/.git
unchanged  /…/data/webapp-d099/tq.db
           the store of backlog webapp-d099 already holds work: 2 live tasks (2 ready)
[…]
```

The project name is committed and public, so a repository opened first can take it; the
everyday refusals tell a session nothing about the owner's repository, and `tq init` is
where a person sees whose backlog it is before joining.

This is not a sandbox. A session told to go around it can read the database file directly
or append to the record, and settings that set `TQ_DATA_DIR` or `TQ_SERVER` are not
covered. In serve mode there is no such check; the token is the gate.

**One command starts another program.** `tq sort --send` runs `gh issue create` for a kind whose
home is GitHub Issues, with your own sign-in and in the repository you are in. Nothing else in tq
starts a process, and a test checks it. The rules file is committed and may come from a
repository you do not control: it is read strictly, and a path in it cannot leave the
repository.

**Stored text is printed as data.** Titles, notes, answers and query results are written
by other sessions and people. Single-line fields refuse control characters when stored,
multi-line fields accept only newline and tab, and every printed field goes through one
writer that escapes anything else (escape sequences, bidirectional and zero-width
characters, invalid UTF-8); `--json` escapes the same characters. The `prime` block says
that its titles and notes are text written by others.

```
$ tq add "$(printf "Rename \\033[31mred")"
error: the title holds an escape character (U+001B); it is one line of text, and no control character is ever stored
  try: write the text without it and run the command again; escape sequences and other control characters are refused so that none can reach a terminal or another session
  try: tq add --help

$ tq add "$(printf "Rename the file \\xe2\\x80\\xaetxt.exe")" --done-when "done" --new
+ T-5 created, ready

$ tq ready
ready 3
[…]
T-5  p2  "Rename the file ‮txt.exe"       <1m
[…]
```

**The server address, the token and the webhook come from the environment only**
(`TQ_SERVER`, `TQ_TOKEN`, `TQ_WEBHOOK_URL`). `.tq.toml` is committed and may come from a
repository you do not control, so it can name the backlog but never where requests and
credentials go; any key other than `project` and `claim_ttl` is an error. The client also
refuses URLs with credentials in them and does not follow redirects. `digest --push` prints
only the scheme and host of the webhook. When the webhook refuses the digest, its answer
is quoted after the status line only where it cannot repeat the secret part of the
address: for an address with credentials or a query string, nothing the webhook answers is
quoted; for a path-only address, an answer that repeats the path or one of its segments
(compared without regard to case, parts under four characters ignored) is not quoted.

## Data, export, query and uninstall

**Where the data lives.** One SQLite file per project, at `<data dir>/<project>/tq.db`,
outside every working tree. The data directory is `TQ_DATA_DIR` if set, else
`~/Library/Application Support/tq` on macOS, else `${XDG_DATA_HOME:-~/.local/share}/tq`.
On Windows it is `%USERPROFILE%\.local\share\tq`.
`TQ_DATA_DIR` and `HOME` must be absolute paths. The project directory (mode 0700) also
holds the `attached` record and, on the loop, `buffer.db`: the leftovers, which `tq export` does
not include. Once an item is sorted, the buffer keeps only what became of it.

**Export.** `tq export` prints everything as one JSON document: tasks with their criteria,
tags, links and notes, questions, lessons and the event log.

```
$ tq export | head -n 8
{
  "project": "webapp-d099",
  "schema_version": 1,
  "exported_at": "2026-12-11T18:52:19Z",
  "tasks": [
    {
      "id": "T-1",
      "title": "Fix flaky login test",
```

**Query.** `tq query` runs one read-only `SELECT`, `WITH` or `VALUES` statement over
documented views (`tasks`, `ready`, `blocked`, `waiting`, `stuck`, `goals`, `task_state`,
`task_urgency`, `criteria`, `tags`, `links`, `notes`, `lessons`, `questions`,
`open_questions`, `events`) and the full-text tables `task_search` and `lesson_search`. It
runs on a read-only connection with a 5-second timeout and size limits.

```
$ tq query "SELECT ref, state, title FROM tasks ORDER BY id"
ref  state     title
T-1  done      Fix flaky login test
T-2  ready     Add CSV export to the reports page
T-3  ready     Tidy up the settings page
T-4  canceled  CSV export of reports page

$ tq query "SELECT id, op, actor, session, summary FROM events ORDER BY id DESC" --limit 5
id  op       actor        session  summary
21  release  claude-code  sess-c   released at session end by sess-c, without a handoff
20  note     claude-code  sess-c   automatic handoff note: ended without handoff
19  claim    claude-code  sess-c   claimed by sess-c
18  update   codex        sess-b   updated by sess-b: done-when
17  merge    codex        sess-b   merged into T-2 by sess-b
5 rows shown; there are more: raise --limit
```

**Uninstall.** `tq init --remove` takes out what `init` wrote and detaches the repository.
The store and its work stay.

```
$ tq init --remove
project webapp-d099, root /…/webapp
removed    .tq.toml
removed    .claude/skills/tq/SKILL.md
removed    .claude/settings.json
removed    .agents/skills/tq/SKILL.md
removed    .codex/hooks.json
removed    .codex/rules/tq.rules
removed    AGENTS.md
removed    /…/data/webapp-d099/attached
           this repository (/…/webapp/.git) is no longer attached to backlog webapp-d099
unchanged  /…/data/webapp-d099/tq.db
           the store of backlog webapp-d099 stays: --remove takes out the setup, never the work
left for a person:
  - Commit the change, so that other clones and worktrees follow.
  - The backlog itself was not deleted: the store of project "webapp-d099" is still in the data directory, and `tq init --project webapp-d099` attaches a repository to it again.
```

In the settings files it merged into, `--remove` takes out only its own entries (one
exception is in `PROBLEMS.md`). To delete the work as well,
delete the project's directory in the data directory, for example
`rm -r "$HOME/Library/Application Support/tq/webapp-d099"` on macOS. Remove the plugin, if
you installed it, with `claude plugin uninstall tq@tq`, and delete the binary.

## Measured numbers

### Duplicate check

`make eval` runs the eval in `internal/rank/eval` and prints recall (paraphrased reports
that were stopped) and the false-positive rate (unrelated reports that were stopped) for
two sets. The development set is the one the rules were tuned on; the held-out set is the
number to quote. Each set is also filed one task at a time into an empty store, in four
orders, where every stop is a wrong one. Today's run:

```
$ make eval
[…]
    eval_test.go:34: dev      recall 43.6% (24/55)  false-positive rate 0.0% (0/56)  store 175 tasks
[…]
    eval_test.go:48: dev      replay 0 wrong stops in 175 tasks filed (order 0)
    eval_test.go:48: dev      replay 0 wrong stops in 175 tasks filed (order 1)
    eval_test.go:48: dev      replay 0 wrong stops in 175 tasks filed (order 2)
    eval_test.go:48: dev      replay 0 wrong stops in 175 tasks filed (order 3)
    eval_test.go:34: heldout  recall 26.9% (14/52)  false-positive rate 0.0% (0/52)  store 157 tasks
[…]
    eval_test.go:48: heldout  replay 0 wrong stops in 157 tasks filed (order 0)
    eval_test.go:48: heldout  replay 0 wrong stops in 157 tasks filed (order 1)
    eval_test.go:48: heldout  replay 0 wrong stops in 157 tasks filed (order 2)
    eval_test.go:48: heldout  replay 0 wrong stops in 157 tasks filed (order 3)
--- PASS: TestDuplicateEval (4.28s)
```

So on the held-out set the check stops 14 of 52 paraphrased reports (26.9%) and none of 52
unrelated ones, and filing its 157 distinct tasks one by one stops nothing. On the
development set: 24 of 55 (43.6%), 0 of 56, and 0 wrong stops in 175.

How these numbers came about: three candidate rankers were compared once on the held-out
set, and the winner then had 40.4% recall and a 3.8% false-positive rate. Attacks on it
showed it stopping ordinary different work with short titles (7 of 40 filings in a
constructed backlog), so it was reworked, and the held-out set was run a second time for
the final numbers above. The held-out set has therefore been seen twice, and the final
rules trade recall for not stopping different work. A paraphrase the check misses is filed
as a new task and can be merged later in grooming; a wrong stop blocks a session's filing.

### Latency

`make bench` builds a 10,000-task store with parents, blockers, questions, notes and
events, and measures the median wall time of whole `tq` processes, 40 runs each, in local
and served mode, with half the tasks live and with all of them live. The spec's limit is
100 ms at the median for `prime`, `ready` and `claim --next`. Today's run, on a laptop that
was also running other work (load average about 4):

```
$ make bench
[…]
    latency_test.go:136: medians in ms of 40 runs each, on 10,000 tasks; each is held to: under 100ms
                                                    half live, local   half live, served     all live, local    all live, served
        prime (a new session)                                   25.5                23.2                36.3                31.9
        prime (a session that holds claims)                     30.9                29.7                40.1                36.2
        ready                                                   23.5                21.3                32.9                28.7
        claim --next (a new session each run)                   18.8                15.9                21.5                18.2
        held to nothing:
        version (starting the process alone)                     9.3                 9.1                 9.1                 8.8
        machine: darwin/arm64 (macOS 27.2.1), 14 CPUs (Apple M4 Pro), go1.27.5
        load average as the run ended: 3.71 4.14 4.72 (1, 5 and 15 minutes)
[…]
```

The full output also lists p90 and maximum per command, and `show`, `add`, `done` and the
session-start hook.

## Development

| Target | What it does |
| --- | --- |
| `make build` | the binary for this machine, in `bin/` |
| `make unit` | unit tests in `internal/` |
| `make scenario` | the seven acceptance scenarios and the concurrency test, each in local mode and through `tq serve`, and the nine scenarios of the loop |
| `make test` | `vet`, `fmt`, `unit` and `scenario`: everything except the benchmark |
| `make eval` | the duplicate-check eval |
| `make bench` | the 10,000-task latency benchmark |
| `make cross` | static binaries for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64 in `dist/` |
| `make plugin` | regenerate `plugin/` from the templates `tq init` uses |
| `make check` | `test`, `cross`, `eval` and `bench`: the full final check |

`go test ./... -count=1` runs all of it, the benchmark included, and takes several minutes;
with `-short` the benchmark is skipped.

On Windows there is no `make`: run the `go` commands the targets stand for, with
`CGO_ENABLED=0`, for example `go test ./internal/... -count=1` and
`go test ./test/scenario/... -count=1`. `.github/workflows/test.yml` runs `vet`, the format
check and both of those on Linux and on Windows for every pull request. The timing tests
hold medians set on a developer's laptop; on a slower machine `TQ_TEST_TIMING_FACTOR=2`
(any whole number) widens them by that factor.

Layout of the tests:

- Unit tests sit beside the code in `internal/`. `internal/core` holds the eight rules,
  `internal/rank` the ranker, `internal/setup` what `init` writes and removes,
  `internal/cli` parsing, help size and output.
- `test/scenario` drives the built binary through the seven scenarios of the spec, the nine of
  the loop (`loop_s1_…` to `loop_s9_…`), the concurrency test (20 processes running `claim --next` at once), `init` end to end,
  attached repositories, and conventions every command keeps (`--help` fits a screen,
  `--json` everywhere, exit codes).
- `test/bench` is the latency benchmark; `internal/seed` builds its store.
- `internal/rank/eval` is the duplicate eval, with its fixtures in `testdata/`.
- `internal/tqtest` is the harness the scenario and bench tests share: it builds the binary
  once (or uses the one in `TQ_TEST_BIN`), runs it as named actors in their own working
  directories, in either mode, with a clock the test moves (`TQ_TEST_CLOCK_FILE`).
- `TQ_TEST_CODEX`, when it names a `codex` binary, makes one test check the generated rule
  file with `codex execpolicy check`. `TQ_DEBUG` prints a stack trace on a panic.

**The one-name constant.** `tq` is a working name. It lives in `internal/brand` as
`brand.Name`; the environment prefix, the project file, the data directory, the skill name
and the marker comments derive from it. A test fails when the name appears as a word in a
Go string literal anywhere else, so renaming means changing that constant, the `cmd/tq`
directory and the module path.

More: `docs/SPEC.md` is the owner's specification, `docs/DESIGN.md` describes how tq is
built, `DECISIONS.md` lists where it departs from the spec and why, `PROBLEMS.md` lists
what is not verified, and `THIRD_PARTY.md` lists the modules compiled into the binary.
tq is licensed under Apache-2.0 (`LICENSE`).
