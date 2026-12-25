# tq v1 build spec

> tq is the former name of Bycatch. This document keeps it, and so do its commands and file names.

> Snapshot of the owner's spec, taken 2026-12-10 from
> revision 15 of a private document. This copy exists so the repo, its tests and `DECISIONS.md` can refer to it.

> **Note, 2026-12-22.** This is the spec of the tracker (v1), and it is not updated for what came
> after. The loop, slice one, is specified by the
> build handoff and by
> [slice-one-plan.md](slice-one-plan.md). It changed these lines of "Done when" on purpose:
>
> - **2, the scenarios.** In a repository on the loop `add` notes a leftover in a buffer on this
>   machine: it files no task and runs no duplicate check. The seven scenarios hold where the
>   repository is not on the loop.
> - **5, `init --remove`.** It leaves the loop's rules file, which is the repository's own.
> - **8, the network.** The core still makes no network call, but `tq sort --send` starts `gh` to
>   make a GitHub issue. That adapter is the one package of the binary that starts a process. (Gone since
>   issue 208: the agent makes the issue.)
>
> What lines 4 and 10 put in the README, the eval's numbers and the quickstart, is in
> [tracker.md](tracker.md).

## Goal

Build `tq`: a small command-line program and a plugin that give coding agents a shared backlog which outlives any single session. Agents running in Claude Code or Codex file, claim, hand off and close work in it. People file work too, and get a digest plus the few questions only they can answer.

The pitch is "the task tracker you never open; the agents do". `tq` is a working name, so keep it in one constant that is easy to change.

