# Context health, slice one: build plan

> `tq` is the former name of Bycatch. This document keeps it. The tracker, "v1" here, is gone since
> ([why](decisions/2026-12-25-the-old-task-tracker-is-removed.md)), and `docs/tracker.md` and `docs/SPEC.md` with it.

Written on 2026-12-21 at the first stop point of the
build handoff, and brought in line on
2026-12-22 with the owner's answers and with the handoff as it stood that day (items have
kinds). The master doc, which is private like the handoff, defines the kinds.

## Status

- **Step 0, Windows, is done** (2026-12-21). The whole suite passes on Windows 11, and the
  same tree passes on Linux under WSL 2. The workflow ran and passed on `ubuntu-latest`
  and `windows-latest` in pull request 1 and on `main` after the merge. What was decided
  is in `DECISIONS.md` under "Windows"; what is still not verified is in `PROBLEMS.md`.
- **Steps 1 to 5 are built** (2026-12-22) and on `main` since pull request 2. What was built
  follows this plan; the choices made on the way, the three under "Still to settle while
  building" among them, are in `DECISIONS.md` under "Context health, slice one", and what is
  not verified is in `PROBLEMS.md`. The working names stayed: the command is `tq sort`, the
  rules file is `.tq.rules.toml`, and `tq init --loop` writes it.
- **Step 6, the tests, is done** (2026-12-22). Each of the nine scenarios has a test that
  runs the built binary, in a file that carries its number (`test/scenario/loop_s1_…` to
  `loop_s9_…`), with the hooks fed the JSON a harness sends. They pass on Windows 11 and on
  Linux under WSL 2. The two that send a task, 1 and 4, run a stand-in for `gh`, which
  stands before the real one on the PATH of every test of that package. No scenario showed
  a defect in the loop.
- **This repository is on the loop** (2026-12-22), through `tq init --loop`; its decisions go
  to `DECISIONS.md`. The numbers from before the switch are in
  [context-health/baseline-2026-12-22.md](context-health/baseline-2026-12-22.md).
- **Step 6, the runs by hand, is done** (2026-12-22). Scenarios 1, 2 and 5 were run in real
  sessions here, and all three held. What they showed is in `PROBLEMS.md` under "The loop".
- **Step 7 is done** (2026-12-22). The README opens with the loop, `docs/codex-plugin.md` says
  what a Codex plugin would need, and the check is below, under "The check against 'Done
  when'". Two races that the test runs had shown on Windows were fixed on the way.
- **Next: the two weeks of the trial**, until about 2027-01-05. Then the first two numbers of
  the baseline are taken again, and the auto mode is built (owner, 2026-12-22, in
  `DECISIONS.md` under "Noted in sessions"). What the trial has to show is below, under
  "How the trial is judged".
