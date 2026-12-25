# The tracker

The tracker is what Bycatch started as: a backlog that agent sessions file, claim, hand off
and close work in. A new repository gets it with `bycatch init --tracker`; a plain `bycatch init`
sets up the loop there. This document describes a repository that uses the tracker. The
loop, where a session notes leftovers and sorts them, is in the [README](../README.md)
and in section 11 of the [design](DESIGN.md).

On the loop `bycatch add` notes a leftover instead of filing a task; the other commands work on the
tasks that are there. The command table, the health check, the security notes, where the data
lives, how to uninstall and the development targets hold for both.

## Quickstart (five minutes)

The transcripts in this document were produced by the binary built here, in a scratch git
repository called `webapp`, with `BYCATCH_DATA_DIR` pointing at a scratch directory. The path of
that scratch directory is shortened to `/…`, and `[…]` marks lines that were cut.

### Build and install

You need Go 1.27. The build uses no CGO. In a checkout of this repository:

```
$ make build
go build -trimpath -ldflags '-s -w -X github.com/ostrenkiy/bycatch/internal/cli.Version=191abf6' -o bin/bycatch ./cmd/bycatch
```

Put the binary somewhere on your PATH. The session hooks run with the PATH of Claude Code
or Codex, not of this terminal, so pick a directory those programs also see:

```
$ mkdir -p ~/.local/bin && cp bin/bycatch ~/.local/bin/
$ command -v bycatch
/…/.local/bin/bycatch
$ bycatch version
bycatch 191abf6 (schema 1)
```

### Set up a repository

Run `bycatch init --tracker` once at the top of a git repository and commit what it writes.
The committed `.bycatch.toml` names the backlog, so every worktree of the repository uses the
same one. From then on a plain `bycatch init` keeps the tracker: a repository that has
`.bycatch.toml` and no `.bycatch.rules.toml` is not moved to the loop, which takes `bycatch init
--loop`. Another clone on the same machine is attached in two steps: `bycatch init` in it,
which names the repositories the backlog belongs to and exits 5, then `bycatch init --join`
(see "Attached repositories" below).

```
$ bycatch init --tracker
project webapp-d099, root /…/webapp
created    .bycatch.toml
created    .claude/skills/bycatch/SKILL.md
created    .claude/settings.json
created    .agents/skills/bycatch/SKILL.md
created    .codex/hooks.json
created    .codex/rules/bycatch.rules
           lets Codex run the everyday `bycatch` commands, and only those, outside its sandbox without asking; `bycatch init --no-allow` sets up without it
created    AGENTS.md
created    /…/data/webapp-d099
           […]
created    /…/data/webapp-d099/attached
           this repository (/…/webapp/.git) is attached to backlog webapp-d099
created    /…/data/webapp-d099/bycatch.db
           the store of backlog webapp-d099, new and empty
left for a person:
  - Commit the files above, so that every clone and worktree of this repository uses the same backlog.
  - Claude Code: start it in this directory and accept the prompt to trust the folder. The hooks and the allow rules take effect only after that.
  - Codex: trust the project, then review the two hooks with /hooks. Until then they do not run, and the block in AGENTS.md asks a session to run `bycatch prime` itself.
  - Hooks run with the PATH of the harness, not of this terminal. If a new session shows no backlog state, check that `bycatch` is on that PATH and restart the harness.
$ git add -A && git commit -qm "bycatch init"
```

The cut line appears only when `BYCATCH_DATA_DIR` moves the store away from the default data
directory.

The whole of it is `bycatch init [--project NAME] [--only claude|codex|project] [--no-allow]
[--join] [--loop | --tracker] [--home KIND=HOME] [--tasks HOME] [--decisions HOME]
[--remove]`. `--project` names the backlog, `--only` sets
up one harness or the project file alone, `--no-allow` leaves out the entries that let
`bycatch` run without a prompt, `--join` attaches to a backlog that belongs to other
repositories on this machine (without it init names them and stops there), `--loop`
moves a repository from the tracker to the loop, `--tracker` gives a new one the
tracker, and `--remove` takes the setup out again. `--join`, `--loop` or `--tracker`
with `--remove` is a usage error, and so is `--loop` with `--tracker`. Where
`.bycatch.rules.toml` is there, `--tracker` is refused: the file is deleted by hand. For now
a new repository also gets the tracker while `BYCATCH_SERVER` is set, and `init` says so. `--home`,
`--tasks` and `--decisions` say where leftovers go, and mean nothing with the tracker.

### A task from start to finish