This brief follows [current guidance for Claude harnesses](https://claude.dev/blog/unhobbling-agent-harnesses/): it gives the goal, the reasons and the completion criteria, and leaves the path to you.

## Why this exists

Four problems show up when someone runs coding agents every day:

- **Sessions end and forget.** Plans, half-done work and discoveries live in a context that is gone tomorrow, so the next session redoes the thinking.
- **Parallel sessions collide.** Nobody knows who holds which task, what is blocked, or what was already tried.
- **Agents over-file.** Follow-ups pile up as duplicates and vague one-liners, and nothing cleans them up.
- **Human trackers assume a person.** Boards and fields expect someone to open the app daily. Here the people mostly don't.

### The boundary

A session's private step list stays in the harness's built-in to-do tool. `tq` holds only work that would be lost or stuck when the session ends:

- session-sized tasks that another session may pick up
- work filed by people
- things discovered mid-task that are out of scope
- unfinished work with a handoff note
- questions and problems for a person
- lessons worth keeping

Use this test whenever a design choice is unclear.

### Design stance

These reasons should guide your trade-offs:

- **Deterministic, no model calls.** Judgment belongs to the agents that call the tool. The tool supplies state, candidates and fixed rules. That keeps it cheap, testable and free of API keys.
- **Hosts nothing.** People run their own harness on their own subscription. The tool never sees model credentials.
- **Command line first.** Agents with a shell compose commands and pay no context cost up front.
- **Boring storage.** One binary and one SQLite file. The closest existing tool spends much of its complexity on storage sync; avoid that.

## Done when

Version 1 is finished when all of these hold:

1. One binary builds for Linux and macOS without CGO, and unit tests pass.
2. Every scenario in the next section passes as an automated test that drives the built binary, in local mode and again through `tq serve`.
3. Twenty processes running `tq claim --next` at the same time never receive the same task. A test proves it.
4. The duplicate check has a small eval: at least 30 paraphrased pairs and 30 unrelated pairs. A test prints recall and false-positive rate, and the README records them.
5. `tq init` sets up a fresh repo for Claude Code and for Codex, is safe to run twice, and `tq init --remove` undoes it.
6. On a store of 10,000 tasks, `prime`, `ready` and `claim --next` each take under 100 ms at the median on an ordinary laptop. A benchmark shows it.
7. Every command has `--help` that fits one screen and a `--json` output. Errors say what to do next.
8. The core makes no network calls and no model calls. Only `serve` and `digest --push` touch the network.
9. The skill is under about 60 lines and holds no roles, no required step sequences and no emphasis words. One small smoke run in a real harness shows a session using `prime`, `claim` and `done` without being told to. If no harness is available, say so in `PROBLEMS.md`.
10. The README has a five-minute quickstart, and `DECISIONS.md` lists where you departed from this spec and why.

## Scenarios

These seven scenarios are the acceptance tests. Transcripts show the intended shape; exact wording is yours.

### 1. Handoff across sessions

Session A claims a task, writes a handoff note and ends. Session B runs `tq prime`, then `tq claim --next`, and gets the task with A's note, the goal it belongs to and matching lessons in one `tq show`. If A dies without a note, the claim expires, the task returns to the queue and the log says why.

### 2. Near-duplicate follow-up

Two sessions notice the same flaky test and file it in different words. The second `add` creates nothing and lists the likely match. With `--dup-of`, the second report becomes a note on the first task. A match against a recently closed task shows its outcome, so the agent can reopen it as a regression.

```
$ tq add "Login test fails randomly"
? likely match, nothing created yet
  T-41 open "Fix flaky login test"
       filed 2h ago, session a3
  choose: --dup-of | --related | --new
$ tq add "Login test fails randomly" --dup-of T-41
+ note added to T-41
```

### 3. Grooming

Start from a seeded messy backlog. `tq groom` lists each finding with ids, a reason and a suggested command. A session fixes them with ordinary commands, and `tq groom` then reports nothing and exits 0. Merging or canceling a task that a person filed is refused without confirmation, and every merge can be undone.

```
$ tq groom
duplicates?  T-41 ~ T-87
no criteria  T-90
stalled      T-52  released 3 times
orphaned     T-66  parent canceled
old question Q-7   3 days, blocks 4
```

### 4. Digest and questions

A session parks a task on a question with `tq ask`, and the task leaves the ready queue. `tq digest` shows what needs the person first, then finished work with one-line outcomes, stuck tasks, new tasks filed by agents and what was groomed. `tq answer` returns the task to the queue. `tq digest --push` posts the same text to a configured webhook.

```
$ tq digest
NEEDS YOU 2  Q-7 "Keep v1 API?"  blocks 4
DONE 6       T-38 CSV export works
STUCK 1      T-52 released 3 times
NEW 9        filed by agents, 2 urgent
GROOMED      3 merged, 1 canceled
```

### 5. Priority and blocking

A low-priority task blocks an urgent one. `claim --next` hands out the blocker first. Closing it makes the urgent task ready with no manual step.

### 6. Goal completion check

A goal has three child tasks. When the last child closes, the goal itself becomes ready. A session that did none of the children claims it and checks the goal's own criteria. It either closes the goal with evidence or reopens work with the specific failure. After three failed rounds the tool raises a problem for the person and stops handing the goal out.

### 7. Two harnesses, one backlog

A task filed from a Claude Code setup is claimed and closed from a Codex setup in another worktree of the same repo. Tests can simulate this with two actors and two working directories.

## Model

A task is written as a brief for a session that has no memory. Everything else in the model supports that.

### Task

| Field | Meaning |
| --- | --- |
| title, why, done-when | the goal, the reason and context, and one or more checkable criteria |
| parent, blocks, related, duplicate-of | links to other tasks; a task with open children is a goal |
| priority | 0 to 3, where 0 is most urgent and 2 is the default |
| labels, paths, keywords | routing tags, files or areas touched, and synonyms the filer adds so later searches match |
| status | open, active, done or canceled |
| origin | who filed it (a person, an agent, or an agent on a person's behalf using the --for flag), from which session, and while working on which task |
| claim | holder session and expiry |
| notes | append-only: progress, handoff, decision, problem, lesson |
| outcome, evidence | a one-line result written for a person, and what proves it; both set at `done` |

Blocked, waiting, ready and stuck are derived from the data and never set by hand.

### Question

A question has a text, an optional task, a kind (question, problem or approval) and an answer. An open question on a task keeps it out of the ready queue. The problem kind covers anything wrong with the task or the environment, such as a missing credential.

### Lesson

A lesson is a note marked as a decision, gotcha or how-to, with keywords and labels or paths. Lessons are superseded, never edited. `show` and `prime` surface the few that match the task at hand.

### Event log

Every change is logged with actor, session and time. The digest, grooming and audit all read from this log.

IDs are short and typable, such as T-41 and Q-7. One store assigns them, so sequential numbers are fine.

## Commands

Writes are narrow because each one guards an invariant. Reads go through one general `query` plus a few named views.

| Command | Purpose |
| --- | --- |
| `init` | set up the project in a repo and install the plugin files |
| `prime` | session briefing: your claims, the top of the queue, open questions, grooming count |
| `add` | file a task; stops and shows likely duplicates before creating |
| `claim` | take a task atomically; `--next` takes the top ready one |
| `show` | the full brief for one task, within a token budget |
| `note` | append progress, a handoff, a decision or a lesson |
| `update` | edit fields and links; `--release` gives a claim back |
| `done` | close with a one-line outcome and evidence |
| `reopen` | send back with the specific failure |
| `cancel` | cancel, or merge with `--dup-of` |
| `ask`, `answer` | park a task on a question; resolve it |
| `ready`, `groom`, `digest` | named views with stable output |
| `query` | read-only SQL over documented views |
| `serve` | the same operations over HTTP |
| `export` | a full JSON dump |

Conventions:

- Compact text by default, and `--json` on every command.
- Small default outputs, with `--limit` and `--max-tokens` to change them.
- Safe to retry: repeating `claim` or `done` from the same session changes nothing.
- Distinct exit codes for "nothing created, candidates found", "refused, needs confirmation" and "not found".

Merge or rename commands where that makes the surface simpler, and record it in `DECISIONS.md`.

## Fixed rules

The tool enforces eight rules and has no rule builder.

1. **Ready.** A task is ready when it is open, has criteria, has no open blocker, no open question and no open children, and is unclaimed or its claim has expired.
2. **Claims.** `claim` is atomic. Any write by the holder renews the claim. Expiry or session end releases it and logs it. Choose a default expiry that tolerates long quiet stretches of work, and explain your choice.
3. **Order.** `claim --next` orders by effective priority, then age. A task inherits the most urgent priority among its ancestors and the tasks it blocks, so a minor blocker cannot starve urgent work.
4. **Unblocking.** Closing a blocker frees its dependents. Closing the last child makes the parent ready for its completion check.
5. **Independent check.** A parent's completion check is refused for a session that did any of its children, unless `--self-check` is given. The log records which happened. Checks happen once at the end because per-step reviews cost a lot and add little.
6. **Retry cap.** After three reopen or release events on one task, the tool raises a problem for the person and holds the task until it is answered.
7. **Reversible grooming.** `cancel` and merge can be undone and are logged. On a task filed by a person they need `--for <person>` or `--confirmed <question id>`. This is a guardrail and an audit trail, not access control.
8. **Duplicates.** `add` creates nothing when strong candidates exist, unless `--new`, `--dup-of` or `--related` is given. Candidates come from keyword search over open and recently closed tasks, plus siblings and tasks that share paths.

## Plugin

The plugin teaches agents to use the tool through guidelines and tools, with no roles. [Current guidance for Claude harnesses](https://claude.dev/blog/unhobbling-agent-harnesses/) treats fixed sub-agent roles, mandatory delegation and per-step reviewers as anti-patterns that add cost.

It contains four things:

- **One short skill**, under about 60 lines. It covers what the backlog is for, the boundary test, the brief shape of a task, when a follow-up is worth filing, when to ask a person, and what a clean backlog means (`tq groom` reports nothing). It says when splitting or delegating is worthwhile: the part needs different context, can run in parallel, or won't fit this session. State goals and reasons. Leave out personas, required step sequences and emphasis words.
- **A session-start hook** that injects `tq prime` output. This is state, not instructions.
- **A session-end hook** that releases that session's claims with an "ended without handoff" note.
- **Codex setup**: the same guidance in `AGENTS.md` and a skill, with a line asking for `tq prime` at the start, since its hook support may differ.

Harness extension points change quickly. Read the current Claude Code and Codex documentation before building this part, and don't rely on memory.

## Storage, modes and identity

The stack is Go and SQLite, licensed Apache-2.0.

- **Driver.** Use a pure-Go SQLite driver with full-text search, so the binary cross-compiles without CGO.
- **Project file.** A small committed file in the repo, for example `.tq.toml`, names the project. Every clone, worktree and sandbox then resolves to the same backlog.
- **Local mode.** The database lives outside the working tree, in the user data directory, because parallel sessions work in separate worktrees. Several processes use it at once.
- **Serve mode.** `tq serve` exposes the same operations over HTTP with bearer tokens, for cloud sandboxes and small teams. The CLI talks to a server when one is configured. Build the core so both modes share one code path.
- **Identity.** An actor name, an actor kind (person or agent) and a session id come from the environment. Use the harness's own session id where it offers one. Every event records both.

## Out of scope for v1

Leave these out, even if they look easy to add:

- a web app or board
- an MCP server
- embeddings or any model call
- workflow templates or a rule builder
- custom states or custom fields
- estimates and sprints
- sync with Linear, Jira or GitHub
- file locking between agents
- scheduling inside the tool (use cron with `digest --push`)
- real authentication in local mode

Keep ranking for search and duplicate candidates behind one interface. Opt-in embeddings can then be added to serve mode later without a schema change.

## How to work on this

You own everything below the product decisions in this document.

- **Your decisions.** Package layout, schema, output wording and test design are yours. Where this spec is wrong, contradictory or more complex than needed, do the simpler right thing and record it in `DECISIONS.md`.
- **Budget.** [Owner: state the time and token limits here, and whether to finish quickly or use what is available.] Without other word, prefer finished and verified over fast.
- **If you must cut.** Local mode and the scenarios come first, then the plugin, then serve mode. Cut scope before cutting tests.
- **Delegation.** Use sub-agents when a part needs its own context or can run in parallel. Reading harness docs for the plugin, building serve mode once the core API is stable, and writing the duplicate eval fixture are good candidates. Don't split work for its own sake.
- **Stops to avoid.** Scaffolding is not done. Passing unit tests without the scenarios is not done. Naming and style choices don't need a question: decide and note it.
- **Ask first.** Stop and ask before pushing to a remote or publishing anything, adding a dependency with a non-permissive license, sending data off the machine, using a paid service, or starting other agent sessions beyond one small smoke test of the plugin.
- **Problems.** If the task or the environment blocks you (a missing tool, unreachable docs, a requirement that can't be met), write it in `PROBLEMS.md` with what you assumed, and continue with the most reasonable reading.
- **Final check.** At the end, run the full scenario suite in both modes and the benchmarks. Fix failures and rerun, three rounds at most. Report anything still failing plainly instead of weakening a test.
- **Dogfooding.** Once `add`, `claim` and `done` work, consider using `tq` for your own follow-ups that outlive the session, and note what was awkward.

## Open questions for the owner

Four things are undecided. Use the stated default until the owner answers.

| Question | Default until answered |
| --- | --- |
| Final name | `tq` |
| Default claim expiry | your choice, explained in `DECISIONS.md` |
| Webhook target for the digest | a generic JSON POST to a configured URL |
| Does serve mode stay in v1 if time runs short? | it is the first thing to cut |