- **Slice two is [issue 22](https://github.com/ostrenkiy/tq/issues/22)**: the checks that find what
  is old, too long, unowned or repeated. It has no other brief. The issue also lists the others of
  the same topic: the weight of an item (40), links (38) and grooming (43).
- **The trial is this repository**, not another project of the owner's (owner, 2026-12-22). A baseline
  was recorded in that project on 2026-12-21 and stays there
  as a record; this repository has a short one of its own.

## How the trial is judged

Chosen by ostrenkiy on 2026-12-24, before the result is known (issue 16).

On 5 January 2027 the owner gives each item that counts one of three answers: "I would have
missed this", "I would have known anyway", or "noise". They answer before they see what became
of the item. The trial passes when all four of these hold:

| Criterion | What it takes |
|---|---|
| Caught | At least 5 items the owner would have missed |
| Not noisy | No more than a third of the items are noise |
| Used | At least 3 items led to something by 5 January: a fix, a decision that a later session followed, an idea that was taken on |
| Safe | No item is lost. An entry is safe if it still stands in the file or at the address `tq` named; a line number that has moved does not count as a loss |

**Fewer than 10 items that count** means "not enough evidence", which is neither pass nor fail.
The trial then runs to 19 January 2027 with the same criteria.

**What counts:** the items from B-29 on, except tests and items noted on request. "On request"
means that an instruction to the session named that very item; a general "note your leftovers"
does not make it one.

- Listed beside them and not counted: B-8 to B-10, from normal work on 22 December.
- Left out: B-1 to B-7 (test runs) and B-11 to B-26 (the review of `tq`). Noted on request, and
  so left out as well: B-27 to B-29, B-32 to B-35, B-37, B-38, and B-40 to B-44.
- Of the items up to B-47, checked on 2026-12-24 against the instructions the sessions were
  given, these count: B-30, B-31, B-36, B-39, and B-45 to B-47.

**How many items were noted is no criterion.** Since 2026-12-24 the instructions of the owner's
Claude project tell sessions to put leftovers into `tq`, so the number shows that sessions
follow a rule and not that the loop helps.

**What is weak about this:** the thresholds are guesses. The owner judges their own tool. And
nothing here shows what `tq` failed to catch.

**To record until then:**

- The final report of a session lists its leftovers, the dropped ones too: number, title,
  whether somebody asked for the item, and what became of it. `tq` does not keep the title for
  good once an item is sorted, and for a dropped one nothing else has it.
- `buffer.db` is copied before any update of `tq` that changes its format (issue 14).
- A second computer has a buffer of its own, which is counted separately. Cloud threads are left out,
  because `tq` does not run in them.

## In short

Slice one keeps v1 whole and adds the loop beside it.

- **Reused:** the project and session plumbing, the SQLite settings, the command-line frame,
  the installer and the test harness.
- **Left alone:** the tracker itself. Its store stays at schema version 1 and no tracker
  operation changes.
- **New:** a buffer in its own file next to the v1 store, eight kinds of item held as a
  preset, one contract for homes with two adapters, one command, one more hook event, and a
  rules file whose presence switches a repository to the loop.
- **First:** v1 has to be made to work on Windows. Before step 0 it could not open a store
  there.

## What was checked on Windows before step 0

Go 1.27.5 on Windows 11, in scratch clones outside this repository; the working tree was not
changed. The table describes v1 as it was found.

| Check | Result |
|---|---|
| Build and `go vet` | Pass, unchanged. |
| Opening a store | Fails for every command: `internal/store/store.go` builds the SQLite file address from a drive path and gets `file://C:%5CUsers…`, which SQLite rejects. `tq init` still writes its files and then fails. |
| The same with a seven-line fix (`file:///C:/…`) | `init`, `add` and `prime` work. `prime` takes 47 ms. |
| Writers at the same moment | With the fix, 40 `tq add` processes started together from two worktrees of one repository: all 40 succeed in under one second, and both worktrees then see all 41 items. |
| Unit tests, unchanged | 288 tests fail in 10 of 17 packages, nearly all on the file address. |
| Unit tests with the fix | 63 tests fail in 8 packages; 9 packages pass. What is left is what reading the code predicted: Unix permission bits, symbolic links, path spelling (short `OSTREN~1` names, `/data` taken as absolute), the wording of "address in use", and the test harness itself. |
| Scenario tests | All 97 fail, with or without the fix, because the test harness builds `tq` without `.exe` and Windows will not start it. With `.exe` added, 20 pass and 77 fail, nearly all at the same point: the harness stops its test server with a signal that Windows does not have. |
| Test time | The ranker's tests take eight to nine minutes here. That needs a look before the suite goes into a workflow. |
| Line endings | Git here checks files out with CRLF and the repository has no `.gitattributes`. Templates are embedded as they are on disk, so generated hook commands and every byte-for-byte test would carry `\r`. |
| Data directory | Derived from `HOME`, which PowerShell, cmd and a hook started without a shell do not have. |
| Where the data directory may be | Not under `AppData`. The Claude desktop app runs as a packaged app and Windows redirects what its sessions write under `AppData` into the app's own folder (tested with a probe file). A store there would be one store for app sessions and another for terminal sessions. |
| How Claude Code runs hooks | Read in the hooks reference, not yet tried in a session: a hook with an `args` list is started directly with no shell, and on Windows it needs a real `.exe`. A hook that cannot be started is a non-blocking error with a notice. `Stop` does not fire on an interrupt. The cap of 8 continuations resets whenever Claude calls a tool. `SessionEnd` hooks share 1.5 seconds and a plugin cannot raise that. Hook output is capped at 10,000 characters. |

## What is reused as it is

- **Project and worktrees** (`internal/project`): the project name in `.tq.toml`, the data
  directory with one folder per project, and the attach record keyed by the git common
  directory. The buffer file goes into the same folder, so every worktree sees it.
- **Session identity** (`internal/project/identity.go`) and the hook input reader in
  `internal/cli/cmd_hook.go`, with its rule that a hook never fails a session.
- **SQLite settings** (`internal/store`): write-ahead logging, the busy timeout, and
  `BEGIN IMMEDIATE` for every write. The buffer opens its file with the same settings.
- **The command-line frame** (`internal/cli`): `--json`, hints, exit codes, text checks.
- **The installer and plugin generator** (`internal/setup`) and the tests that keep generated
  files in step with their templates.
- **The test harness** (`internal/tqtest`), which builds the binary and runs it in an
  isolated environment.

## What is reused with a change

| Part | Change |
|---|---|
| `tq add` | In a repository that has the rules file, a title and `--why` go to the buffer. Without the file `add` does what v1 does, to the byte. The branch sits in the command, before the call to the client, so the buffer never reaches a server. |
| `tq prime` and `tq hook session-start` | Lines are added to the v1 text: unsorted leftovers with their age, those past the age limit first. They are composed in the command-line layer, outside the core `prime` operation, and only where the rules file exists, so the v1 text and its tests do not move. |
| `tq hook` | A third event, `stop`. `session-end` also writes one buffer record. |
| `internal/store` | The opener takes the schema as a parameter, so a second file can use the same settings. `tq.db` is opened exactly as before. |
| Claude Code hook entries | `"command": "tq"` with `"args"`, so no shell is involved. The Codex entries stay as they are, because Codex ties its trust to the exact text. |
| The skill | A new one-screen text for the loop. The v1 skill stays in a repository until it switches. |
| `test/scenario/imports_test.go` | One package, the GitHub adapter, is allowed to start a process. |
| `README.md`, `docs/SPEC.md`, `docs/DESIGN.md`, `DECISIONS.md` | The README is rewritten to under a page and the v1 material moves into `docs/`. The spec and the design gain the loop, and the decisions file records each reversal of a v1 rule. |

## What is left alone

Tasks, criteria, links, notes, questions and events in `tq.db`; claims and their expiry;
dependencies; priority inheritance; the ready queue; `groom`, `digest`, `ask`, `answer`, `done`,
`cancel`, `reopen`, `query`, `export`, `health`; the duplicate ranker; `tq serve` with its client
and server; the Codex files; `corpus/`.

## What is new

- **Buffer** (`internal/buffer`): an interface for adding, listing and closing leftovers and
  for recording what a session was asked, with one implementation: a SQLite file `buffer.db`
  next to `tq.db`. Only `add` creates the file; reading never does. Its test suite includes
  writers in separate processes.
- **Kinds:** every item has one of the eight kinds of the master doc: task, question, idea,
  decision, rule, procedure, fact, plan. The kind can be given with `add` or when the item
  is sorted, and it decides the home. The kinds, their default homes and their lifetimes are
  a preset in the rules file and are not written into the code. Anything else (a problem, a
  lesson, a status note, a report) is refused with a message that names the kinds it could
  become.
- **Home contract** (`internal/home`): `Send` takes an item with its kind, owner, reason and
  date and returns a pointer, or an error that says whether the home refused the item or
  could not be reached. A task also has to say when it is done. One test suite, run against
  every adapter.
  - **Markdown adapter:** adds an entry to a file inside the repository and keeps the file's
    line endings. A decision goes to the decisions file and an idea, with its date, to the
    ideas file. A fact goes to a doc the agent names, and is refused without one: there is
    no catch-all file.
  - **GitHub Issues adapter:** takes tasks. It runs `gh issue create` in the repository, so
    `tq` handles no token and names no other repository. Tested against a stand-in `gh` built
    by the test.
  - **No adapter:** a rule, a procedure or a plan is placed by the agent itself, which then
    records where it went. `tq` writes nothing and keeps that pointer.
  - **A question** is sent nowhere. It stays in the buffer until a person answers it.
- **Rules file:** a new file in the repository root (working name `.tq.rules.toml`) that holds
  the preset of kinds, the paths of the Markdown homes, the age limit and when to ask. Its
  presence is the switch.
- **One command** (working name `tq sort`): alone it lists unsorted items.
  `tq sort ID --send --owner NAME` sends one to the home of its kind, with `--kind` where the
  item has none yet, `--to DOC` for a fact and `--done-when` for a task.
  `tq sort ID --placed PATH` records where the agent put an item that has no adapter,
  `tq sort ID --drop` drops one, and `tq sort ID --done` records that it was done on the
  spot. It is one command and not three because the root help is at its limit of 24 lines
  today.
- **`tq hook stop`:** if the session noted items it has not been asked about, it marks them
  as asked and answers `{"decision":"block","reason":…}` once. It never blocks when
  `stop_hook_active` is true.
- **Continuous integration:** a workflow that runs the suite on Linux and on Windows.

## Order of work

0. **Make v1 work on Windows.** Three single faults account for almost every failure: the
   file address, the missing `.exe` in the test harness, and the way the harness stops its
   server. Then add `.gitattributes` and renormalize; give Windows a data directory under
   the user's profile and outside `AppData`; adjust the tests that assume Unix permission
   bits, symbolic links and path spelling; add the workflow. Done when the existing suite
   passes on both systems.
1. The two contracts with their test suites.
2. The buffer file and the command, with `add` behind the switch.
3. The Markdown adapter, then the GitHub Issues adapter.
4. The block in the brief.
5. The three hook events, the new skill and the plugin files. **Second stop point.**
6. Scenarios 1 to 9 as tests on both systems, then 1, 2 and 5 by hand in a real session in
   this repository.
7. The README, the note on what a Codex plugin needs, and the check against "Done when".

While this is built, the development binary is only run with `TQ_DATA_DIR` pointing at a
scratch folder, so the installed v1 and its store are never touched.

## Choices made here

Each is a default that one constant or one line of the rules file changes.

- **The buffer is a second file, not new tables in `tq.db`.** The v1 store keeps version 1, so
  an installed v1 binary keeps working beside the new one, no migration touches existing
  rows, and the buffer stays on the machine even where `TQ_SERVER` is set. The cost is that
  no single transaction spans a task and a leftover.
- **The switch is the rules file.** It is committed, so every worktree and every tool agrees,
  and a repository without it behaves as v1.
- **`gh` and not the API.** No credentials in `tq`, and the user's own sign-in decides what
  is reachable. This reverses a v1 rule, "nothing that ships starts a process", for one
  package.
- **No label by default.** The rules file can name one for issues that wait for triage; it
  has to exist in the repository already.
- **Ask at the end of every turn that left new items**, each item once per session. A
  threshold is one line in the rules file.
- **Age limit: three days.**
- **Windows data directory:** `%USERPROFILE%\.local\share\tq`, the same shape as on Linux.
- **With `TQ_SERVER` set the loop is off.** `add` goes to the server as in v1. A buffer for
  sessions without a lasting disk is a later slice.
- **Homes of this repository, for the trial:** a task goes to GitHub Issues of
  `ostrenkiy/tq`, a decision to `DECISIONS.md`, an idea to a new ideas file (since
  2026-12-24 to GitHub Issues as well), and a fact to the doc the agent names, which for
  something not verified or a known limit is `PROBLEMS.md`.

## Still to settle while building

These came with the kinds and are choices of the build, noted where they are made. All
three were settled on 2026-12-22 (`DECISIONS.md`, "Context health, slice one"): a person
answers with `tq sort B --answer TEXT` and the item is a leftover again; the brief lists
questions apart and never flags them; the eight kinds stay for the trial.

- **How a question leaves the buffer.** It waits for a person. What the person runs to answer
  it, and whether the answer then becomes a decision or a fact, is not written down yet.
- **How a question shows in the brief.** It is not unsorted and should not be flagged as
  stale in the same words, or every brief would nag about what only a person can settle.
- **Whether eight kinds are too many to choose between.** The master doc names this as a
  point to test with real leftovers.

## Questions for the owner

1. **What is the date on a sent item?** The day it was sorted, which `tq` can stamp, or a day
   by which the owner acts or looks again, which the agent has to supply. The handoff says a
   send without a date is refused, which only makes sense for the second reading.
   **Answered on 2026-12-22:** the day it was sorted. `tq` stamps it and `--date` overrides
   it; the home contract still refuses an item that has none.
2. **Is `tq` itself a third home in this slice?** The handoff says existing items stay "with
   `tq` acting as their home", and this repository has no other place for tasks once it
   switches. The adapter is small, since it calls the existing `add`.
   **Answered on 2026-12-22:** no. `tq` is the inbox, and everything in it must leave. This
   repository sends its tasks to GitHub Issues like any other. Tasks already in the v1 store
   stay there and keep working with the v1 commands.
3. **Which homes does the trial project use?** Its deferred work lives in one long file and its
   decisions in a folder, one file each. Sending tasks to Issues and decisions to a new
   decisions file, as the handoff describes, adds two places beside the two the project has.
   **Answered on 2026-12-22:** the question falls away. A trial in the other project would
   mean two weeks of work there only to try the loop, so the trial is this repository, where
   the work is.

## The check against "Done when"

Made on 2026-12-22 by an agent that was given the handoff's eleven statements and the code, and
none of the builder's conclusions. What it found wrong in the README and in the note on Codex
was corrected afterwards.

| # | Statement, in short | Result |
| --- | --- | --- |
| 1 | baseline recorded before the switch | in part: two of three numbers; the tally of repeated decisions was skipped at the owner's word |
| 2 | scenarios 1 to 9 pass as tests on Linux and Windows | holds |
| 3 | scenarios 1, 2 and 5 run by hand | holds, with two gaps: nothing was dropped in scenario 1, and scenario 5 and the second session of scenario 2 were headless |
| 4 | one contract for homes, both adapters pass it, kinds from the rules file | holds |
| 5 | the buffer behind an interface | holds; the Stop hook also looks at the buffer file's path itself, to see whether there is one |
| 6 | all logic in `tq`, a thin plugin, a note on Codex | holds |
| 7 | no model calls | holds |
| 8 | the skill fits on one screen | holds |
| 9 | a send without kind, owner, reason or date is refused | in part: `tq` stamps the date (question 1 above), a missing reason is refused when the item is noted, and a missing kind is named before a missing owner |
| 10 | the v1 tracker unchanged, existing tests pass | in part: no change to its operations or its store; tests that pin the surface were edited, as said below |
| 11 | the README explains the loop and the install in under a page | holds |

## Where the build differs from this plan

- **`init` learned the loop, in a small way.** The plan lists the installer as reused as
  it is. Nothing could put a repository on the loop without it, so `tq init --loop`
  writes the rules file, and `init` in a repository that has the file writes the loop's
  skill and a Stop hook for Claude Code.
- **The hook entries `init` merges stay shell one-liners.** The plan gives Claude Code's
  entries the form `"command": "tq"` with `"args"`. The plugin's hooks have it; the
  entries in `.claude/settings.json` do not yet, because `init` finds its own entries
  again by their command text. A missing `tq` is therefore silent in a repository set up
  by `init` and not silent with the plugin.
- **`add` on the loop needs `--why`, and takes `--kind` and `--done-when`.** The plan says
  "a title and `--why` go to the buffer".
- **The documentation came after the slice** (2026-12-22). Step 7 put the loop at the top of the
  README and left the rest of the plan's row on the docs undone, so line 11 of the check above
  held for the README's first section only. Afterwards the README was cut to under a page, the
  tracker's part of it moved to `docs/tracker.md`, and `docs/DESIGN.md` gained the loop as its
  section 11. `docs/SPEC.md` did not gain it: it stays the tracker's spec, with a note at its top.

## Where this differs from the handoff

- **"Existing tests still pass" cannot hold to the letter.** No test of tracker behaviour
  changes. Tests that pin the surface do: the list of root commands and the 24-line root
  help, the two hook events and their exact entries, the list of pre-allowed commands, and
  the import rule. The Windows work also adjusts tests that assume Unix permissions, paths
  and signals.
- **A missing `tq` is no longer silent.** v1 guards its hooks with `command -v tq … || true`.
  Without a shell there is no guard, so Claude Code shows a notice that the hook failed and
  carries on.
- **The token baseline was read by the owner**, with `/context all` in a new session of the
  desktop app; the standalone `claude` on the build machine is logged out. The third number of
  the handoff, decisions repeated per week, was skipped at the owner's word.
- **The trial project.** The handoff and the master doc still name another project for the
  baseline, the hand-run scenarios and the two weeks of use. The owner moved all three to
  this repository on 2026-12-22, in the build session. The two docs were not changed.
- **`tq` as a home for tasks.** The master doc lists it among the jobs `tq` keeps. Slice one
  does not build it.