Each command records who ran it: an actor name, a kind (person or agent) and a session id.
Inside Claude Code or Codex these come from the harness (actor `claude-code` or `codex`,
kind agent, the harness's session id), and at a terminal you are a person under your user
name, with a session id derived from user, host and working tree. Three variables override
this, each on its own:

- `BYCATCH_ACTOR`: the actor name;
- `BYCATCH_ACTOR_KIND`: `person` or `agent`;
- `BYCATCH_SESSION`: the session id. An agent harness Bycatch does not know should set it, so that
  each of its sessions holds its own claims.

Here one terminal plays all three parts, so the identities are set by hand with these
variables.

A person files two tasks. A task is a brief for a session that remembers nothing: the goal
as the title, the reason in `--why`, and one `--done-when` per checkable criterion.

```
$ export BYCATCH_ACTOR=ana BYCATCH_ACTOR_KIND=person BYCATCH_SESSION=term-ana

$ bycatch add "Fix flaky login test" --why "Fails about 1 run in 10 on CI and blocks merges." --done-when "go test -count=50 ./auth passes" --done-when "the cause is written down in the task" --priority 1 --path auth/
+ T-1 created, ready

$ bycatch add "Add CSV export to the reports page" --done-when "GET /reports.csv returns the same rows as the page" --label backend
+ T-2 created, ready

$ bycatch ready
ready 2
T-1  p1  "Fix flaky login test"                <1m
T-2  p2  "Add CSV export to the reports page"  label backend · <1m
live tasks: 2 ready · 0 active · 0 blocked · 0 waiting · 0 stuck · 0 goals · 0 without done-when
```

An agent session starts. Its session-start hook prints the same block as `bycatch prime`; here
it is run by hand. `bycatch claim --next` takes the top of the queue and prints the brief.

```
$ export BYCATCH_ACTOR=claude-code BYCATCH_ACTOR_KIND=agent BYCATCH_SESSION=sess-a

$ bycatch prime
Bycatch backlog state · project webapp-d099 · 2026-12-11 18:52 UTC · claude-code (agent) · session sess-a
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
bycatch show ID prints the full brief of a task · bycatch claim --next takes the top ready task · bycatch add files a task · bycatch done closes one with its outcome and evidence · bycatch groom lists what needs fixing

$ bycatch claim --next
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
$ bycatch note "Reproduced: 4 failures in 50 runs, all in TestLoginExpiry."
+ progress note added to T-1

$ bycatch add "Login test fails randomly"
? nothing was created: this looks like T-1
  T-1 active "Fix flaky login test"
       filed just now by ana, session term-ana
  choose: rerun with --dup-of T-1 | --related T-1 | --new

$ bycatch add "Login test fails randomly" --dup-of T-1
+ note added to T-1 "Fix flaky login test"

$ bycatch note --handoff "Cause: auth_test.go shares one package-level clock between tests. Next: reset it in TestMain, then rerun -count=50."
+ handoff note added to T-1
  released: your claim on T-1 was given back
```

A second session, here in Codex, picks the task up with the handoff, the notes and the
history in one brief, and closes it with an outcome for a person and the evidence.

```
$ export BYCATCH_ACTOR=codex BYCATCH_ACTOR_KIND=agent BYCATCH_SESSION=sess-b

$ bycatch claim --next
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

$ bycatch done T-1 --outcome "the login test no longer flakes" --evidence "go test -count=50 ./auth passes; clock reset in TestMain"
done T-1 "Fix flaky login test"
```

### Questions for a person

When only a person can settle something, the session asks. The task leaves the ready queue
and the claim is given back. The person reads `bycatch digest`, which lists what needs them
first, and answers; the task returns to the queue.

```
$ bycatch claim --next
claimed T-2, yours until Dec 12 02:52 UTC (8h)
T-2  p2  "Add CSV export to the reports page"   active, yours
done when
  1. GET /reports.csv returns the same rows as the page
history  claimed by sess-b just now
filed    just now by ana (person), session term-ana
labels   backend

$ bycatch ask "Should the export include archived reports?"
+ Q-1 asked about T-2 "Add CSV export to the reports page"
  parked: T-2 is out of the ready queue until Q-1 is answered
  released: your claim on T-2 was given back

$ export BYCATCH_ACTOR=ana BYCATCH_ACTOR_KIND=person BYCATCH_SESSION=term-ana

$ bycatch digest
NEEDS YOU 1  Q-1 "Should the export include archived reports?"  blocks 1 · on T-2
             answer with: bycatch answer Q-1 "..."
YOURS 0
DONE 1       T-1 the login test no longer flakes
STUCK 0
NEW 0        filed by agents, 0 urgent
GROOMED      0 merged, 0 canceled
bycatch digest · project webapp-d099 · last 24h · 2026-12-11 18:52 UTC

$ bycatch answer Q-1 "No, only active reports."
answered Q-1
  task: T-2  p2  "Add CSV export to the reports page"   now ready
```

### Grooming

`bycatch groom` lists what is wrong with the backlog, each finding with the commands that fix
it. Here a person files a one-liner without a done-when, and an agent overrides the
duplicate stop with `--new`.

```
$ bycatch add "Tidy up the settings page"
+ T-3 created, no-criteria
  try: T-3 is not ready: it has no done-when, so nobody can tell when it is finished. Add one: bycatch update T-3 --done-when "..."

$ export BYCATCH_ACTOR=codex BYCATCH_ACTOR_KIND=agent BYCATCH_SESSION=sess-b

$ bycatch add "CSV export of reports page"
? nothing was created: this looks like T-2
  T-2 open "Add CSV export to the reports page"
       filed just now by ana, session term-ana
  choose: rerun with --dup-of T-2 | --related T-2 | --new

$ bycatch add "CSV export of reports page" --new
+ T-4 created, no-criteria
  similar: T-2 open "Add CSV export to the reports page"; bycatch groom lists the pair until it is merged or linked
  try: T-4 is not ready: it has no done-when, so nobody can tell when it is finished. Add one: bycatch update T-4 --done-when "..."

$ bycatch groom
duplicates?   T-2 ~ T-4   T-4 "CSV export of reports page" was filed as new work although it looks like T-2 "Add CSV export to the reports page"
              bycatch cancel T-4 --dup-of T-2
              bycatch update T-4 --related T-2
no criteria   T-3   no done-when, so it is never handed out; filed by ana
              bycatch update T-3 --done-when "..."
no criteria   T-4   no done-when, so it is never handed out
              bycatch update T-4 --done-when "..."

$ bycatch cancel T-4 --dup-of T-2
merged T-4 "CSV export of reports page" into T-2
  moved: title, as an alias
  undo: bycatch reopen T-4

$ bycatch update T-3 --done-when "the settings page passes the accessibility lint"
updated T-3 (done-when), now ready

$ bycatch groom

$ echo $?
0
```

A clean backlog is one where `bycatch groom` prints nothing. That is the whole loop; the rest of
this document is reference.

## How sessions get the backlog state

Two hooks connect a harness to the backlog. At session start, `bycatch hook session-start`
prints the `bycatch prime` block into the session's context: its claims, the top of the ready
queue, the open questions. It is state, not instructions. At session end,
`bycatch hook session-end` gives back every claim the session holds, and a task without a
handoff note gets one that says so. Both read the hook's JSON on stdin, take the session id
from it, never fail the session (exit 0 always), and do nothing where `bycatch` is not installed.
On the loop the first prints the unsorted leftovers, and the backlog below them only while it
holds something; the second also records how many the session left; and a third,
`bycatch hook stop`, asks at the end of a turn.

```
$ echo "{\"session_id\":\"sess-c\",\"cwd\":\"$PWD\",\"source\":\"startup\"}" | bycatch hook session-start --harness claude-code
Bycatch backlog state · project webapp-d099 · 2026-12-11 18:52 UTC · claude-code (agent) · session sess-c
claims of this session: 0
released by this session, still unclaimed: 0
ready: 2
  T-2  p2  "Add CSV export to the reports page"  <1m
  T-3  p2  "Tidy up the settings page"           <1m
[…]

$ export BYCATCH_ACTOR=claude-code BYCATCH_ACTOR_KIND=agent BYCATCH_SESSION=sess-c

$ bycatch claim T-2
claimed T-2, yours until Dec 12 02:52 UTC (8h)
[…]

$ echo "{\"session_id\":\"sess-c\",\"cwd\":\"$PWD\",\"reason\":\"other\"}" | bycatch hook session-end --harness claude-code

$ bycatch show T-2
T-2  p2  "Add CSV export to the reports page"   ready · bounced 1 time
done when
  1. GET /reports.csv returns the same rows as the page
questions
  Q-1 "Should the export include archived reports?"  answered just now by ana
      answer: No, only active reports.
notes    handoff bycatch just now: ended without handoff
         progress bycatch just now: merged T-4: CSV export of reports page
history  released at session end by sess-c, without a handoff just now · claimed by sess-c just now · parked by sess-b on Q-1 just now · claimed by sess-b just now
filed    just now by ana (person), session term-ana
labels   backend
aliases  "CSV export of reports page"
```

A session that dies without its end hook (a crash, a kill) keeps its claims until they
expire, 8 hours after the last command that named the task.

### Claude Code

Use one of these two routes. With both installed nothing happens twice: the first hook of a moment acts, and the
other stays silent.

- **Project files** (what `bycatch init` writes). `.claude/settings.json` gets the hooks,
  `permissions.allow` rules for the everyday commands, and a sandbox write grant for this
  project's store directory; `.claude/skills/bycatch/SKILL.md` is the skill. Everyone who opens
  the repository gets them with no install step. `bycatch init --only claude` writes only these
  (and `.bycatch.toml`).
- **The plugin.** Each person installs it once, and each repository then needs only the
  project file. There are two of it, with the same skills and hooks:
  [the one of a release](getting-started.md#the-plugin-for-claude-code) brings the program for every
  system, and the light one in `plugin/`, listed by `.claude-plugin/marketplace.json` at the
  root of this repository, starts the `bycatch` that is on the PATH:

  ```
  claude plugin marketplace add /path/to/this/checkout
  claude plugin install bycatch@bycatch
  bycatch init --only project
  ```

  The plugin is for repositories on the loop: it carries the loop's skill and all four hooks.
  `bycatch init --only project` in a new repository writes the rules file as well.
  In a repository without one the plugin's hooks do what the tracker's do, but its skill speaks
  of `bycatch sort`, which is refused there. It brings no allow rules, so each `bycatch` command asks
  for permission until you allow it in your own settings. According to the Claude Code
  documentation read during the build, a plugin hook cannot raise the session-end time
  budget the way the project settings file does; claim expiry covers an end hook that is
  cut off. `make plugin` regenerates `plugin/` from the same templates as `bycatch init`, and
  a test keeps the two identical.

### Codex

`bycatch init` writes `.codex/hooks.json` (the same two hooks), `.codex/rules/bycatch.rules` (one
allow rule per everyday command), the skill in `.agents/skills/bycatch/SKILL.md`, and a block
of about ten lines in `AGENTS.md` that asks a session to run `bycatch prime` when no backlog
state is in its context. `bycatch init --only codex` writes only these (and `.bycatch.toml`). When
`.codex/config.toml` already has inline `[hooks]`, `init` leaves `hooks.json` alone and
prints the snippet to add by hand. The Codex setup was run once with `codex exec`; the
interactive path, where a person trusts the project and reviews the hooks, was not (see
`PROBLEMS.md`).

### What a person does once

- Commit what `bycatch init` wrote.
- Make sure `bycatch` is on the PATH that Claude Code and Codex start with.
- Claude Code: start it in the repository and accept the prompt to trust the folder. The
  hooks and allow rules take effect only after that.
- Codex: trust the project, then review the two hooks with `/hooks`. Until then they do
  not run, and the `AGENTS.md` block is what gets a session to run `bycatch prime`.
- On this machine, attach every other clone of the repository that should use the same
  backlog: run `bycatch init` in it, which names the repositories the backlog belongs to and
  exits 5, then `bycatch init --join` (see "Attached repositories" below). Worktrees of an
  attached repository need nothing.

## Commands

From `bycatch --help`. Every command takes `--help` and `--json`.

| Command | What it does |
| --- | --- |
| `init` | set a repository up: the inbox for leftovers, the skill, the hooks |
| `prime` | session brief: unsorted leftovers, then the open work of the tracker |
| `add` | note a leftover and why; with the task tracker, file a task, or stop and show likely duplicates |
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
| `groom` | how to groom what a project keeps; what the tracker has to fix |
| `health` | lint a backlog that coding agents write to: score, top findings |
| `digest` | what needs a person, then what was done; `--push` posts it |
| `query` | read-only SQL over the documented views |
| `export` | a full JSON dump of the backlog |
| `serve` | the same operations over HTTP, for sandboxes and small teams |
| `hook` | harness hooks: session-start, file, stop, session-end (JSON input) |
| `version` | print the version of this binary and of the store schema |

Exit codes: 0 ok, 1 failure, 2 usage, 3 not found, 4 likely duplicates found and nothing
created, 5 refused and needs confirmation, 6 conflict with the current state, 7
`groom --check` found something an agent can fix. Every error says what to do next on
`try:` lines.

## Backlog health check

`bycatch health` is a linter for backlogs that coding agents write to. It is the same backlog
as before; what changed is who files into it and how fast, and what piles up is what
people already have words for: duplicate tasks, stale tasks, vague one-liners and
abandoned plans. One command reads the backlog of a repository, changes nothing, and
says in a sentence what ails it, with the findings that matter most. A score from 0 to 100 comes last.

In a repository with `.bycatch.rules.toml` it checks the tasks where that file says they are kept. For a
tracker the agent brings the list: [DESIGN.md](DESIGN.md#checks-of-the-tasks-in-their-homes) says how. What
follows is about the stores on this machine.

```
$ bycatch health
Of 6 open items, 2 look like the same work as another and 1 was started and then left for 14 days.
backlog.md · backlog · 8 items, 6 open · as of 2026-12-14 · health-4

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

score 35 of 100, from shares and not from counts: a list that got shorter can score lower
```

It needs no setup: no `bycatch init`, no project file, no store. It reads three kinds of
store today, each through an adapter that turns the store's records into the same
normalized items, so the rules never see a format:

| Store | What is read | How |
| --- | --- | --- |
| Backlog.md | the task files under `backlog/` (or `.backlog/`, or the folder a root `backlog.config.yml` names): `tasks/`, `completed/`, `archive/tasks/`, `drafts/` | files only; the Backlog.md tool is not needed and not run |
| Beads | the committed `.beads/issues.jsonl`, of `bd` or of its Rust port `br` | the file only; `bd` and `br` are not run and no database is opened |
| Bycatch | the project's store on this machine | the store file opened read-only; no claim is released or renewed, and no store is created when there is none |

For Beads the file is the data itself for `br` and for `bd` before 0.50, and an export
of the database for `bd` today, which can lag it; `PROBLEMS.md` says what that costs.
With more than one store in one repository, `--store backlog.md`, `--store beads` or
`--store bycatch` picks one.

**The seven findings.** "Open" means open or in progress.

| Finding | Rule |
| --- | --- |
| likely duplicates | two open items the duplicate ranker finds strongly alike, each of them to no third item. Tasks cut from one template are alike in families, not in pairs, and are left out as a series; the only two open items that carry one title are a pair whatever else they are alike to. A pair the backlog itself links (parent and child, an item and its dependency) is not a finding either. |
| no criteria | an open item with no completion criteria. An item with an open child is not asked for its own: it is done when its children are. |
| vague | title, body and criteria together have fewer than 4 different words that say something: English words such as "the", "thing" and "stuff" are not counted, and in scripts without spaces two characters count as a word |
| untouched | open, and unchanged for 30 days or more by the store's own dates |
| stalled | in progress, and unchanged for 14 days or more |
| broken links | a parent that is missing, canceled, or done while the item is still open; a dependency that is missing or canceled. A dependency that is done is a dependency met. |
| priority-pile-up | more than a third of the open items that have a priority are at the top one, among at least 10 such items |

Findings are likely, not certain: a likely duplicate is a pair that looks like the same
work to a lexical ranker (the one `bycatch add` uses), not a confirmed one. Measured on public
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

**The score** (`bycatch health --explain` prints this with the numbers in use):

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

Rates, not counts: a large backlog does not score worse for being large. It also means that a good
clean-up can lower the score: a made-up shop went from 40 tasks to 21 and from 52 to 50. So the output
leads with a sentence that counts, and the score is for comparing the same list over time. Every point lost
is one kind's share of the open items, shown on its line of the output. A kind that could
not be checked, because the store records no dates, is left out of both sums and the
output says so. A backlog with nothing open scores 100. The weights are a judgement of
what each mess costs the next session that picks up work; they are named `health-4` and
any change to a rule, a threshold or a weight changes that name.

`--json` prints everything: every finding with its ids, reason and fix, each kind's rate
and loss, the entries that could not be read as items, and every pair the ranker proposed,
strong or not.

**What others already report.** Backlog.md's own `backlog overview` reports stale tasks
(30 days) and stalled work in progress (14 days), and `backlog doctor` reports duplicate
ids and dependency cycles. Beads has `bd stale`, `bd lint` (missing sections per issue
type, which overlaps with "no criteria"), `bd duplicates` (exact content match) and
`bd find-duplicates` (word overlap or a model). What `bycatch health` adds is one score over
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
starve urgent work; `bycatch ready` shows that as `p3→p0`.

**Claims and expiry.** `claim` is atomic: twenty processes running `bycatch claim --next` at
once never get the same task, and a test proves it. A claim lasts 8 hours after the last
command by its holder that names the task, reads included (`--ttl`, `BYCATCH_CLAIM_TTL` or
`claim_ttl` in `.bycatch.toml` change it). The long default is chosen because taking a task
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
task next. After three, Bycatch raises a question of kind problem and the task is stuck: not
handed out, and not closable by an agent, until a person answers.

**Duplicates.** Before creating, `add` compares the report with live tasks and tasks closed
in the last 30 days. On a strong match it creates nothing and exits 4. `--dup-of T` folds
the report into T as a note and an alias, `--related T` files it linked to T, and `--new`
files it anyway and records the pair for grooming. A match against a recently closed task
shows its outcome and the `bycatch reopen` command, for regressions. The comparison is lexical
and deliberately cautious; the numbers are below.

**Questions.** `bycatch ask` raises a question (or a `--problem`, or an `--approval`) and parks
the task until a person answers. An agent can answer only on a person's behalf (`--for`),
or withdraw a question that is no longer needed (`--withdraw`; not the problem the retry
cap raises). Canceling or merging a task a person filed needs
`--for PERSON` or `--confirmed Q-n` from an agent; cancels and merges can be undone with
`bycatch reopen`.

## Serve mode

Local mode needs no server: every process opens the project's SQLite file. Use
`bycatch serve` when sessions cannot reach that file: cloud sandboxes, other machines, or a
small team sharing one backlog. The server serves every project in its data directory,
and with `--inbox` the inbox of leftovers of each: whoever has a token can read and change
all of it. A client names its project through `.bycatch.toml` as usual and sends its requests to the server
named by `BYCATCH_SERVER`, with the token in `BYCATCH_TOKEN`.

```
$ BYCATCH_SERVE_TOKENS=s3cret-token bycatch serve --addr 127.0.0.1:7979
listening on http://127.0.0.1:7979
```

```
$ curl -s http://127.0.0.1:7979/healthz
ok
$ BYCATCH_SERVER=http://127.0.0.1:7979 BYCATCH_TOKEN=s3cret-token bycatch ready
ready 3
T-2  p2  "Add CSV export to the reports page"  label backend · <1m
T-3  p2  "Tidy up the settings page"           <1m
[…]
```

- **Tokens** come from `BYCATCH_SERVE_TOKENS` (comma separated) or `--token-file` (one per
  line), never from the command line. With neither, the server generates one and prints it
  once on stderr. Written as `ana: TOKEN bycatch site`, a token has a name and opens only the projects
  behind it; without projects it opens every one. Identity inside a request is self-declared, as in
  local mode. In the inbox of leftovers the server adds whose token it was.
- **TLS.** The server has none. The default bind is `127.0.0.1:7878`. A client sends its
  token over plain `http://` only to a loopback address, so a remote server is reached
  through a reverse proxy with TLS (`https://`) or a tunnel to localhost:

  ```
  $ BYCATCH_SERVER=http://backlog.example.com:7878 BYCATCH_TOKEN=s3cret-token bycatch ready
  error: BYCATCH_SERVER is plain http to a host other than localhost (http://backlog.example.com:7878): the token in BYCATCH_TOKEN would cross the network in clear text, so nothing was sent
    try: use https: put a reverse proxy with TLS in front of the server and set BYCATCH_SERVER to its https:// address
    try: use a tunnel to localhost: run ssh -N -L 7878:127.0.0.1:7878 backlog.example.com and set BYCATCH_SERVER=http://127.0.0.1:7878
  ```

  On a loopback address the server answers only to a `Host` header naming that address,
  so a web page cannot drive it. A reverse proxy in front of it therefore has to send the
  `Host` of the address it forwards to, not the name it was called by.
- **`--allow-query`.** The server refuses `query` unless started with this flag, because
  one statement can be written to exhaust the server's memory and any token holder may
  send one:

  ```
  $ BYCATCH_SERVER=http://127.0.0.1:7979 BYCATCH_TOKEN=s3cret-token bycatch query "SELECT 1"
  error: this server does not run query: one statement can be written to hold enough values to exhaust its memory
    try: on the machine that holds the store, run the query with BYCATCH_SERVER unset: bycatch query "SELECT ..."
    try: or restart the server with bycatch serve --allow-query
  ```

## Security notes

**What `bycatch init` pre-approves, and why.** Without allow entries every `bycatch` call in Claude
Code asks for permission, and under Codex it fails, because the default Codex sandbox can
neither write the store in the user data directory nor reach a server on localhost. So
`init` allows the everyday commands one by one, for both harnesses: `prime`, `add`,
`claim`, `show`, `note`, `update`, `done`, `reopen`, `cancel`, `ask`, `answer`, `ready`,
`groom`, `query`. It leaves out `init` (rewrites project configuration), `serve` (opens a
port), `digest` (`--push` sends data off the machine), `sort` (it decides what becomes of an
item) and `export`: those keep asking.
For the Claude Code sandbox it grants write access to this project's store directory only,
never the whole data directory. The Codex rule file applies only to `bycatch` called by name,
not to a file named `bycatch` that a session wrote somewhere. `bycatch init --no-allow` sets up
without any of this. `init` does not write through symbolic links it cannot vouch for, and
never writes user-level or global files.

**Attached repositories.** The project name in `.bycatch.toml` is not a secret, so a
repository from someone else could name your backlog. A local store is therefore used only
from repositories attached to it: `<data dir>/<project>/attached` lists them, one per line.
`bycatch init` attaches the repository that creates a backlog (all worktrees of a repository
count as one) and `bycatch init --remove` detaches it. Any other repository that names the
backlog is refused with exit 5, and its session-start hook prints one line saying how a
person attaches it:

```
$ bycatch ready --limit 1
error: backlog webapp-d099 on this machine belongs to another repository, and this one has not been attached to it
  try: if this is another clone of that repository, a person attaches it by running `bycatch init` in /…/clone
  try: to give this repository a backlog of its own instead, change the project line in /…/clone/.bycatch.toml by hand to a new name, then run `bycatch init` in /…/clone
```

In another clone, also one made anew at the path of a deleted one, or in a repository moved
to a new path, attaching takes two steps.
`bycatch init` names the repositories the backlog already belongs to, attaches nothing and
exits 5; a person who sees that this is another clone of one of them runs
`bycatch init --join`:

```
$ bycatch init
project webapp-d099, root /…/clone
[…]
skipped    /…/data/webapp-d099/attached
           this repository is not attached to backlog webapp-d099, which belongs to /…/webapp/.git
[…]
error: backlog webapp-d099 on this machine belongs to /…/webapp/.git, and this repository (/…/clone/.git) is attached to it only with --join
  try: if this is another clone of a repository named there: `bycatch init --join`
  try: if it is not, give this repository a backlog of its own: change the project line in /…/clone/.bycatch.toml by hand to a new name, then run `bycatch init`

$ bycatch init --join
project webapp-d099, root /…/clone
[…]
created    /…/data/webapp-d099/attached
           this repository (/…/clone/.git) is attached to backlog webapp-d099; the backlog already belonged to /…/webapp/.git
unchanged  /…/data/webapp-d099/bycatch.db
           the store of backlog webapp-d099 already holds work: 2 live tasks (2 ready)
[…]
```

The project name is committed and public, so a repository opened first can take it; the
everyday refusals tell a session nothing about the owner's repository, and `bycatch init` is
where a person sees whose backlog it is before joining.

A repository inside another one, such as a submodule or a clone under `vendor/`, does not get
the backlog of the repository around it. If it is part of the same work, a person runs
`bycatch init --join` in it, which attaches it and writes no files there; `bycatch init --remove` undoes
that. Plain `bycatch init` gives it a backlog of its own.

This is not a sandbox. A session told to go around it can read the database file directly
or append to the record, and settings that set `BYCATCH_DATA_DIR` or `BYCATCH_SERVER` are not
covered. In serve mode there is no such check; the token is the gate.

**What touches the network.** Bycatch does so only in `bycatch serve`, in `bycatch digest --push`, and in a command
that `BYCATCH_SERVER` points at such a server. A task that goes to GitHub or to another tracker is put there by your
agent, with its own tools and your permission.

**Two commands start a program.** Signing in to a server opens your browser, and `bycatch check` asks the installed Bycatch for its
version. Nothing else in Bycatch starts a
process, and a test checks it. The rules file is committed and may come from a repository you do not control: it is
read strictly, and a path in it cannot leave the repository.

**Stored text is printed as data.** Titles, notes, answers and query results are written
by other sessions and people. Single-line fields refuse control characters when stored,
multi-line fields accept only newline and tab, and every printed field goes through one
writer that escapes anything else (escape sequences, bidirectional and zero-width
characters, invalid UTF-8); `--json` escapes the same characters. The `prime` block says
that its titles and notes are text written by others.

```
$ bycatch add "$(printf "Rename \\033[31mred")"
error: the title holds an escape character (U+001B); it is one line of text, and no control character is ever stored
  try: write the text without it and run the command again; escape sequences and other control characters are refused so that none can reach a terminal or another session
  try: bycatch add --help

$ bycatch add "$(printf "Rename the file \\xe2\\x80\\xaetxt.exe")" --done-when "done" --new
+ T-5 created, ready

$ bycatch ready
ready 3
[…]
T-5  p2  "Rename the file ‮txt.exe"       <1m
[…]
```

**The server address, the token and the webhook come from the environment only**
(`BYCATCH_SERVER`, `BYCATCH_TOKEN`, `BYCATCH_WEBHOOK_URL`). `.bycatch.toml` is committed and may come from a
repository you do not control, so it can name the backlog but never where requests and
credentials go; any key other than `project` and `claim_ttl` is an error. The client also
refuses URLs with credentials in them and does not follow redirects. `digest --push` prints
only the scheme and host of the webhook. When the webhook refuses the digest, its answer
is quoted after the status line only where it cannot repeat the secret part of the
address: for an address with credentials or a query string, nothing the webhook answers is
quoted; for a path-only address, an answer that repeats the path or one of its segments
(compared without regard to case, parts under four characters ignored) is not quoted. The
pushed `text` has `&`, `<` and `>` escaped, so that no title can mention people in Slack or
disguise a link.

## Data, export, query and uninstall

**Where the data lives.** One SQLite file per project, at `<data dir>/<project>/bycatch.db`,
outside every working tree. The data directory is `BYCATCH_DATA_DIR` if set, else
`~/Library/Application Support/bycatch` on macOS, else `${XDG_DATA_HOME:-~/.local/share}/bycatch`.
On Windows it is `%USERPROFILE%\.local\share\bycatch`.
`BYCATCH_DATA_DIR` and `HOME` must be absolute paths. The project directory (mode 0700) also
holds the `attached` record and, on the loop, `buffer.db`: the leftovers, which `bycatch export` does
not include. Once an item is sorted, the buffer keeps only what became of it, and for up to
14 days a copy of its text where the sort may turn out wrong.

**Export.** `bycatch export` prints everything as one JSON document: tasks with their criteria,
tags, links and notes, questions, lessons and the event log.

```
$ bycatch export | head -n 8
{
  "project": "webapp-d099",
  "schema_version": 1,
  "exported_at": "2026-12-11T18:52:19Z",
  "tasks": [
    {
      "id": "T-1",
      "title": "Fix flaky login test",
```

**Query.** `bycatch query` runs one read-only `SELECT`, `WITH` or `VALUES` statement over
documented views (`tasks`, `ready`, `blocked`, `waiting`, `stuck`, `goals`, `task_state`,
`task_urgency`, `criteria`, `tags`, `links`, `notes`, `lessons`, `questions`,
`open_questions`, `events`) and the full-text tables `task_search` and `lesson_search`. It
runs on a read-only connection with a 5-second timeout and size limits.

```
$ bycatch query "SELECT ref, state, title FROM tasks ORDER BY id"
ref  state     title
T-1  done      Fix flaky login test
T-2  ready     Add CSV export to the reports page
T-3  ready     Tidy up the settings page
T-4  canceled  CSV export of reports page

$ bycatch query "SELECT id, op, actor, session, summary FROM events ORDER BY id DESC" --limit 5
id  op       actor        session  summary
21  release  claude-code  sess-c   released at session end by sess-c, without a handoff
20  note     claude-code  sess-c   automatic handoff note: ended without handoff
19  claim    claude-code  sess-c   claimed by sess-c
18  update   codex        sess-b   updated by sess-b: done-when
17  merge    codex        sess-b   merged into T-2 by sess-b
5 rows shown; there are more: raise --limit
```

**Uninstall.** `bycatch init --remove` takes out what `init` wrote and detaches the repository.
The store and its work stay.

```
$ bycatch init --remove
project webapp-d099, root /…/webapp
removed    .bycatch.toml
removed    .claude/skills/bycatch/SKILL.md
removed    .claude/settings.json
removed    .agents/skills/bycatch/SKILL.md
removed    .codex/hooks.json
removed    .codex/rules/bycatch.rules
removed    AGENTS.md
removed    /…/data/webapp-d099/attached
           this repository (/…/webapp/.git) is no longer attached to backlog webapp-d099
unchanged  /…/data/webapp-d099/bycatch.db
           the store of backlog webapp-d099 stays: --remove takes out the setup, never the work
left for a person:
  - Commit the change, so that other clones and worktrees follow.
  - The backlog itself was not deleted: the store of project "webapp-d099" is still in the data directory, and `bycatch init --project webapp-d099 --tracker` attaches a repository to it again.
```

In the settings files it merged into, `--remove` takes out only its own entries (one
exception is in `PROBLEMS.md`). To delete the work as well,
delete the project's directory in the data directory, for example
`rm -r "$HOME/Library/Application Support/bycatch/webapp-d099"` on macOS. Remove the plugin, if
you installed it, with `claude plugin uninstall bycatch@bycatch`, and delete the binary.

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
events, and measures the median wall time of whole `bycatch` processes, 40 runs each, in local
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
| `make unit` | unit tests in `internal/`, and those of the downloads in `release/` |
| `make scenario` | the seven acceptance scenarios and the concurrency test, each in local mode and through `bycatch serve`, and the nine scenarios of the loop |
| `make test` | `vet`, `fmt`, `unit` and `scenario`: everything except the benchmark |
| `make eval` | the duplicate-check eval |
| `make bench` | the 10,000-task latency benchmark |
| `make cross` | static binaries for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64 and windows/amd64 in `dist/` |
| `go run ./release -version v0.1.0` | the downloads, with checksums, in `dist/release/`; `release/try.sh` installs one in a home of its own and follows the guide. With `-from URL` also the marketplace file for Claude Code (it goes to `.claude-plugin/` of the repository named in the guide), the Scoop entry and the Homebrew formula, which `release/try-brew.sh` tries on a Mac or Linux. `release/try-plugin.sh` tries the Claude Code plugin |
| `make plugin` | regenerate `plugin/` from the templates `bycatch init` uses |
| `sh release/try-panel.sh` | the tests of the panel beside the chat; needs `claude`, but no sign-in |
| `make check` | `test`, `cross`, `eval` and `bench`: the full final check |

`go test ./... -count=1` runs all of it, the benchmark included, and takes several minutes;
with `-short` the benchmark is skipped.

On Windows there is no `make`: run the `go` commands the targets stand for, with
`CGO_ENABLED=0`, for example `go test ./internal/... -count=1` and
`go test ./test/scenario/... -count=1`. `.github/workflows/test.yml` runs `vet`, the format
check and both of those: with `-short` on Linux for a pull request and a merge, and in full on Linux,
Windows and macOS once a week and on request. The timing tests
hold medians set on a developer's laptop; on a slower machine `BYCATCH_TEST_TIMING_FACTOR=2`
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
- `internal/bintest` is the harness the scenario and bench tests share: it builds the binary
  once (or uses the one in `BYCATCH_TEST_BIN`), runs it as named actors in their own working
  directories, in either mode, with a clock the test moves (`BYCATCH_TEST_CLOCK_FILE`).
- `BYCATCH_TEST_CODEX`, when it names a `codex` binary, makes one test check the generated rule
  file with `codex execpolicy check`. `BYCATCH_DEBUG` prints a stack trace on a panic.

**The one-name constant.** `bycatch` is a working name. It lives in `internal/brand` as
`brand.Name`; the environment prefix, the project file, the data directory, the skill name
and the marker comments derive from it. A test fails when the name appears as a word in a
Go string literal anywhere else, so renaming means changing that constant, the `cmd/bycatch`
directory and the module path.
